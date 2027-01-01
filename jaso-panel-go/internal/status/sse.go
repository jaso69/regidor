package status

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"regidor-idioma"

	"jaso-panel/internal/traduce"
)

// Valores del protocolo SSE. Son variables y no constantes para que los tests puedan
// acortarlos (un latido de 20 s no se puede esperar en una suite).
var (
	// Heartbeat es el latido: un proxy silencioso mata una conexión ociosa mucho antes
	// que el intervalo de sondeo.
	Heartbeat = 20 * time.Second
	// Retry es la sugerencia de reconexión para un EventSource. Nuestro cliente usa su
	// propio backoff, pero un navegador que se reconecte solo agradece el dato.
	Retry = 2 * time.Second
)

// Flujo es un flujo SSE abierto sobre una respuesta HTTP.
//
// Espejo de `apps/server/src/status/sse.ts`. El formato del cable se respeta al pie de
// la letra: `retry:` una vez, marcos `event:`/`data:` y latidos como comentario.
type Flujo struct {
	w       http.ResponseWriter
	flusher http.Flusher

	mu       sync.Mutex
	cerrado  bool
	listo    chan struct{}
	latido   *time.Timer
	alCerrar []func()
}

// AbrirFlujo abre el flujo: cabeceras, `retry:` y primer latido programado.
func AbrirFlujo(w http.ResponseWriter, r *http.Request) (*Flujo, error) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		return nil, errors.New("la respuesta no soporta flushing: no se puede abrir un flujo SSE")
	}

	cabeceras := w.Header()
	cabeceras.Set("Content-Type", "text/event-stream; charset=utf-8")
	cabeceras.Set("Cache-Control", "no-cache, no-transform")
	cabeceras.Set("Connection", "keep-alive")
	// nginx bufferiza `text/event-stream` por defecto y el flujo no llega nunca al cliente.
	cabeceras.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	f := &Flujo{w: w, flusher: flusher, listo: make(chan struct{})}
	if _, err := fmt.Fprintf(w, "retry: %d\n\n", Retry/time.Millisecond); err != nil {
		return nil, err
	}
	flusher.Flush()
	f.programarLatido()

	// La tablet se apaga, se va el wifi, o el servidor cierra: los tres acaban aquí.
	go func() {
		<-r.Context().Done()
		f.Cerrar()
	}()

	return f, nil
}

// Enviar escribe un marco con su evento. Si el flujo ya está cerrado no hace nada (el
// original tampoco falla en ese caso).
func (f *Flujo) Enviar(evento string, datos any) error {
	cuerpo, err := json.Marshal(datos)
	if err != nil {
		return fmt.Errorf("no se pudo serializar el marco %q: %w", evento, err)
	}

	if idioma.En(f.w) {
		cuerpo = traduce.JSON(cuerpo)
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cerrado {
		return nil
	}
	if _, err := fmt.Fprintf(f.w, "event: %s\ndata: %s\n\n", evento, cuerpo); err != nil {
		return err
	}
	f.flusher.Flush()
	return nil
}

// Listo se cierra cuando el flujo termina. El manejador espera aquí en vez de devolver
// la respuesta: con net/http, devolver del manejador cierra el cuerpo.
func (f *Flujo) Listo() <-chan struct{} { return f.listo }

// Cerrado dice si el flujo ya terminó.
func (f *Flujo) Cerrado() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cerrado
}

// AlCerrar registra un callback que se ejecuta al cerrar (o ya, si estaba cerrado).
func (f *Flujo) AlCerrar(fn func()) {
	f.mu.Lock()
	if !f.cerrado {
		f.alCerrar = append(f.alCerrar, fn)
		f.mu.Unlock()
		return
	}
	f.mu.Unlock()

	fn()
}

// Cerrar termina el flujo. Idempotente.
func (f *Flujo) Cerrar() {
	f.mu.Lock()
	if f.cerrado {
		f.mu.Unlock()
		return
	}
	f.cerrado = true
	if f.latido != nil {
		f.latido.Stop()
	}
	manejadores := f.alCerrar
	f.alCerrar = nil
	close(f.listo)
	f.mu.Unlock()

	for _, fn := range manejadores {
		fn()
	}
}

func (f *Flujo) programarLatido() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cerrado {
		return
	}
	f.latido = time.AfterFunc(Heartbeat, f.ping)
}

func (f *Flujo) ping() {
	f.mu.Lock()
	if f.cerrado {
		f.mu.Unlock()
		return
	}
	_, err := fmt.Fprint(f.w, ": ping\n\n")
	if err == nil {
		f.flusher.Flush()
	}
	f.mu.Unlock()

	if err == nil {
		f.programarLatido()
	}
}
