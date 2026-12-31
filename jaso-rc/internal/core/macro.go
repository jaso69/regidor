package core

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"jaso-rc/internal/config"
)

// Estados de una ejecución de macro.
const (
	StatusRunning = "running" // en marcha
	StatusOK      = "ok"      // todos los pasos correctos
	StatusError   = "error"   // terminó, pero algún paso falló (on_error: continue)
	StatusAborted = "aborted" // se cortó en el primer paso fallido (on_error: abort)
)

// stepTimeout acota lo que se espera por un equipo en un paso. Es el mismo tope
// que usa la API al ejecutar un comando suelto.
const stepTimeout = 10 * time.Second

// maxRunDuration es el tope de una ejecución entera, por si un equipo se queda a
// medias: pasado ese tiempo la macro se corta y se marca como fallida, en vez de
// quedar «running» para siempre bloqueando las siguientes ejecuciones.
const maxRunDuration = 15 * time.Minute

// maxRuns es cuántas ejecuciones se recuerdan (en memoria, para consultarlas por
// id). Es un historial de depuración, no un registro contable: las viejas se
// descartan. La última de cada macro siempre se conserva, que es la que consulta
// el frontend.
const maxRuns = 50

// ErrMacroRunning indica que esa macro ya está en marcha. Dispararla otra vez
// mientras corre solaparía dos secuencias sobre los mismos equipos (encender y
// apagar el proyector a la vez), así que se rechaza en vez de encolarse.
var ErrMacroRunning = errors.New("la macro ya se está ejecutando")

// ErrMacroNotFound indica que no hay ninguna macro con ese id.
var ErrMacroNotFound = errors.New("macro no encontrada")

// StepResult es cómo fue un paso de una ejecución.
type StepResult struct {
	Index   int    `json:"index"` // 1-based, como se numera en la UI
	Device  string `json:"device,omitempty"`
	Command string `json:"command,omitempty"`
	WaitMS  int    `json:"wait_ms,omitempty"`
	Status  string `json:"status"` // ok | error | skipped
	Error   string `json:"error,omitempty"`
	Raw     string `json:"raw,omitempty"` // respuesta del equipo, si la hubo
	MS      int64  `json:"ms"`            // lo que tardó
}

// Run es una ejecución de una macro: su estado y el resultado de cada paso. El
// frontend dispara la macro, recibe el id, y consulta esto hasta que Done.
type Run struct {
	ID         string       `json:"id"`
	Macro      string       `json:"macro"`
	Status     string       `json:"status"`
	Steps      []StepResult `json:"steps"`
	StartedAt  time.Time    `json:"started_at"`
	FinishedAt *time.Time   `json:"finished_at,omitempty"`
}

// Done indica si la ejecución ya terminó.
func (r *Run) Done() bool { return r.Status != StatusRunning }

// clone devuelve una copia profunda: lo que se entrega fuera del Runner nunca es
// la estructura viva, que la goroutine de ejecución sigue tocando.
func (r *Run) clone() *Run {
	c := *r
	c.Steps = make([]StepResult, len(r.Steps))
	copy(c.Steps, r.Steps)
	if r.FinishedAt != nil {
		t := *r.FinishedAt
		c.FinishedAt = &t
	}
	return &c
}

// Runner ejecuta macros contra los equipos del Manager, en segundo plano: el
// endpoint que las dispara responde al instante (202) y el estado se consulta
// aparte, porque una macro con esperas ("el proyector tarda 3 s en aceptar la
// entrada") dura más de lo que un botón puede esperar bloqueado.
//
// Los equipos se resuelven paso a paso contra el Manager, no al empezar: si la
// configuración se recarga en caliente a mitad de una macro, los pasos que
// queden usan las conexiones nuevas y no unas ya cerradas.
type Runner struct {
	mgr *Manager
	log *slog.Logger

	mu     sync.Mutex
	active map[string]string // macro id -> id de la ejecución en marcha
	last   map[string]*Run   // macro id -> última ejecución (terminada o no)
	byID   map[string]*Run   // ejecuciones recordadas, por id
	order  []string          // ids en orden de creación, para podar byID
}

// NewRunner crea el ejecutor de macros sobre un Manager.
func NewRunner(mgr *Manager, log *slog.Logger) *Runner {
	return &Runner{
		mgr:    mgr,
		log:    log,
		active: map[string]string{},
		last:   map[string]*Run{},
		byID:   map[string]*Run{},
	}
}

// Start lanza una macro en segundo plano y devuelve la ejecución recién creada
// (en estado running). Falla si la macro no existe o si ya está en marcha.
func (rn *Runner) Start(id string) (*Run, error) {
	m, ok := rn.mgr.Macro(id)
	if !ok {
		return nil, ErrMacroNotFound
	}

	rn.mu.Lock()
	if _, busy := rn.active[id]; busy {
		rn.mu.Unlock()
		return nil, ErrMacroRunning
	}
	run := &Run{
		ID:        newRunID(),
		Macro:     id,
		Status:    StatusRunning,
		Steps:     make([]StepResult, 0, len(m.Steps)),
		StartedAt: time.Now().UTC(),
	}
	rn.active[id] = run.ID
	rn.last[id] = run
	rn.remember(run)
	snapshot := run.clone()
	rn.mu.Unlock()

	rn.log.Info("macro lanzada", "macro", id, "run", run.ID, "pasos", len(m.Steps))
	go rn.exec(run, m)
	return snapshot, nil
}

// Status devuelve la última ejecución de una macro (nil si nunca se ha lanzado).
func (rn *Runner) Status(macroID string) (*Run, bool) {
	rn.mu.Lock()
	defer rn.mu.Unlock()
	r, ok := rn.last[macroID]
	if !ok {
		return nil, false
	}
	return r.clone(), true
}

// Get devuelve una ejecución concreta por su id, mientras se recuerde.
func (rn *Runner) Get(runID string) (*Run, bool) {
	rn.mu.Lock()
	defer rn.mu.Unlock()
	r, ok := rn.byID[runID]
	if !ok {
		return nil, false
	}
	return r.clone(), true
}

// exec recorre los pasos de la macro. Corre en su propia goroutine, desligada de
// la petición HTTP que la disparó (que ya respondió 202): si el cliente cierra la
// conexión, la sala se sigue encendiendo.
func (rn *Runner) exec(run *Run, m config.Macro) {
	ctx, cancel := context.WithTimeout(context.Background(), maxRunDuration)
	defer cancel()

	failed := false
	for i, step := range m.Steps {
		res := rn.runStep(ctx, i+1, step)

		rn.mu.Lock()
		run.Steps = append(run.Steps, res)
		rn.mu.Unlock()

		if res.Status == StatusOK {
			continue
		}
		failed = true
		rn.log.Warn("paso de macro fallido", "macro", m.ID, "run", run.ID,
			"paso", res.Index, "device", res.Device, "command", res.Command, "error", res.Error)

		// Se corta si la macro lo pide, y siempre que se acabe el tiempo total:
		// seguir lanzando pasos con el contexto ya vencido solo produce fallos.
		if m.AbortOnError() || ctx.Err() != nil {
			rn.finish(run, m, StatusAborted, i+1)
			return
		}
	}

	status := StatusOK
	if failed {
		status = StatusError
	}
	rn.finish(run, m, status, len(m.Steps))
}

// runStep ejecuta un paso: una espera, o un comando en un equipo.
func (rn *Runner) runStep(ctx context.Context, index int, step config.MacroStep) StepResult {
	start := time.Now()
	res := StepResult{Index: index, Device: step.Device, Command: step.Command, WaitMS: step.WaitMS, Status: StatusOK}

	if step.IsWait() {
		select {
		case <-time.After(time.Duration(step.WaitMS) * time.Millisecond):
		case <-ctx.Done():
			res.Status = "error"
			res.Error = "se agotó el tiempo de la macro durante la espera"
		}
		res.MS = time.Since(start).Milliseconds()
		return res
	}

	d, ok := rn.mgr.Get(step.Device)
	if !ok {
		res.Status = "error"
		res.Error = fmt.Sprintf("el equipo %q ya no existe", step.Device)
		res.MS = time.Since(start).Milliseconds()
		return res
	}

	sctx, cancel := context.WithTimeout(ctx, stepTimeout)
	defer cancel()
	out, err := d.Conn.Do(sctx, step.Command, stepParams(step.Params))
	switch {
	case err != nil:
		res.Status = "error"
		res.Error = err.Error()
	default:
		res.Raw = out.Raw
	}
	res.MS = time.Since(start).Milliseconds()
	return res
}

// stepParams pasa los parámetros del paso a la forma que espera el driver. Nil si
// no hay: los drivers ya tratan un mapa vacío y uno nulo igual.
func stepParams(p map[string]string) map[string]any {
	if len(p) == 0 {
		return nil
	}
	out := make(map[string]any, len(p))
	for k, v := range p {
		out[k] = v
	}
	return out
}

// finish cierra la ejecución: marca el estado, anota los pasos que no se llegaron
// a ejecutar (para que el frontend enseñe la secuencia entera, no una lista corta
// y silenciosa) y libera la macro para la siguiente llamada.
func (rn *Runner) finish(run *Run, m config.Macro, status string, executed int) {
	now := time.Now().UTC()

	rn.mu.Lock()
	for i := executed; i < len(m.Steps); i++ {
		s := m.Steps[i]
		run.Steps = append(run.Steps, StepResult{
			Index: i + 1, Device: s.Device, Command: s.Command, WaitMS: s.WaitMS,
			Status: "skipped",
		})
	}
	run.Status = status
	run.FinishedAt = &now
	// Solo se suelta si sigue siendo esta ejecución la registrada como activa.
	if id, ok := rn.active[m.ID]; ok && id == run.ID {
		delete(rn.active, m.ID)
	}
	rn.mu.Unlock()

	rn.log.Info("macro terminada", "macro", m.ID, "run", run.ID, "estado", status,
		"ms", now.Sub(run.StartedAt).Milliseconds())
}

// remember guarda la ejecución en el historial acotado. Debe llamarse con rn.mu.
func (rn *Runner) remember(run *Run) {
	rn.byID[run.ID] = run
	rn.order = append(rn.order, run.ID)
	for len(rn.order) > maxRuns {
		oldest := rn.order[0]
		rn.order = rn.order[1:]
		// La última ejecución de cada macro se conserva aunque sea vieja: es lo que
		// consulta el frontend al recargar la página.
		if r, ok := rn.byID[oldest]; ok && rn.last[r.Macro] == r {
			continue
		}
		delete(rn.byID, oldest)
	}
}

// newRunID genera un identificador corto y opaco para una ejecución.
func newRunID() string {
	var b [9]byte
	if _, err := rand.Read(b[:]); err != nil {
		// Sin aleatoriedad no hay id único posible; el reloj es suficiente para
		// distinguir ejecuciones, que es todo lo que se le pide.
		return fmt.Sprintf("run-%d", time.Now().UnixNano())
	}
	return base64.RawURLEncoding.EncodeToString(b[:])
}
