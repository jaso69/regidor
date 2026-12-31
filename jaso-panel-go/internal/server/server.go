// Package server es el servidor HTTP del panel.
//
// Fase 0 del puerto: escucha, responde a /health y cierra ordenadamente. Las rutas
// del panel (emparejamiento, estado por SSE, ejecución de comandos y assets) llegan
// en las fases 3-5, portadas una a una desde `apps/server/src/routes/` con sus tests
// como criterio de aceptación.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"time"

	"jaso-panel/internal/config"
)

// Version la fija el enlazador al compilar:
//
//	go build -ldflags "-X jaso-panel/internal/server.Version=1.2.3"
var Version = "dev"

// Server es el servidor HTTP del panel.
type Server struct {
	cfg    config.Config
	log    *slog.Logger
	http   *http.Server
	inicio time.Time
}

// New construye el servidor con su tabla de rutas mínima (solo la sonda de vida).
func New(cfg config.Config, log *slog.Logger) *Server {
	return NuevoConHandler(cfg, log, nil)
}

// NuevoConHandler sirve el enrutador que se le pase (la API completa). Con `handler` nil
// queda el mux mínimo, que solo tiene la sonda.
func NuevoConHandler(cfg config.Config, log *slog.Logger, handler http.Handler) *Server {
	s := &Server{cfg: cfg, log: log, inicio: time.Now()}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.handleHealth)

	enrutador := handler
	if enrutador == nil {
		enrutador = mux
	}

	s.http = &http.Server{
		Addr:    net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)),
		Handler: enrutador,
		// Un cliente que abre la conexión y no envía cabeceras no debe poder
		// retener un descriptor indefinidamente.
		ReadHeaderTimeout: 10 * time.Second,
	}
	return s
}

// Handler expone la tabla de rutas (lo usan los tests con httptest).
func (s *Server) Handler() http.Handler { return s.http.Handler }

// Componer monta en un solo origen la API (bajo `/api` y `/health`) y la interfaz
// para todo lo demás.
//
// Que la interfaz y la API compartan origen no es comodidad: es lo que permite que la
// cookie de sesión del editor y la credencial de la tablet viajen same-origin. Sin
// CORS y, sobre todo, sin que `jaso-rc` vea nunca una petición de navegador: el
// navegador solo habla con este servidor, y este con `jaso-rc`.
func Componer(api, interfaz http.Handler) http.Handler {
	raiz := http.NewServeMux()
	// Los patrones con barra final montan el subárbol entero (`/api/loquesea`), así que
	// una ruta de API desconocida llega al mux de la API, que responde JSON.
	raiz.Handle("/api/", api)
	raiz.Handle("/health", api)
	// La entrada desde el escritorio y la interfaz de jaso-rc (api/local.go). Sin ellas
	// configuradas, la API responde 404.
	raiz.Handle("/entrar", api)
	raiz.Handle("/ui/", api)
	raiz.Handle("/static/", api)
	raiz.Handle("/regidor.apk", api)
	raiz.Handle("/", interfaz)
	return raiz
}

// Addr es la dirección de escucha resuelta.
func (s *Server) Addr() string { return s.http.Addr }

// Run escucha hasta que se cancele ctx y entonces cierra ordenadamente, dando
// margen a que terminen las peticiones en vuelo.
func (s *Server) Run(ctx context.Context) error {
	errc := make(chan error, 1)
	go func() {
		s.log.Info("jaso-panel escuchando",
			"addr", s.http.Addr, "data", s.cfg.DataDir, "version", Version)
		err := s.http.ListenAndServe()
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		errc <- err
	}()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}

	s.log.Info("cerrando jaso-panel…")
	apagado, cancelar := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelar()
	if err := s.http.Shutdown(apagado); err != nil {
		return fmt.Errorf("cierre forzado: %w", err)
	}
	return <-errc
}

type healthResponse struct {
	OK            bool   `json:"ok"`
	Service       string `json:"service"`
	Version       string `json:"version"`
	UptimeSeconds int    `json:"uptimeSeconds"`
}

// handleHealth es la sonda de vida del aparato: la usan el primer arranque, la
// actualización y el auto-test de fábrica. No revela configuración ni secretos.
func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, healthResponse{
		OK:            true,
		Service:       "jaso-panel",
		Version:       Version,
		UptimeSeconds: int(time.Since(s.inicio).Seconds()),
	})
}

func writeJSON(w http.ResponseWriter, status int, cuerpo any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	// Sin el salto de línea que añadiría `json.Encoder`: la misma respuesta que el
	// servidor original, byte a byte (ver `internal/api/escribirJSON`).
	datos, err := json.Marshal(cuerpo)
	if err != nil {
		return
	}
	_, _ = w.Write(datos)
}
