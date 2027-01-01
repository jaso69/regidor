// Package api es la API HTTP del panel: la de administración (cookie de sesión) y la que
// consume la tablet de la pared (credencial propia, opaca y revocable).
//
// Espejo de `apps/server/src/app.ts` y `apps/server/src/routes/`. La diferencia de
// tecnología es solo el enrutador: aquí es `net/http` con patrones por método (Go ≥ 1.22),
// sin framework.
package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"jaso-panel/internal/assets"
	"jaso-panel/internal/auth"
	"jaso-panel/internal/commands"
	"jaso-panel/internal/config"
	"jaso-panel/internal/layouts"
	"jaso-panel/internal/panels"
	"jaso-panel/internal/server"
	"jaso-panel/internal/servers"
	"jaso-panel/internal/status"
	"jaso-panel/internal/store"
	"jaso-panel/internal/traduce"

	"regidor-idioma"
)

// Deps son las dependencias de la API.
type Deps struct {
	Config   config.Config
	Store    *store.Store
	Servers  *servers.Repo
	Registry *servers.Registry
	Layouts  *layouts.Repo
	Panels   *panels.Repo
	Assets   *assets.Repo
	Lock     *commands.DeviceLock
	Status   *status.Engine
	Log      *slog.Logger
}

// App es el servidor HTTP del panel.
type App struct {
	deps     Deps
	mux      *http.ServeMux
	throttle *auth.LoginThrottle
	pases    pases

	mu      sync.Mutex
	flujos  map[*status.Flujo]bool
	cerrado bool
}

// Nuevo construye la app con sus rutas.
func Nuevo(deps Deps) *App {
	if deps.Log == nil {
		deps.Log = slog.Default()
	}
	a := &App{
		deps:     deps,
		mux:      http.NewServeMux(),
		throttle: auth.NewLoginThrottle(),
		flujos:   map[*status.Flujo]bool{},
	}
	a.rutas()
	return a
}

// Handler expone el enrutador (lo usan los tests y el servidor HTTP).
func (a *App) Handler() http.Handler { return idioma.Con(a.mux) }

// Cerrar para el motor de estado, los clientes y los flujos abiertos.
//
// Un flujo SSE nunca está ocioso, así que sin cerrarlos el apagado esperaría para siempre.
func (a *App) Cerrar() {
	a.mu.Lock()
	a.cerrado = true
	flujos := make([]*status.Flujo, 0, len(a.flujos))
	for f := range a.flujos {
		flujos = append(flujos, f)
	}
	a.flujos = map[*status.Flujo]bool{}
	a.mu.Unlock()

	for _, f := range flujos {
		f.Cerrar()
	}
	a.deps.Status.Close()
	a.deps.Registry.CloseAll()
}

func (a *App) rutas() {
	// Sonda del aparato (primer arranque, actualización y auto-test de fábrica).
	a.mux.HandleFunc("GET /health", a.salud)
	a.mux.HandleFunc("GET /api/health", a.saludAPI)

	// Imagen: servir es PÚBLICO (una tablet no puede adjuntar su Bearer en un <img
	// src>); subir, listar y borrar son de administración y van con el editor.
	a.mux.HandleFunc("GET /api/assets/{id}", a.servirAsset)

	// Runtime de la tablet: lo único que sigue en pie con el editor apagado.
	a.mux.HandleFunc("POST /api/panel/pair", a.emparejarPanel)
	a.mux.HandleFunc("GET /api/panel/me", a.soloPanel(a.panelActual))
	a.mux.HandleFunc("GET /api/panel/stream", a.soloPanel(a.flujoDeEstado))
	a.mux.HandleFunc("POST /api/panel/widgets/{widgetId}/execute", a.soloPanel(a.ejecutarWidget))

	// El editor entero. En un aparato entregado al cliente se apaga con
	// `JASO_PANEL_EDITOR=false`: las rutas dejan de existir, no es que pidan sesión.
	if !a.deps.Config.SinEditor {
		a.rutasDeEditor()
	}

	// Cualquier otra ruta responde JSON, no el «404 page not found» en texto plano de
	// `net/http`. El cliente del front parsea la respuesta y una página de texto acaba
	// mostrándose en crudo en la interfaz, sin decir qué ruta falló.
	a.mux.HandleFunc("/", a.noEncontrado)
}

// rutasDeEditor registra la administración: sesión, servidores, layouts, paneles y la
// gestión de imágenes.
func (a *App) rutasDeEditor() {
	// Sesión del editor.
	a.mux.HandleFunc("POST /api/auth/login", a.login)
	a.mux.HandleFunc("POST /api/auth/logout", a.logout)
	a.mux.HandleFunc("GET /api/auth/me", a.soloAdmin(a.sesionActual))

	a.rutasLocales()

	// Administración.
	a.mux.HandleFunc("GET /api/servers", a.soloAdmin(a.listarServidores))
	a.mux.HandleFunc("POST /api/servers", a.soloAdmin(a.crearServidor))
	a.mux.HandleFunc("GET /api/servers/{id}", a.soloAdmin(a.verServidor))
	a.mux.HandleFunc("PATCH /api/servers/{id}", a.soloAdmin(a.actualizarServidor))
	a.mux.HandleFunc("DELETE /api/servers/{id}", a.soloAdmin(a.borrarServidor))
	a.mux.HandleFunc("GET /api/servers/{id}/devices", a.soloAdmin(a.listaEquiposDeServidor))
	a.mux.HandleFunc("GET /api/servers/{id}/diagnostics", a.soloAdmin(a.diagnostico))

	a.mux.HandleFunc("GET /api/layouts", a.soloAdmin(a.listarLayouts))
	a.mux.HandleFunc("POST /api/layouts", a.soloAdmin(a.crearLayout))
	a.mux.HandleFunc("GET /api/layouts/{id}", a.soloAdmin(a.verLayout))
	a.mux.HandleFunc("PUT /api/layouts/{id}", a.soloAdmin(a.actualizarLayout))
	a.mux.HandleFunc("DELETE /api/layouts/{id}", a.soloAdmin(a.borrarLayout))
	a.mux.HandleFunc("GET /api/layouts/{id}/validation", a.soloAdmin(a.validarLayout))

	a.mux.HandleFunc("GET /api/panels", a.soloAdmin(a.listarPaneles))
	a.mux.HandleFunc("POST /api/panels", a.soloAdmin(a.crearPanel))
	a.mux.HandleFunc("PATCH /api/panels/{id}", a.soloAdmin(a.cambiarLayoutDePanel))
	a.mux.HandleFunc("DELETE /api/panels/{id}", a.soloAdmin(a.borrarPanel))
	a.mux.HandleFunc("POST /api/panels/{id}/pairing-code", a.soloAdmin(a.codigoDeEmparejamiento))
	a.mux.HandleFunc("POST /api/panels/{id}/revoke", a.soloAdmin(a.revocarPanel))

	a.mux.HandleFunc("GET /api/assets", a.soloAdmin(a.listarAssets))
	a.mux.HandleFunc("POST /api/assets", a.soloAdmin(a.subirAsset))
	a.mux.HandleFunc("POST /api/assets/gc", a.soloAdmin(a.recogerBasura))
	a.mux.HandleFunc("DELETE /api/assets/{id}", a.soloAdmin(a.borrarAsset))
}

// --- middlewares ---

// conSesion indica si la petición trae la cookie del editor, válida y sin caducar.
func (a *App) conSesion(r *http.Request) bool {
	galleta, err := r.Cookie(auth.SessionCookie)
	if err != nil || galleta.Value == "" {
		return false
	}
	valida, err := auth.IsSessionValid(a.deps.Store.DB(), galleta.Value, time.Now())
	return err == nil && valida
}

// soloAdmin exige la cookie de sesión del editor, válida y no caducada.
func (a *App) soloAdmin(fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.conSesion(r) {
			escribirError(w, http.StatusUnauthorized, "sesión no válida o caducada")
			return
		}
		fn(w, r)
	}
}

// soloPanel exige la credencial de una tablet emparejada.
func (a *App) soloPanel(fn func(http.ResponseWriter, *http.Request, panels.View)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cabecera := r.Header.Get("Authorization")
		credencial := ""
		if strings.HasPrefix(cabecera, "Bearer ") {
			credencial = strings.TrimPrefix(cabecera, "Bearer ")
		}

		panel, ok, err := a.deps.Panels.Authenticate(credencial, time.Now().UnixMilli())
		if err != nil {
			a.errorInterno(w, err)
			return
		}
		if !ok {
			w.Header().Set("WWW-Authenticate", `Bearer realm="jaso-panel"`)
			escribirError(w, http.StatusUnauthorized, "panel no emparejado")
			return
		}
		fn(w, r, panel)
	}
}

// --- sonda ---

func (a *App) salud(w http.ResponseWriter, _ *http.Request) {
	escribirJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"service": "jaso-panel",
		"version": server.Version,
	})
}

func (a *App) saludAPI(w http.ResponseWriter, _ *http.Request) {
	escribirJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

// noEncontrado es la respuesta a cualquier ruta no registrada (y al método
// equivocado sobre una ruta conocida, porque el patrón `/` recoge las dos cosas).
//
// Reproduce la forma del servidor original —`statusCode`, `error`, `message`— porque el
// banco de paridad compara respuestas y porque un cliente que hoy mira `statusCode` no
// debería notar el cambio de servidor. El mensaje nombra el método y la ruta, como allí;
// la ruta viene del cliente, y va dentro de un JSON, así que no se interpreta.
func (a *App) noEncontrado(w http.ResponseWriter, r *http.Request) {
	escribirJSON(w, http.StatusNotFound, map[string]any{
		"statusCode": http.StatusNotFound,
		"error":      "Not Found",
		"message":    "Route " + r.Method + ":" + r.URL.Path + " not found",
	})
}

// --- utilidades ---

func escribirJSON(w http.ResponseWriter, status int, cuerpo any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if cuerpo == nil {
		return
	}
	// Se serializa a memoria en vez de usar `json.Encoder`: el codificador añade un
	// salto de línea final y el servidor original no lo manda. Es un byte de nada, pero
	// el banco de paridad (`tools/paridad.sh`) compara respuestas y no debe tener que
	// explicar diferencias que no significan nada.
	datos, err := json.Marshal(cuerpo)
	if err != nil {
		// No debería pasar: lo que llega aquí son structs y mapas de tipos simples.
		_, _ = w.Write([]byte(`{"error":"fallo interno del servidor del panel"}`))
		return
	}
	if idioma.En(w) {
		datos = traduce.JSON(datos)
	}
	_, _ = w.Write(datos)
}

func escribirError(w http.ResponseWriter, status int, mensaje string) {
	escribirJSON(w, status, map[string]any{"error": mensaje})
}

func (a *App) errorInterno(w http.ResponseWriter, err error) {
	a.deps.Log.Error("error en la API", "err", err)
	escribirError(w, http.StatusInternalServerError, "fallo interno del servidor del panel")
}

// leerJSON deserializa el cuerpo. Un cuerpo vacío cuenta como objeto vacío, como el
// `request.body ?? {}` del original.
func leerJSON(r *http.Request, destino any) error {
	if r.Body == nil {
		return nil
	}
	decodificador := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<20))
	if err := decodificador.Decode(destino); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return err
	}
	return nil
}

func (a *App) ahora() int64 { return time.Now().UnixMilli() }

// registrarFlujo apunta un flujo SSE abierto para poder cerrarlo en el apagado.
func (a *App) registrarFlujo(f *status.Flujo) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cerrado {
		f.Cerrar()
		return
	}
	a.flujos[f] = true
}

func (a *App) olvidarFlujo(f *status.Flujo) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.flujos, f)
}
