package layouts

import (
	"context"

	"jaso-panel/internal/jasorc"
	"jaso-panel/internal/layout"
	"jaso-panel/internal/servers"
)

// KindProblema clasifica por qué un widget apunta a algo que ya no existe.
type KindProblema string

// Motivos de un widget roto.
const (
	ProblemaServidorDesconocido KindProblema = "unknown_server"
	ProblemaEquipoDesconocido   KindProblema = "unknown_device"
	ProblemaComandoDesconocido  KindProblema = "unknown_command"
)

// Problema es un widget que **con certeza** apunta a algo que ya no existe.
type Problema struct {
	WidgetID string       `json:"widgetId"`
	Kind     KindProblema `json:"kind"`
	Message  string       `json:"message"`
}

// ServidorSinVerificar es una instancia que no se pudo consultar.
type ServidorSinVerificar struct {
	ServerID string `json:"serverId"`
	Reason   string `json:"reason"`
}

// Validacion es el resultado de comprobar un layout contra el registro en caliente.
type Validacion struct {
	// Problems: el runtime deshabilita estos widgets.
	Problems []Problema `json:"problems"`
	// UnverifiedServers: sus widgets NO aparecen en `problems`. No saber si un equipo
	// existe no es lo mismo que saber que no existe, y atenuar media pantalla porque una
	// instancia está reiniciando sería peor que dejarla intentarlo.
	UnverifiedServers []ServidorSinVerificar `json:"unverifiedServers"`
}

// Validar comprueba el layout contra el registro de jaso-rc.
//
// El registro cambia en caliente (§6.4): el integrador puede borrar un equipo o renombrar
// un comando mientras el layout sigue guardado. Esto lo detecta.
func Validar(ctx context.Context, documento layout.Layout, registro *servers.Registry,
	servidores *servers.Repo) Validacion {

	problemas := []Problema{}
	sinVerificar := []ServidorSinVerificar{}
	conocidos := map[string]map[string]jasorc.DeviceView{}

	for _, serverID := range idsDeServidores(documento) {
		if _, existe, _ := servidores.Get(serverID); !existe {
			continue // se reporta por widget, más abajo
		}
		equipos, err := registro.Devices(ctx, serverID, false)
		if err != nil {
			sinVerificar = append(sinVerificar, ServidorSinVerificar{ServerID: serverID, Reason: err.Error()})
			continue
		}
		porID := make(map[string]jasorc.DeviceView, len(equipos))
		for _, equipo := range equipos {
			porID[equipo.ID] = equipo
		}
		conocidos[serverID] = porID
	}

	for _, pagina := range documento.Pages {
		for _, widget := range pagina.Widgets {
			for _, uso := range usosDe(widget) {
				if problema := comprobar(widget.ID, uso, servidores, conocidos); problema != nil {
					problemas = append(problemas, *problema)
				}
			}
		}
	}

	return Validacion{Problems: problemas, UnverifiedServers: sinVerificar}
}

// Uso es un (equipo, comando) que un widget toca. `Command` va vacío en los widgets que
// solo observan (`status`).
type Uso struct {
	Ref     layout.Ref
	Command string
}

func comprobar(widgetID string, uso Uso, servidores *servers.Repo,
	conocidos map[string]map[string]jasorc.DeviceView) *Problema {

	if _, existe, _ := servidores.Get(uso.Ref.ServerID); !existe {
		return &Problema{
			WidgetID: widgetID,
			Kind:     ProblemaServidorDesconocido,
			Message:  "el servidor " + uso.Ref.ServerID + " ya no existe",
		}
	}

	equipos, verificable := conocidos[uso.Ref.ServerID]
	if !verificable {
		return nil // servidor no verificable; ya está en unverifiedServers
	}

	equipo, existe := equipos[uso.Ref.DeviceID]
	if !existe {
		return &Problema{
			WidgetID: widgetID,
			Kind:     ProblemaEquipoDesconocido,
			Message:  "el equipo \"" + uso.Ref.DeviceID + "\" ya no existe",
		}
	}

	if uso.Command != "" && !contiene(equipo.Commands, uso.Command) {
		return &Problema{
			WidgetID: widgetID,
			Kind:     ProblemaComandoDesconocido,
			Message:  "el equipo \"" + uso.Ref.DeviceID + "\" ya no publica el comando \"" + uso.Command + "\"",
		}
	}
	return nil
}

func usosDe(widget layout.Widget) []Uso {
	var usos []Uso
	switch widget.Kind {
	case layout.KindButton, layout.KindSlider:
		if widget.Ref != nil {
			usos = append(usos, Uso{Ref: *widget.Ref, Command: widget.Command})
		}
	case layout.KindStatus:
		if widget.Ref != nil {
			usos = append(usos, Uso{Ref: *widget.Ref})
		}
	case layout.KindMacro:
		for _, paso := range widget.Steps {
			usos = append(usos, Uso{Ref: paso.Ref, Command: paso.Command})
		}
	}
	// Un elemento presentacional (etiqueta, imagen, icono) con `action` también apunta a un
	// equipo y un comando: si no se comprueba, un binding colgado no se marcaría como roto.
	if action := layout.ActionOf(widget); action != nil {
		usos = append(usos, Uso{Ref: action.Ref, Command: action.Command})
	}
	// Lo mismo con mantener y soltar: un «grabar preset» que la cámara ya no publica es roto.
	for _, gesto := range layout.GestureActionsOf(widget) {
		usos = append(usos, Uso{Ref: gesto.Ref, Command: gesto.Command})
	}
	return usos
}

func idsDeServidores(documento layout.Layout) []string {
	vistos := map[string]bool{}
	var ids []string
	for _, pagina := range documento.Pages {
		for _, widget := range pagina.Widgets {
			for _, uso := range usosDe(widget) {
				if vistos[uso.Ref.ServerID] {
					continue
				}
				vistos[uso.Ref.ServerID] = true
				ids = append(ids, uso.Ref.ServerID)
			}
		}
	}
	return ids
}

func contiene(lista []string, valor string) bool {
	for _, v := range lista {
		if v == valor {
			return true
		}
	}
	return false
}
