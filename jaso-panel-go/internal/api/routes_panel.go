package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"jaso-panel/internal/commands"
	"jaso-panel/internal/jasorc"
	"jaso-panel/internal/layout"
	"jaso-panel/internal/layouts"
	"jaso-panel/internal/panels"
	"jaso-panel/internal/servers"
	"jaso-panel/internal/status"
)

// --- runtime de la tablet ---
//
// No usa la cookie del editor: una credencial propia, opaca y revocable por panel. Una
// tablet solo puede leer su layout y ejecutar los widgets que ese layout contiene.

// emparejarPanel es el ÚNICO endpoint del runtime sin credencial: es el que la entrega.
func (a *App) emparejarPanel(w http.ResponseWriter, r *http.Request) {
	var cuerpo struct {
		Code string `json:"code"`
	}
	if err := leerJSON(r, &cuerpo); err != nil || strings.TrimSpace(cuerpo.Code) == "" {
		escribirError(w, http.StatusBadRequest, "falta el código")
		return
	}

	panelID, credencial, ok, err := a.deps.Panels.RedeemPairingCode(cuerpo.Code, a.ahora())
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	if !ok {
		escribirError(w, http.StatusUnauthorized, "código no válido o caducado")
		return
	}

	panel, _, err := a.deps.Panels.Get(panelID)
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	a.deps.Log.Info("panel emparejado", "panelId", panel.ID)
	escribirJSON(w, http.StatusOK, map[string]any{"credential": credencial, "panel": panel})
}

func (a *App) panelActual(w http.ResponseWriter, r *http.Request, panel panels.View) {
	documento, existe, err := a.deps.Layouts.Doc(panel.LayoutID)
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	if !existe {
		escribirError(w, http.StatusInternalServerError, "el panel no tiene layout")
		return
	}

	validacion := layouts.Validar(r.Context(), documento, a.deps.Registry, a.deps.Servers)
	escribirJSON(w, http.StatusOK, map[string]any{
		"panel":  map[string]any{"id": panel.ID, "name": panel.Name},
		"layout": documento,
		// El runtime pinta deshabilitados los widgets rotos y no lanza la petición.
		"brokenWidgets": validacion.Problems,
		"capabilities":  capacidadesDe(documento, a.deps.Servers),
		// Lo que hace cada macro de la sala que hay en el mando: su botón se ilumina cuando está hecho.
		"macros": a.macrosDe(r.Context(), documento),
	})
}

// flujoDeEstado es el estado en vivo de los equipos del panel.
//
// No lleva `:id`: la tablet se identifica por su credencial, como en todo el runtime, y así
// no puede pedir el flujo de otra sala. Veinte tablets abren veinte flujos y jaso-rc sigue
// viendo un `GET /status` por equipo y ciclo: el motor lo garantiza, esto solo reparte.
func (a *App) flujoDeEstado(w http.ResponseWriter, r *http.Request, panel panels.View) {
	documento, existe, err := a.deps.Layouts.Doc(panel.LayoutID)
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	if !existe {
		escribirError(w, http.StatusInternalServerError, "el panel no tiene layout")
		return
	}

	refs := layout.DeviceRefsOf(documento)
	// También los equipos de las macros, aunque no tengan nada suyo en el mando.
	for serverID, macros := range a.macrosDe(r.Context(), documento) {
		for _, pasos := range macros {
			for _, p := range pasos {
				refs = append(refs, layout.Ref{ServerID: serverID, DeviceID: p.Device})
			}
		}
	}
	propios := make(map[string]bool, len(refs))
	refsMotor := make([]status.Ref, 0, len(refs))
	for _, ref := range refs {
		if propios[ref.Key()] {
			continue
		}
		propios[ref.Key()] = true
		refsMotor = append(refsMotor, status.Ref{ServerID: ref.ServerID, DeviceID: ref.DeviceID})
	}

	flujo, err := status.AbrirFlujo(w, r)
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	a.registrarFlujo(flujo)

	// Lo primero, todo lo que ya se sabe: la tablet número veinte pinta la sala entera
	// —incluido qué equipos están ocupados ahora mismo— sin que jaso-rc se entere de que
	// ha llegado.
	ocupados := []layout.Ref{}
	for _, ref := range a.deps.Lock.BusyRefs() {
		if propios[ref.Key()] {
			ocupados = append(ocupados, ref)
		}
	}
	_ = flujo.Enviar("snapshot", map[string]any{
		"type":    "snapshot",
		"devices": a.deps.Status.Known(refsMotor),
		"busy":    ocupados,
	})

	baja := a.deps.Status.Subscribe(refsMotor, func(instantanea status.Snapshot) {
		_ = flujo.Enviar("update", map[string]any{"type": "update", "device": instantanea})
	})
	// El candado es global: se filtra a los equipos de este layout, o la tablet del Aula 3
	// se enteraría de que el auditorio está ocupado.
	bajaOcupado := a.deps.Lock.OnBusyChange(func(ref layout.Ref, ocupado bool) {
		if !propios[ref.Key()] {
			return
		}
		_ = flujo.Enviar("busy", map[string]any{"type": "busy", "ref": ref, "busy": ocupado})
	})

	flujo.AlCerrar(func() {
		baja()
		bajaOcupado()
		a.olvidarFlujo(flujo)
	})

	// El manejador no devuelve hasta que el cliente se va: con net/http, devolver cerraría
	// el cuerpo de la respuesta.
	<-flujo.Listo()
}

func (a *App) ejecutarWidget(w http.ResponseWriter, r *http.Request, panel panels.View) {
	widgetID := r.PathValue("widgetId")

	documento, existe, err := a.deps.Layouts.Doc(panel.LayoutID)
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	if !existe {
		escribirError(w, http.StatusInternalServerError, "el panel no tiene layout")
		return
	}

	var cuerpo struct {
		Value    any            `json:"value"`
		Trigger  layout.Trigger `json:"trigger"`
		Commands []string       `json:"commands"`
	}
	if err := leerJSON(r, &cuerpo); err != nil {
		escribirError(w, http.StatusBadRequest, "cuerpo inválido")
		return
	}
	switch cuerpo.Trigger {
	case "", layout.TriggerPress, layout.TriggerHold, layout.TriggerRelease, layout.TriggerMute, layout.TriggerUnmute:
	default:
		escribirError(w, http.StatusBadRequest, "cuerpo inválido")
		return
	}

	entrada := commands.Entrada{Valor: cuerpo.Value, Gesto: cuerpo.Trigger, Cruces: cuerpo.Commands}
	resultados, err := commands.EjecutarWidget(r.Context(), documento, widgetID, entrada, commands.Deps{
		Registro: a.deps.Registry,
		Cerrojo:  a.deps.Lock,
	})
	// La macro la hace jaso-rc: aquí no se sabe de sus equipos hasta que se les pregunta.
	if widget, hay := layout.FindWidget(documento, widgetID); hay {
		for serverID, macros := range a.macrosDe(r.Context(), layout.Layout{Pages: []layout.Page{{Widgets: []layout.Widget{widget}}}}) {
			for _, pasos := range macros {
				for _, p := range pasos {
					a.deps.Status.Refresh(status.Ref{ServerID: serverID, DeviceID: p.Device})
				}
			}
		}
	}
	if err != nil {
		var ejecucion *commands.WidgetExecutionError
		if errors.As(err, &ejecucion) {
			codigo := http.StatusBadRequest
			if ejecucion.Codigo == commands.ErrNoEncontrado {
				codigo = http.StatusNotFound
			}
			escribirError(w, codigo, ejecucion.Mensaje)
			return
		}
		a.errorInterno(w, err)
		return
	}

	// Un botón o un slider son UNA sola acción: si el equipo no respondió, la petición no
	// hizo nada y se dice con un 502 «el equipo no respondió», no con un 200 a medias. Una
	// macro, o una matriz, siempre responde 200 con el parte: apagó lo que pudo, y no calla lo que no.
	if widget, hay := layout.FindWidget(documento, widgetID); hay &&
		widget.Kind != layout.KindMacro && widget.Kind != layout.KindMatrix && len(resultados) > 0 &&
		!resultados[0].OK && resultados[0].Error != nil {

		fallo := resultados[0].Error
		escribirJSON(w, http.StatusBadGateway, map[string]any{
			"error":     fallo.Message,
			"kind":      fallo.Kind,
			"retryable": fallo.Retryable,
		})
		return
	}

	escribirJSON(w, http.StatusOK, map[string]any{"results": resultados})
}

// macrosDe son los pasos de las macros de la sala que usa un mando, por servidor y macro.
func (a *App) macrosDe(ctx context.Context, documento layout.Layout) map[string]map[string][]jasorc.ControlStep {
	salida := map[string]map[string][]jasorc.ControlStep{}
	for _, uso := range layout.CommandRefsOf(documento) {
		if uso.Ref.DeviceID != jasorc.MacrosID {
			continue
		}
		equipo, hay, err := a.deps.Registry.Device(ctx, uso.Ref.ServerID, jasorc.MacrosID)
		if err != nil || !hay {
			continue // sin saberlo, el botón funciona igual; solo que no se ilumina
		}
		for _, c := range equipo.Controls {
			if c.Command == uso.Command {
				if salida[uso.Ref.ServerID] == nil {
					salida[uso.Ref.ServerID] = map[string][]jasorc.ControlStep{}
				}
				salida[uso.Ref.ServerID][c.Command] = c.Steps
			}
		}
	}
	return salida
}

// capacidadesDe dice qué puede hacer el panel en cada servidor que su layout toca. Un token
// `readonly` no ejecuta comandos (§3.2): el runtime esconde las acciones en vez de fallar
// con un 403.
func capacidadesDe(documento layout.Layout, servidores *servers.Repo) map[string]string {
	capacidades := map[string]string{}
	for _, pagina := range documento.Pages {
		for _, widget := range pagina.Widgets {
			for _, ref := range layout.RefsOfWidget(widget) {
				if vista, existe, _ := servidores.Get(ref.ServerID); existe {
					capacidades[ref.ServerID] = string(vista.Capability)
				}
			}
		}
	}
	return capacidades
}
