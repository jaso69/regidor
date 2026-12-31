// Package api expone por HTTP los equipos configurados y sus comandos. Las rutas
// se generan a partir del registro de equipos, no se codifican a mano por equipo.
package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"jaso-rc/internal/controls"
	"jaso-rc/internal/core"
	"jaso-rc/internal/drivers/genericserial"
	"jaso-rc/internal/httpsec"
)

// Server envuelve el gestor de equipos, el ejecutor de macros y el enrutado HTTP.
type Server struct {
	reg    *core.Manager
	runner *core.Runner
	log    *slog.Logger
}

// New crea el servidor a partir del gestor de equipos y el ejecutor de macros.
func New(reg *core.Manager, runner *core.Runner, log *slog.Logger) *Server {
	return &Server{reg: reg, runner: runner, log: log}
}

// Public registra los endpoints abiertos, sin token: solo la sonda de salud, que
// no revela nada y la necesita la monitorización. Se monta en el router raíz.
func (s *Server) Public(mux *http.ServeMux) {
	mux.HandleFunc("GET /health", s.health)
}

// Routes registra los endpoints protegidos de la API. Se registran en un mux
// propio que el llamante monta bajo /api envuelto en httpsec.Authenticator.Require,
// de modo que no hay forma de añadir aquí una ruta y olvidarse del token.
func (s *Server) Routes(mux *http.ServeMux) {
	// Puertos serie disponibles en la máquina, para poblar el alta de equipos
	// RS-232 en la UI. Revela nombres de dispositivos del anfitrión, así que va
	// tras el token como todo lo demás.
	mux.HandleFunc("GET /api/serial-ports", s.serialPorts)
	mux.HandleFunc("GET /api/devices", s.listDevices)
	mux.HandleFunc("GET /api/devices/{id}", s.getDevice)
	mux.HandleFunc("GET /api/devices/{id}/status", s.deviceStatus)
	// Ejecutar un comando admite POST (uso programático, con parámetros en el
	// cuerpo JSON) y GET (integraciones simples: un enlace o botón que solo abre
	// una URL, como los paneles de control AV; los parámetros van en la query).
	mux.HandleFunc("POST /api/devices/{id}/commands/{cmd}", s.runCommand)
	mux.HandleFunc("GET /api/devices/{id}/commands/{cmd}", s.runCommand)

	// Macros: escenas de sala («encender sala») que un panel dispara con una sola
	// llamada. Se ejecutan en segundo plano (202) y el estado se consulta aparte.
	mux.HandleFunc("GET /api/macros", s.listMacros)
	mux.HandleFunc("GET /api/macros/{id}", s.getMacro)
	mux.HandleFunc("POST /api/macros/{id}/run", s.runMacro)
	mux.HandleFunc("GET /api/macros/{id}/run", s.runMacro)
	mux.HandleFunc("GET /api/macros/{id}/status", s.macroStatus)
	mux.HandleFunc("GET /api/runs/{runID}", s.getRun)
}

// Handler construye un router propio con la API y las rutas públicas, sin token
// (útil para tests).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	s.Public(mux)
	s.Routes(mux)
	return mux
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

// serialPorts lista los puertos serie de la máquina (/dev/ttyUSB0, COM3…).
func (s *Server) serialPorts(w http.ResponseWriter, _ *http.Request) {
	ports, err := genericserial.ListPorts()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if ports == nil {
		ports = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ports": ports})
}

// deviceView es la representación pública de un equipo (sin datos sensibles).
type deviceView struct {
	ID       string   `json:"id"`
	Driver   string   `json:"driver"`
	Host     string   `json:"host"`
	Port     int      `json:"port"`
	Commands []string `json:"commands"`
	// Los comandos que tienen sentido en un mando, con su nombre para una persona.
	Controls []controls.Control `json:"controls"`
}

func toView(d *core.Device) deviceView {
	return deviceView{
		ID:       d.Cfg.ID,
		Driver:   d.Cfg.Driver,
		Host:     d.Cfg.Network.Host,
		Port:     d.Cfg.Network.Port,
		Commands: d.Commands(),
		Controls: controls.Of(d.Cfg.Driver, d.Cfg.Commands, d.Cfg.Labels),
	}
}

func (s *Server) listDevices(w http.ResponseWriter, _ *http.Request) {
	list := s.reg.List()
	views := make([]deviceView, 0, len(list))
	for _, d := range list {
		views = append(views, toView(d))
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": views})
}

func (s *Server) getDevice(w http.ResponseWriter, r *http.Request) {
	d, ok := s.reg.Get(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "equipo no encontrado")
		return
	}
	writeJSON(w, http.StatusOK, toView(d))
}

func (s *Server) deviceStatus(w http.ResponseWriter, r *http.Request) {
	d, ok := s.reg.Get(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "equipo no encontrado")
		return
	}
	ctx, cancel := contextWithTimeout(r, 5*time.Second)
	defer cancel()
	status, err := d.Conn.Status(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": d.Cfg.ID, "status": status})
}

func (s *Server) runCommand(w http.ResponseWriter, r *http.Request) {
	// Un token de solo lectura consulta, pero no actúa sobre el equipo. Se
	// comprueba aquí, en el único handler que ejecuta algo, y no filtrando rutas
	// en el middleware: así una ruta nueva no se cuela por olvidar el patrón.
	if httpsec.ReadOnly(r.Context()) {
		writeError(w, http.StatusForbidden, "token de solo lectura: no puede ejecutar comandos")
		return
	}
	id, cmd := r.PathValue("id"), r.PathValue("cmd")
	d, ok := s.reg.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "equipo no encontrado")
		return
	}

	// Parámetros opcionales del comando: en POST llegan como cuerpo JSON; en GET
	// (integraciones simples) como parámetros de la query string.
	params := map[string]any{}
	if r.Method == http.MethodGet {
		for k, vs := range r.URL.Query() {
			if len(vs) > 0 {
				params[k] = vs[0]
			}
		}
	} else if r.Body != nil && r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&params); err != nil {
			writeError(w, http.StatusBadRequest, "cuerpo JSON inválido: "+err.Error())
			return
		}
	}

	ctx, cancel := contextWithTimeout(r, 10*time.Second)
	defer cancel()

	res, err := d.Conn.Do(ctx, cmd, params)
	if err != nil {
		s.log.Warn("comando fallido", "device", id, "command", cmd, "token", httpsec.TokenName(r.Context()), "error", err)
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	s.log.Info("comando ejecutado", "device", id, "command", cmd, "token", httpsec.TokenName(r.Context()))
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "command": cmd, "result": res})
}
