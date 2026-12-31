package api

import (
	"errors"
	"net/http"

	"jaso-rc/internal/config"
	"jaso-rc/internal/core"
	"jaso-rc/internal/httpsec"
)

// macroView es la representación pública de una macro.
type macroView struct {
	ID      string      `json:"id"`
	Name    string      `json:"name"`
	OnError string      `json:"on_error"`
	Steps   []stepView  `json:"steps"`
	Run     *runSummary `json:"last_run,omitempty"` // última ejecución conocida, si la hay
}

// stepView describe un paso tal como está configurado (no cómo fue).
type stepView struct {
	Device  string            `json:"device,omitempty"`
	Command string            `json:"command,omitempty"`
	Params  map[string]string `json:"params,omitempty"`
	WaitMS  int               `json:"wait_ms,omitempty"`
}

// runSummary resume una ejecución sin el detalle de cada paso, para no engordar
// el listado de macros.
type runSummary struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

func toMacroView(m config.Macro, last *core.Run) macroView {
	onErr := m.OnError
	if onErr == "" {
		onErr = config.OnErrorContinue
	}
	steps := make([]stepView, 0, len(m.Steps))
	for _, s := range m.Steps {
		steps = append(steps, stepView{Device: s.Device, Command: s.Command, Params: s.Params, WaitMS: s.WaitMS})
	}
	v := macroView{ID: m.ID, Name: m.Label(), OnError: onErr, Steps: steps}
	if last != nil {
		v.Run = &runSummary{ID: last.ID, Status: last.Status}
	}
	return v
}

// listMacros devuelve todas las macros configuradas, con el estado de su última
// ejecución: es lo que necesita un panel para pintar sus botones de escena.
func (s *Server) listMacros(w http.ResponseWriter, _ *http.Request) {
	macros := s.reg.Macros()
	views := make([]macroView, 0, len(macros))
	for _, m := range macros {
		last, _ := s.runner.Status(m.ID)
		views = append(views, toMacroView(m, last))
	}
	writeJSON(w, http.StatusOK, map[string]any{"macros": views})
}

func (s *Server) getMacro(w http.ResponseWriter, r *http.Request) {
	m, ok := s.reg.Macro(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "macro no encontrada")
		return
	}
	last, _ := s.runner.Status(m.ID)
	writeJSON(w, http.StatusOK, toMacroView(m, last))
}

// runMacro dispara una macro y responde 202 al instante, sin esperar a que
// termine: una escena de sala lleva esperas ("el proyector tarda en aceptar la
// entrada") y el botón que la pulsa no debe quedarse colgado esos segundos. El
// cuerpo trae dónde consultar cómo va.
//
// Admite POST (uso programático) y GET, por lo mismo que los comandos: hay
// paneles que solo saben abrir una URL.
func (s *Server) runMacro(w http.ResponseWriter, r *http.Request) {
	if httpsec.ReadOnly(r.Context()) {
		writeError(w, http.StatusForbidden, "token de solo lectura: no puede ejecutar macros")
		return
	}
	id := r.PathValue("id")
	run, err := s.runner.Start(id)
	switch {
	case errors.Is(err, core.ErrMacroNotFound):
		writeError(w, http.StatusNotFound, "macro no encontrada")
		return
	case errors.Is(err, core.ErrMacroRunning):
		// 409: no es un error del cliente que haya que reintentar sin más, es que
		// esa escena ya está en marcha. Se devuelve la ejecución viva para que el
		// panel pueda seguirla en vez de disparar otra en paralelo.
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "la macro ya se está ejecutando",
			"run":   currentRun(s, id),
		})
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.log.Info("macro lanzada", "macro", id, "run", run.ID, "token", httpsec.TokenName(r.Context()))
	writeJSON(w, http.StatusAccepted, map[string]any{
		"macro":      id,
		"run":        run,
		"status_url": "/api/macros/" + id + "/status",
	})
}

// currentRun devuelve la ejecución en curso de una macro (para el 409).
func currentRun(s *Server, id string) *core.Run {
	run, _ := s.runner.Status(id)
	return run
}

// macroStatus devuelve la última ejecución de la macro: el frontend la consulta
// tras el 202 hasta que "status" deja de ser "running".
func (s *Server) macroStatus(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.reg.Macro(id); !ok {
		writeError(w, http.StatusNotFound, "macro no encontrada")
		return
	}
	run, ok := s.runner.Status(id)
	if !ok {
		// La macro existe pero nunca se ha lanzado: no es un error, simplemente no
		// hay nada que contar todavía.
		writeJSON(w, http.StatusOK, map[string]any{"macro": id, "run": nil})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"macro": id, "run": run})
}

// getRun devuelve una ejecución concreta por su id (la que devolvió el 202).
func (s *Server) getRun(w http.ResponseWriter, r *http.Request) {
	run, ok := s.runner.Get(r.PathValue("runID"))
	if !ok {
		writeError(w, http.StatusNotFound, "ejecución no encontrada (o ya no se recuerda)")
		return
	}
	writeJSON(w, http.StatusOK, run)
}
