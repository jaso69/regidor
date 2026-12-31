package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"jaso-panel/internal/assets"
	"jaso-panel/internal/auth"
	"jaso-panel/internal/commands"
	"jaso-panel/internal/config"
	"jaso-panel/internal/layout"
	"jaso-panel/internal/layouts"
	"jaso-panel/internal/panels"
	"jaso-panel/internal/servers"
	"jaso-panel/internal/status"
	"jaso-panel/internal/store"
)

// --- jaso-rc de mentira ---

type dispositivoMock struct {
	ID             string
	Driver         string
	Host           string
	Port           int
	Commands       []string
	Status         map[string]any
	Down           string // "", "http_502", "status_unreachable"
	CommandDelayMs int
}

type mockJasoRc struct {
	mu            sync.Mutex
	dispositivos  []dispositivoMock
	status        map[string]int
	comandos      map[string]int
	lecturas      int
	demoraEquipos time.Duration
	prohibirRed   bool
	token         string
	tokenSoloLeo  string
}

func (m *mockJasoRc) setDispositivos(dispositivos ...dispositivoMock) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.dispositivos = dispositivos
}

func (m *mockJasoRc) setProhibirRed(v bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prohibirRed = v
}

func (m *mockJasoRc) resetStats() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.status = map[string]int{}
	m.comandos = map[string]int{}
	m.lecturas = 0
}

// setDemoraEquipos hace que listar equipos tarde: es lo que permite comprobar que diez
// peticiones simultáneas se aunan en una (con una respuesta instantánea no se solaparían).
func (m *mockJasoRc) setDemoraEquipos(d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.demoraEquipos = d
}

// lecturasDeEquipos cuenta los GET /api/devices: es lo que prueba que la caché y el
// aunado de peticiones funcionan.
func (m *mockJasoRc) lecturasDeEquipos() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lecturas
}

func (m *mockJasoRc) stats() (map[string]int, map[string]int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	copiar := func(origen map[string]int) map[string]int {
		salida := make(map[string]int, len(origen))
		for k, v := range origen {
			salida[k] = v
		}
		return salida
	}
	return copiar(m.status), copiar(m.comandos)
}

func (m *mockJasoRc) buscar(id string) (dispositivoMock, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range m.dispositivos {
		if d.ID == id {
			return d, true
		}
	}
	return dispositivoMock{}, false
}

func (m *mockJasoRc) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		prohibido := m.prohibirRed
		m.mu.Unlock()

		if prohibido {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, "origen no autorizado\n")
			return
		}

		// /health es el único endpoint abierto de jaso-rc: no exige token. (allow_cidrs sí
		// lo corta, por eso va después del bloque de arriba.)
		if r.URL.Path == "/health" {
			escribirJSON(w, http.StatusOK, map[string]any{"status": "ok"})
			return
		}
		m.mu.Lock()
		token, tokenSoloLeo := m.token, m.tokenSoloLeo
		m.mu.Unlock()

		presentado := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		soloLectura := false
		switch presentado {
		case token:
		case tokenSoloLeo:
			soloLectura = true
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "token no válido o ausente"})
			return
		}

		partes := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		switch {
		case len(partes) == 2 && partes[0] == "api" && partes[1] == "devices":
			m.lista(w)
		case len(partes) >= 3 && partes[0] == "api" && partes[1] == "devices":
			m.uno(w, r, partes, soloLectura)
		case r.URL.Path == "/health":
			escribirJSON(w, http.StatusOK, map[string]any{"status": "ok"})
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "no encontrado"})
		}
	})
}

func (m *mockJasoRc) lista(w http.ResponseWriter) {
	m.mu.Lock()
	m.lecturas++
	demora := m.demoraEquipos
	m.mu.Unlock()

	if demora > 0 {
		time.Sleep(demora)
	}

	m.mu.Lock()
	vistas := make([]map[string]any, 0, len(m.dispositivos))
	for _, d := range m.dispositivos {
		vistas = append(vistas, map[string]any{
			"id": d.ID, "driver": d.Driver, "host": d.Host, "port": d.Port, "commands": d.Commands,
		})
	}
	m.mu.Unlock()
	escribirJSON(w, http.StatusOK, map[string]any{"devices": vistas})
}

func (m *mockJasoRc) uno(w http.ResponseWriter, r *http.Request, partes []string, soloLectura bool) {
	dispositivo, existe := m.buscar(partes[2])
	if !existe {
		escribirJSON(w, http.StatusNotFound, map[string]any{"error": "equipo no encontrado"})
		return
	}

	switch {
	case len(partes) == 4 && partes[3] == "status":
		m.mu.Lock()
		m.status[dispositivo.ID]++
		m.mu.Unlock()

		switch dispositivo.Down {
		case "http_502":
			escribirJSON(w, http.StatusBadGateway, map[string]any{"error": "el equipo no responde: i/o timeout"})
		case "status_unreachable":
			// 200 con reachable:false. La trampa del §4.4.
			escribirJSON(w, http.StatusOK, map[string]any{
				"id":     dispositivo.ID,
				"status": map[string]any{"reachable": false, "error": "dial tcp: connection refused"},
			})
		default:
			estado := map[string]any{"reachable": true}
			for k, v := range dispositivo.Status {
				estado[k] = v
			}
			escribirJSON(w, http.StatusOK, map[string]any{"id": dispositivo.ID, "status": estado})
		}

	case len(partes) == 5 && partes[3] == "commands":
		m.comando(w, dispositivo, partes[4], soloLectura)

	default:
		escribirJSON(w, http.StatusNotFound, map[string]any{"error": "no encontrado"})
	}
}

func (m *mockJasoRc) comando(w http.ResponseWriter, dispositivo dispositivoMock, cmd string, soloLectura bool) {
	// El permiso se comprueba antes de mirar si el comando existe: así el sondeo de
	// capacidad distingue un token readonly (403) de uno completo (502).
	if soloLectura {
		escribirJSON(w, http.StatusForbidden, map[string]any{
			"error": "token de solo lectura: no puede ejecutar comandos",
		})
		return
	}

	m.mu.Lock()
	m.comandos[dispositivo.ID+" "+cmd]++
	demora := dispositivo.CommandDelayMs
	m.mu.Unlock()

	if !contiene(dispositivo.Commands, cmd) {
		escribirJSON(w, http.StatusBadGateway, map[string]any{"error": "comando no configurado: " + cmd})
		return
	}
	if demora > 0 {
		// Un equipo lento: es lo que deja ver el candado desde otra tablet.
		time.Sleep(time.Duration(demora) * time.Millisecond)
	}
	if dispositivo.Down == "http_502" {
		escribirJSON(w, http.StatusBadGateway, map[string]any{"error": "el equipo no responde: i/o timeout"})
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{
		"id": dispositivo.ID, "command": cmd,
		"result": map[string]any{"raw": "OK " + cmd},
	})
}

// --- arnés ---

type arnes struct {
	t        *testing.T
	mock     *mockJasoRc
	app      *App
	servidor *httptest.Server
	almacen  *store.Store
	cookie   *http.Cookie
	// Los repositorios, para los tests que necesitan llamarlos directamente (la recogida de
	// huérfanos con gracia cero, por ejemplo).
	assets  *assets.Repo
	layouts *layouts.Repo
	// urlMock es la dirección del jaso-rc de mentira, la que se da de alta como servidor.
	urlMock string
}

// nuevoArnes monta un panel completo contra un jaso-rc de mentira, con sesión de
// administrador abierta.
func nuevoArnes(t *testing.T, intervaloDeSondeo time.Duration) *arnes {
	t.Helper()
	return nuevoArnesCon(t, intervaloDeSondeo,
		dispositivoMock{ID: "proyector", Driver: "pjlink", Host: "192.168.1.50", Port: 4352,
			Commands: []string{"power_on", "power_off"}, Status: map[string]any{"power": "on", "lamp": "1200 1"}},
		dispositivoMock{ID: "luz", Driver: "dali-load", Host: "", Port: 0,
			Commands: []string{"on", "off", "level"}, Status: map[string]any{"level": 200}},
		dispositivoMock{ID: "auditorio-proy", Driver: "pjlink", Host: "192.168.1.99", Port: 4352,
			Commands: []string{"power_off"}},
	)
}

// nuevoArnesCon monta el arnés con los equipos que se le digan.
func nuevoArnesCon(t *testing.T, intervaloDeSondeo time.Duration, dispositivos ...dispositivoMock) *arnes {
	t.Helper()
	return nuevoArnesAjustado(t, intervaloDeSondeo, nil, dispositivos...)
}

// nuevoArnesAjustado deja tocar la configuración antes de montar la app: es lo que
// permite probar el aparato entregado al cliente, con el editor apagado.
func nuevoArnesAjustado(
	t *testing.T,
	intervaloDeSondeo time.Duration,
	ajustar func(*config.Config),
	dispositivos ...dispositivoMock,
) *arnes {
	t.Helper()

	almacen, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("no se pudo abrir la base de datos: %v", err)
	}
	t.Cleanup(func() { _ = almacen.Close() })

	hash, err := auth.HashPassword("contraseña-de-prueba")
	if err != nil {
		t.Fatalf("no se pudo hashear: %v", err)
	}
	if err := almacen.SetSetting(store.AdminPasswordHash, hash); err != nil {
		t.Fatalf("no se pudo guardar la contraseña: %v", err)
	}

	mock := &mockJasoRc{
		status:       map[string]int{},
		comandos:     map[string]int{},
		token:        "token-bueno",
		tokenSoloLeo: "token-solo-lectura",
	}
	mock.setDispositivos(dispositivos...)
	mockJaso := httptest.NewServer(mock.handler())
	t.Cleanup(mockJaso.Close)

	cfg := config.Config{
		Host:               "127.0.0.1",
		Port:               0,
		DataDir:            t.TempDir(),
		SessionTTL:         time.Hour,
		Secret:             make([]byte, 32),
		StatusPollInterval: intervaloDeSondeo,
	}
	if ajustar != nil {
		ajustar(&cfg)
	}

	servidores := servers.NewRepo(almacen.DB(), cfg.Secret)
	registro := servers.NewRegistry(servidores)
	motor := status.NewEngine(status.NewRegistrySource(registro), status.Options{Interval: intervaloDeSondeo})

	repositorioLayouts := layouts.NewRepo(almacen)
	repositorioAssets, err := assets.NewRepo(almacen, cfg.DataDir)
	if err != nil {
		t.Fatalf("no se pudo preparar el repositorio de assets: %v", err)
	}

	app := Nuevo(Deps{
		Config: cfg, Store: almacen, Servers: servidores, Registry: registro,
		Layouts: repositorioLayouts, Panels: panels.NewRepo(almacen),
		Assets: repositorioAssets,
		Lock:   commands.NewDeviceLock(), Status: motor,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	t.Cleanup(app.Cerrar)

	servidor := httptest.NewServer(app.Handler())
	t.Cleanup(servidor.Close)

	a := &arnes{
		t: t, mock: mock, app: app, servidor: servidor, almacen: almacen,
		assets: repositorioAssets, layouts: repositorioLayouts,
	}
	a.urlMock = mockJaso.URL
	// Sin editor no hay a quién entrar: la ruta de login no existe.
	if !cfg.SinEditor {
		a.cookie = a.entrar()
	}
	return a
}

// --- peticiones ---

func (a *arnes) pedir(metodo, ruta string, cuerpo any, cabeceras map[string]string) *http.Response {
	a.t.Helper()
	return a.pedirCon(metodo, ruta, cuerpo, cabeceras, true)
}

// pedirCon permite no mandar la cookie (para probar que sin sesión no se ve nada).
func (a *arnes) pedirCon(metodo, ruta string, cuerpo any, cabeceras map[string]string, conCookie bool) *http.Response {
	a.t.Helper()

	var lector io.Reader
	if cuerpo != nil {
		datos, err := json.Marshal(cuerpo)
		if err != nil {
			a.t.Fatalf("no se pudo serializar el cuerpo: %v", err)
		}
		lector = bytes.NewReader(datos)
	}

	peticion, err := http.NewRequest(metodo, a.servidor.URL+ruta, lector)
	if err != nil {
		a.t.Fatalf("no se pudo construir la petición: %v", err)
	}
	if cuerpo != nil {
		peticion.Header.Set("Content-Type", "application/json")
	}
	if conCookie && a.cookie != nil {
		peticion.AddCookie(a.cookie)
	}
	for k, v := range cabeceras {
		peticion.Header.Set(k, v)
	}

	respuesta, err := a.servidor.Client().Do(peticion)
	if err != nil {
		a.t.Fatalf("%s %s falló: %v", metodo, ruta, err)
	}
	return respuesta
}

func (a *arnes) json(metodo, ruta string, cuerpo any, cabeceras map[string]string, destino any) int {
	a.t.Helper()
	respuesta := a.pedir(metodo, ruta, cuerpo, cabeceras)
	defer func() { _ = respuesta.Body.Close() }()

	if destino != nil {
		if err := json.NewDecoder(respuesta.Body).Decode(destino); err != nil && err != io.EOF {
			a.t.Fatalf("respuesta no es JSON: %v", err)
		}
	}
	return respuesta.StatusCode
}

// subirBinario manda un cuerpo crudo con su Content-Type (una imagen, sin JSON de por medio).
func (a *arnes) subirBinario(ruta string, datos []byte, contentType string, conCookie bool) *http.Response {
	a.t.Helper()

	peticion, err := http.NewRequest(http.MethodPost, a.servidor.URL+ruta, bytes.NewReader(datos))
	if err != nil {
		a.t.Fatalf("no se pudo construir la petición: %v", err)
	}
	peticion.Header.Set("Content-Type", contentType)
	if conCookie && a.cookie != nil {
		peticion.AddCookie(a.cookie)
	}

	respuesta, err := a.servidor.Client().Do(peticion)
	if err != nil {
		a.t.Fatalf("subir falló: %v", err)
	}
	return respuesta
}

func (a *arnes) entrar() *http.Cookie {
	a.t.Helper()
	respuesta := a.pedir(http.MethodPost, "/api/auth/login",
		map[string]any{"password": "contraseña-de-prueba"}, nil)
	defer func() { _ = respuesta.Body.Close() }()

	if respuesta.StatusCode != http.StatusOK {
		a.t.Fatalf("login = %d, se esperaba 200", respuesta.StatusCode)
	}
	for _, galleta := range respuesta.Cookies() {
		if galleta.Name == auth.SessionCookie {
			return galleta
		}
	}
	a.t.Fatal("el login no devolvió la cookie de sesión")
	return nil
}

// textoDe serializa a JSON para poder comprobar que algo NO aparece (un token, por ejemplo).
func (a *arnes) textoDe(valor any) string {
	a.t.Helper()
	datos, err := json.Marshal(valor)
	if err != nil {
		a.t.Fatalf("no se pudo serializar: %v", err)
	}
	return string(datos)
}

// crearServidor da de alta el jaso-rc de mentira y devuelve su id.
func (a *arnes) crearServidor() string {
	a.t.Helper()
	var creado map[string]any
	codigo := a.json(http.MethodPost, "/api/servers", map[string]any{
		"name": "planta-1", "baseUrl": a.urlMock, "token": "token-bueno",
	}, nil, &creado)
	if codigo != http.StatusCreated {
		a.t.Fatalf("crear servidor = %d, se esperaba 201", codigo)
	}
	return creado["id"].(string)
}

// layoutDeAula construye el panel de los tests: un botón y un estado sobre el proyector, y
// un slider sobre la luz.
func layoutDeAula(serverID string) layout.Layout {
	proyector := layout.Ref{ServerID: serverID, DeviceID: "proyector"}
	luz := layout.Ref{ServerID: serverID, DeviceID: "luz"}
	minimo, maximo, paso := 0.0, 254.0, 1.0

	return layout.Layout{
		SchemaVersion: layout.SchemaVersion,
		Name:          "Aula 3",
		Pages: []layout.Page{{
			ID: "p1", Title: "Principal", Columns: 6,
			Widgets: []layout.Widget{
				{ID: "encender", Kind: layout.KindButton, W: 1, H: 1, Label: "Encender",
					Ref: &proyector, Command: "power_on"},
				{ID: "nivel", Kind: layout.KindSlider, W: 1, H: 1, Label: "Luz",
					Ref: &luz, Command: "level", Param: "value",
					Min: &minimo, Max: &maximo, Step: &paso, Display: "percent"},
				{ID: "apagar-todo", Kind: layout.KindMacro, W: 1, H: 1, Label: "Apagar sala",
					Steps: []layout.MacroStep{
						{Ref: proyector, Command: "power_off"},
						{Ref: luz, Command: "off"},
					}},
				{ID: "rotulo", Kind: layout.KindText, W: 1, H: 1, Text: "Aula 3", Size: "title"},
			},
		}},
	}
}

// emparejar crea el layout, el panel, un código y lo canjea: devuelve la credencial.
func (a *arnes) emparejar(documento layout.Layout, nombre string) string {
	a.t.Helper()

	var layoutCreado map[string]any
	if codigo := a.json(http.MethodPost, "/api/layouts", documento, nil, &layoutCreado); codigo != http.StatusCreated {
		a.t.Fatalf("crear layout = %d, se esperaba 201", codigo)
	}

	var panel map[string]any
	if codigo := a.json(http.MethodPost, "/api/panels", map[string]any{
		"name": nombre, "layoutId": layoutCreado["id"],
	}, nil, &panel); codigo != http.StatusCreated {
		a.t.Fatalf("crear panel = %d, se esperaba 201", codigo)
	}

	var codigo map[string]any
	if estado := a.json(http.MethodPost, "/api/panels/"+panel["id"].(string)+"/pairing-code", nil, nil, &codigo); estado != http.StatusOK {
		a.t.Fatalf("pedir código = %d, se esperaba 200", estado)
	}

	var emparejado map[string]any
	if estado := a.json(http.MethodPost, "/api/panel/pair", map[string]any{"code": codigo["code"]}, nil, &emparejado); estado != http.StatusOK {
		a.t.Fatalf("emparejar = %d, se esperaba 200", estado)
	}
	return emparejado["credential"].(string)
}

// --- cliente SSE ---

type marco struct {
	Evento string
	Datos  map[string]any
}

type flujo struct {
	mu       sync.Mutex
	marcos   []marco
	resp     *http.Response
	cancelar func()
	cerrado  bool
}

// conectar abre el flujo y lee en segundo plano, parseando el formato del cable a mano:
// si el servidor deja de emitir marcos válidos, el test se entera.
func (a *arnes) conectar(credencial string) *flujo {
	a.t.Helper()

	peticion, err := http.NewRequest(http.MethodGet, a.servidor.URL+"/api/panel/stream", nil)
	if err != nil {
		a.t.Fatalf("no se pudo construir la petición: %v", err)
	}
	if credencial != "" {
		peticion.Header.Set("Authorization", "Bearer "+credencial)
	}
	ctx, cancelar := context.WithCancel(context.Background())
	peticion = peticion.WithContext(ctx)

	respuesta, err := a.servidor.Client().Do(peticion)
	if err != nil {
		cancelar()
		a.t.Fatalf("conectar falló: %v", err)
	}

	f := &flujo{resp: respuesta, cancelar: cancelar}
	a.t.Cleanup(f.cerrar)

	if respuesta.StatusCode != http.StatusOK {
		return f
	}

	go func() {
		defer func() { _ = respuesta.Body.Close() }()
		lector := bufio.NewReader(respuesta.Body)
		var buffer strings.Builder
		for {
			linea, err := lector.ReadString('\n')
			if err != nil {
				return
			}
			buffer.WriteString(linea)
			if linea == "\n" { // fin de marco
				bloque := buffer.String()
				buffer.Reset()
				if m, ok := parsearMarco(bloque); ok {
					f.mu.Lock()
					f.marcos = append(f.marcos, m)
					f.mu.Unlock()
				}
			}
		}
	}()

	return f
}

func parsearMarco(bloque string) (marco, bool) {
	var evento, datos string
	for _, linea := range strings.Split(bloque, "\n") {
		switch {
		case strings.HasPrefix(linea, ":"):
			continue // latido
		case strings.HasPrefix(linea, "event:"):
			evento = strings.TrimSpace(strings.TrimPrefix(linea, "event:"))
		case strings.HasPrefix(linea, "data:"):
			datos = strings.TrimSpace(strings.TrimPrefix(linea, "data:"))
		}
	}
	if evento == "" || datos == "" {
		return marco{}, false
	}
	var contenido map[string]any
	if err := json.Unmarshal([]byte(datos), &contenido); err != nil {
		return marco{}, false
	}
	return marco{Evento: evento, Datos: contenido}, true
}

func (f *flujo) ver() []marco {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]marco(nil), f.marcos...)
}

// esperar espera a que se cumpla la condición sobre los marcos recibidos.
func (f *flujo) esperar(t *testing.T, limite time.Duration, condicion func([]marco) bool, quejarse string) {
	t.Helper()
	fin := time.Now().Add(limite)
	for time.Now().Before(fin) {
		if condicion(f.ver()) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("se agotó el tiempo esperando: %s (marcos: %v)", quejarse, f.ver())
}

func (f *flujo) cerrar() {
	f.mu.Lock()
	if f.cerrado {
		f.mu.Unlock()
		return
	}
	f.cerrado = true
	f.mu.Unlock()

	f.cancelar()
	if f.resp != nil && f.resp.Body != nil {
		_ = f.resp.Body.Close()
	}
}

// --- ayudas sobre marcos ---

func cuenta(marcos []marco, evento string) int {
	total := 0
	for _, m := range marcos {
		if m.Evento == evento {
			total++
		}
	}
	return total
}

func dispositivoDe(m marco) map[string]any {
	dispositivo, _ := m.Datos["device"].(map[string]any)
	return dispositivo
}

func refDe(m map[string]any) string {
	ref, _ := m["ref"].(map[string]any)
	if ref == nil {
		return ""
	}
	deviceID, _ := ref["deviceId"].(string)
	return deviceID
}

func actualizacionesDe(marcos []marco, deviceID string) []map[string]any {
	var salida []map[string]any
	for _, m := range marcos {
		if m.Evento != "update" {
			continue
		}
		dispositivo := dispositivoDe(m)
		if refDe(dispositivo) == deviceID {
			salida = append(salida, dispositivo)
		}
	}
	return salida
}

func ultimoDe(marcos []marco, deviceID string) map[string]any {
	actualizaciones := actualizacionesDe(marcos, deviceID)
	if len(actualizaciones) == 0 {
		return nil
	}
	return actualizaciones[len(actualizaciones)-1]
}

func ocupadosDe(marcos []marco, deviceID string) []bool {
	var salida []bool
	for _, m := range marcos {
		if m.Evento != "busy" || refDe(m.Datos) != deviceID {
			continue
		}
		ocupado, _ := m.Datos["busy"].(bool)
		salida = append(salida, ocupado)
	}
	return salida
}

func contiene(lista []string, valor string) bool {
	for _, v := range lista {
		if v == valor {
			return true
		}
	}
	return false
}
