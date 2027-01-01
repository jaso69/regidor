package web

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"jaso-rc/internal/config"
	"jaso-rc/internal/core"

	"regidor-idioma"
)

// macroView es la representación de una macro para las plantillas.
type macroView struct {
	ID      string
	Name    string
	OnError string
	Steps   int
	Run     *core.Run // última ejecución, si la hay
}

// deviceCommands agrupa los comandos de un equipo para ofrecerlos como chips en
// el formulario, igual que el catálogo del driver en el alta de equipos.
type deviceCommands struct {
	ID       string
	Commands []string
}

// macrosPage lista las macros con el estado de su última ejecución y un botón
// para dispararlas.
func (s *Server) macrosPage(w http.ResponseWriter, _ *http.Request) {
	macros := s.reg.Macros()
	views := make([]macroView, 0, len(macros))
	for _, m := range macros {
		run, _ := s.runner.Status(m.ID)
		views = append(views, macroView{
			ID: m.ID, Name: m.Label(), OnError: onErrorLabel(m), Steps: len(m.Steps), Run: run,
		})
	}
	s.render(w, "macros.html", map[string]any{
		"Title": "Macros", "Nav": "macros", "Macros": views,
	})
}

// onErrorLabel traduce la política de fallo a algo legible en la tabla.
func onErrorLabel(m config.Macro) string {
	if m.AbortOnError() {
		return "abort"
	}
	return "continue"
}

// runMacroUI dispara la macro y devuelve el fragmento de estado, que se va
// refrescando solo mientras la ejecución siga viva.
func (s *Server) runMacroUI(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	run, err := s.runner.Start(id)
	switch {
	case errors.Is(err, core.ErrMacroNotFound):
		http.NotFound(w, r)
		return
	case errors.Is(err, core.ErrMacroRunning):
		// Ya está en marcha: se enseña esa ejecución en vez de lanzar otra encima.
		run, _ = s.runner.Status(id)
	case err != nil:
		http.Error(w, idioma.Para(w, err.Error()), http.StatusInternalServerError)
		return
	}
	s.renderRun(w, id, run)
}

// macroStatusUI devuelve el fragmento con el estado de la última ejecución.
func (s *Server) macroStatusUI(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.reg.Macro(id); !ok {
		http.NotFound(w, r)
		return
	}
	run, _ := s.runner.Status(id)
	s.renderRun(w, id, run)
}

// renderRun pinta el fragmento de una ejecución. El propio fragmento pide el
// siguiente refresco solo mientras la macro siga corriendo (Polling): cuando
// termina, el HTML que se devuelve ya no trae el disparador y el sondeo para.
func (s *Server) renderRun(w http.ResponseWriter, macroID string, run *core.Run) {
	data := map[string]any{"MacroID": macroID, "Run": run}
	if run != nil {
		data["Polling"] = !run.Done()
		data["Failed"] = failedSteps(run)
	}
	s.partial(w, "macro-run", data)
}

// failedSteps resume los pasos que fallaron, que es lo único que hay que leer
// cuando una escena sale mal.
func failedSteps(run *core.Run) []string {
	var out []string
	for _, st := range run.Steps {
		if st.Status != core.StatusOK && st.Status != "skipped" {
			out = append(out, fmt.Sprintf("#%d %s·%s: %s", st.Index, st.Device, st.Command, st.Error))
		}
	}
	return out
}

// newMacroPage muestra el formulario de alta vacío.
func (s *Server) newMacroPage(w http.ResponseWriter, _ *http.Request) {
	s.renderMacroForm(w, config.Macro{OnError: config.OnErrorContinue}, "", true, "")
}

// editMacroPage muestra el formulario relleno con una macro existente.
func (s *Server) editMacroPage(w http.ResponseWriter, r *http.Request) {
	m, ok := s.reg.Macro(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	s.renderMacroForm(w, m, stepsToText(m.Steps), false, "")
}

// createMacro procesa el alta de una macro nueva.
func (s *Server) createMacro(w http.ResponseWriter, r *http.Request) {
	form, text, err := parseMacroForm(r)
	if err != nil {
		s.renderMacroForm(w, form, text, true, err.Error())
		return
	}
	if _, exists := s.reg.Macro(form.ID); exists {
		s.renderMacroForm(w, form, text, true, "ya existe una macro con id "+form.ID)
		return
	}
	if err := s.applyMacros(append(s.reg.Macros(), form)); err != nil {
		s.renderMacroForm(w, form, text, true, err.Error())
		return
	}
	http.Redirect(w, r, "/ui/macros", http.StatusSeeOther)
}

// updateMacro procesa la edición de una macro existente (el id no cambia).
func (s *Server) updateMacro(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	form, text, err := parseMacroForm(r)
	if err != nil {
		form.ID = id
		s.renderMacroForm(w, form, text, false, err.Error())
		return
	}
	form.ID = id
	next := s.reg.Macros()
	found := false
	for i := range next {
		if next[i].ID == id {
			next[i] = form
			found = true
			break
		}
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	if err := s.applyMacros(next); err != nil {
		s.renderMacroForm(w, form, text, false, err.Error())
		return
	}
	http.Redirect(w, r, "/ui/macros", http.StatusSeeOther)
}

// deleteMacro elimina una macro.
func (s *Server) deleteMacro(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	current := s.reg.Macros()
	next := make([]config.Macro, 0, len(current))
	for _, m := range current {
		if m.ID != id {
			next = append(next, m)
		}
	}
	if len(next) == len(current) {
		http.NotFound(w, r)
		return
	}
	if err := s.applyMacros(next); err != nil {
		http.Error(w, idioma.Para(w, err.Error()), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/ui/macros", http.StatusSeeOther)
}

// applyMacros persiste y publica las macros.
func (s *Server) applyMacros(macros []config.Macro) error {
	if err := s.reg.ApplyMacros(macros); err != nil {
		s.log.Warn("guardado de macros fallido", "error", err)
		return err
	}
	s.log.Info("macros actualizadas", "macros", len(macros))
	return nil
}

// renderMacroForm pinta el formulario. El texto de los pasos se pasa aparte del
// config.Macro para poder devolver al usuario lo que escribió cuando el parseo
// falla, en vez de un formulario vacío que le obligue a teclearlo todo otra vez.
func (s *Server) renderMacroForm(w http.ResponseWriter, form config.Macro, stepsText string, isNew bool, errMsg string) {
	action := "/ui/macros"
	if !isNew {
		action = "/ui/macros/" + form.ID
	}
	s.render(w, "macro_form.html", map[string]any{
		"Title": "Macro", "Nav": "macros",
		"Form": form, "StepsText": stepsText, "IsNew": isNew, "Action": action, "Error": errMsg,
		"Devices": s.deviceCommandList(),
	})
}

// deviceCommandList lista los equipos con sus comandos, para los chips del
// formulario: así los pasos se componen pinchando, sin memorizar nombres.
func (s *Server) deviceCommandList() []deviceCommands {
	list := s.reg.List()
	out := make([]deviceCommands, 0, len(list))
	for _, d := range list {
		cmds := d.Commands()
		sort.Strings(cmds)
		out = append(out, deviceCommands{ID: d.Cfg.ID, Commands: cmds})
	}
	return out
}

// parseMacroForm construye la macro a partir del formulario. Devuelve también el
// texto de los pasos tal cual llegó, para poder repintarlo si hay error.
func parseMacroForm(r *http.Request) (config.Macro, string, error) {
	if err := r.ParseForm(); err != nil {
		return config.Macro{}, "", err
	}
	text := r.FormValue("steps")
	m := config.Macro{
		ID:      strings.TrimSpace(r.FormValue("id")),
		Name:    strings.TrimSpace(r.FormValue("name")),
		OnError: strings.TrimSpace(r.FormValue("on_error")),
	}
	steps, err := parseSteps(text)
	if err != nil {
		return m, text, err
	}
	m.Steps = steps
	return m, text, nil
}

// parseSteps traduce el textarea a pasos. Una línea por paso, en el mismo estilo
// que los comandos de un equipo:
//
//	proyector: power_on          → ejecuta el comando en el equipo
//	esperar: 3000                → espera 3 s antes de seguir
//	dali-sala: dim value=128     → comando con parámetros
//
// Las líneas vacías y las que empiezan por # se ignoran.
func parseSteps(text string) ([]config.MacroStep, error) {
	var steps []config.MacroStep
	for i, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		left, right, ok := strings.Cut(line, ":")
		if !ok {
			return nil, fmt.Errorf("línea %d: falta el ':' (usa «equipo: comando» o «esperar: 3000»)", i+1)
		}
		left, right = strings.TrimSpace(left), strings.TrimSpace(right)
		if left == "" || right == "" {
			return nil, fmt.Errorf("línea %d: paso incompleto: %q", i+1, line)
		}

		if isWaitWord(left) {
			ms, err := strconv.Atoi(right)
			if err != nil {
				return nil, fmt.Errorf("línea %d: la espera se escribe en milisegundos: %q", i+1, right)
			}
			steps = append(steps, config.MacroStep{WaitMS: ms})
			continue
		}

		fields := strings.Fields(right)
		step := config.MacroStep{Device: left, Command: fields[0]}
		for _, f := range fields[1:] {
			k, v, ok := strings.Cut(f, "=")
			if !ok || k == "" {
				return nil, fmt.Errorf("línea %d: parámetro mal escrito: %q (usa clave=valor)", i+1, f)
			}
			if step.Params == nil {
				step.Params = map[string]string{}
			}
			step.Params[k] = v
		}
		steps = append(steps, step)
	}
	if len(steps) == 0 {
		return nil, errors.New("la macro no tiene pasos")
	}
	return steps, nil
}

// waitWords son las formas admitidas de escribir una espera. Se aceptan las dos
// (la castellana y la del YAML) porque el fichero de configuración se escribe con
// 'wait_ms' y la UI en castellano: quien haya visto una, reconoce la otra.
var waitWords = map[string]bool{"esperar": true, "wait": true, "wait_ms": true}

func isWaitWord(s string) bool { return waitWords[strings.ToLower(s)] }

// stepsToText hace el camino inverso: los pasos guardados vuelven al textarea con
// el mismo formato con el que se escriben.
func stepsToText(steps []config.MacroStep) string {
	var b strings.Builder
	for _, s := range steps {
		if s.IsWait() {
			fmt.Fprintf(&b, "esperar: %d\n", s.WaitMS)
			continue
		}
		fmt.Fprintf(&b, "%s: %s", s.Device, s.Command)
		// Orden estable: un mapa en Go se recorre al azar, y sin esto el textarea
		// barajaría los parámetros en cada visita a la página.
		keys := make([]string, 0, len(s.Params))
		for k := range s.Params {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, " %s=%s", k, s.Params[k])
		}
		b.WriteString("\n")
	}
	return b.String()
}
