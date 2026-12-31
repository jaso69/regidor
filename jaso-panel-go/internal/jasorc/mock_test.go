package jasorc

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// mockJasoRc reproduce los endpoints y los caminos de error de jaso-rc que usan los
// tests del cliente: espejo reducido de `tools/mock-jaso-rc/src/index.ts`.
//
// Vive en un fichero _test.go a propósito: NO es código de producción, es el banco de
// pruebas. Un backend real no produce a demanda los 403, 502 y equipos caídos que
// aquí se piden con un setter.
type mockDevice struct {
	ID       string         `json:"id"`
	Driver   string         `json:"driver"`
	Host     string         `json:"host"`
	Port     int            `json:"port"`
	Commands []string       `json:"commands"`
	Status   map[string]any `json:"status,omitempty"`
	// "http_502" (el equipo falla duro), "status_unreachable" (200 con reachable:false)
	// o "" (todo bien).
	Down string `json:"down,omitempty"`
}

type mockJasoRc struct {
	servidor      *httptest.Server
	token         string
	readonlyToken string

	mu            sync.Mutex
	devices       []mockDevice
	forbidNetwork bool
	comandos      map[string]int
}

func nuevoMock(t *testing.T) *mockJasoRc {
	t.Helper()
	m := &mockJasoRc{
		token:         "token-completo",
		readonlyToken: "token-solo-lectura",
		comandos:      map[string]int{},
	}
	m.servidor = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.servidor.Close)
	return m
}

func (m *mockJasoRc) baseURL() string { return m.servidor.URL }

func (m *mockJasoRc) setDevices(devices ...mockDevice) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.devices = devices
}

func (m *mockJasoRc) setForbidNetwork(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.forbidNetwork = on
}

func (m *mockJasoRc) resetStats() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.comandos = map[string]int{}
}

// ejecutados devuelve una copia de los comandos contados por "{id} {cmd}".
func (m *mockJasoRc) ejecutados() map[string]int {
	m.mu.Lock()
	defer m.mu.Unlock()
	copia := make(map[string]int, len(m.comandos))
	for k, v := range m.comandos {
		copia[k] = v
	}
	return copia
}

func (m *mockJasoRc) handle(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	forbid := m.forbidNetwork
	m.mu.Unlock()

	// `allow_cidrs` rechaza la IP: 403 en TEXTO PLANO y corta TODA la API, incluido /health.
	if forbid {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, "origen no autorizado\n")
		return
	}

	presentado := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	var readonly bool
	switch presentado {
	case m.token:
	case m.readonlyToken:
		readonly = true
	default:
		w.Header().Set("WWW-Authenticate", `Bearer realm="jaso-rc"`)
		escribirJSON(w, http.StatusUnauthorized, map[string]any{"error": "token no válido o ausente"})
		return
	}

	partes := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case len(partes) == 1 && partes[0] == "health":
		escribirJSON(w, http.StatusOK, map[string]any{"status": "ok"})
	case len(partes) >= 2 && partes[0] == "api" && partes[1] == "devices":
		m.rutaDevices(w, r, partes, readonly)
	default:
		escribirJSON(w, http.StatusNotFound, map[string]any{"error": "no encontrado"})
	}
}

func (m *mockJasoRc) rutaDevices(w http.ResponseWriter, r *http.Request, partes []string, readonly bool) {
	if len(partes) == 2 {
		m.mu.Lock()
		vistas := make([]map[string]any, 0, len(m.devices))
		for _, d := range m.devices {
			vistas = append(vistas, map[string]any{
				"id": d.ID, "driver": d.Driver, "host": d.Host, "port": d.Port, "commands": d.Commands,
			})
		}
		m.mu.Unlock()
		escribirJSON(w, http.StatusOK, map[string]any{"devices": vistas})
		return
	}

	equipo, existe := m.buscar(partes[2])
	if !existe {
		escribirJSON(w, http.StatusNotFound, map[string]any{"error": "equipo no encontrado"})
		return
	}

	switch {
	case len(partes) == 3:
		escribirJSON(w, http.StatusOK, map[string]any{
			"id": equipo.ID, "driver": equipo.Driver, "host": equipo.Host,
			"port": equipo.Port, "commands": equipo.Commands,
		})
	case len(partes) == 4 && partes[3] == "status":
		m.estado(w, equipo)
	case len(partes) == 5 && partes[3] == "commands":
		m.comando(w, equipo, partes[4], readonly)
	default:
		escribirJSON(w, http.StatusNotFound, map[string]any{"error": "no encontrado"})
	}
}

func (m *mockJasoRc) estado(w http.ResponseWriter, equipo mockDevice) {
	switch equipo.Down {
	case "http_502":
		escribirJSON(w, http.StatusBadGateway, map[string]any{"error": "el equipo no responde: i/o timeout"})
	case "status_unreachable":
		// 200 con reachable:false. La trampa del §4.4.
		escribirJSON(w, http.StatusOK, map[string]any{
			"id":     equipo.ID,
			"status": map[string]any{"reachable": false, "error": "dial tcp: connection refused"},
		})
	default:
		estado := map[string]any{"reachable": true}
		for k, v := range equipo.Status {
			estado[k] = v
		}
		escribirJSON(w, http.StatusOK, map[string]any{"id": equipo.ID, "status": estado})
	}
}

func (m *mockJasoRc) comando(w http.ResponseWriter, equipo mockDevice, cmd string, readonly bool) {
	// El permiso se comprueba ANTES de mirar si el comando existe: por eso el sondeo
	// de capacidad funciona sin tocar el equipo.
	if readonly {
		escribirJSON(w, http.StatusForbidden, map[string]any{
			"error": "token de solo lectura: no puede ejecutar comandos",
		})
		return
	}

	m.mu.Lock()
	m.comandos[equipo.ID+" "+cmd]++
	m.mu.Unlock()

	if !contiene(equipo.Commands, cmd) {
		escribirJSON(w, http.StatusBadGateway, map[string]any{"error": "comando no configurado: " + cmd})
		return
	}
	if equipo.Down == "http_502" {
		escribirJSON(w, http.StatusBadGateway, map[string]any{"error": "el equipo no responde: i/o timeout"})
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{
		"id": equipo.ID, "command": cmd,
		"result": map[string]any{"raw": "OK " + cmd},
	})
}

func (m *mockJasoRc) buscar(id string) (mockDevice, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range m.devices {
		if d.ID == id {
			return d, true
		}
	}
	return mockDevice{}, false
}

func escribirJSON(w http.ResponseWriter, status int, cuerpo any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(cuerpo)
}

func contiene(lista []string, valor string) bool {
	for _, v := range lista {
		if v == valor {
			return true
		}
	}
	return false
}
