package jasorc

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// MacrosID es el equipo que hace de las macros de la sala: cada una es una orden suya. Así se ponen en
// un mando, se autorizan y se comprueban como las de cualquier otro. Un equipo de verdad no se llama así.
const MacrosID = "@macros"

// Cuánto se espera a que una macro termine, para poder decir en la tablet si algo ha fallado. Una más
// larga sigue sola.
var (
	esperaMacro = 8 * time.Second
	pasoMacro   = 200 * time.Millisecond
)

type macroRun struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Steps  []struct {
		Device string `json:"device"`
		Status string `json:"status"`
	} `json:"steps"`
}

// macros devuelve las de la sala como un equipo, o nil si no hay ninguna.
func (c *Client) macros(ctx context.Context) (*DeviceView, error) {
	var cuerpo struct {
		Macros []struct {
			ID    string        `json:"id"`
			Name  string        `json:"name"`
			Steps []ControlStep `json:"steps"`
		} `json:"macros"`
	}
	if err := c.pedir(ctx, http.MethodGet, "/api/macros", nil, defaultTimeout, &cuerpo); err != nil {
		var fallo *Error
		if errors.As(err, &fallo) && fallo.Kind == KindNotFound {
			return nil, nil // un jaso-rc anterior a las macros
		}
		return nil, err
	}
	if len(cuerpo.Macros) == 0 {
		return nil, nil
	}
	equipo := &DeviceView{ID: MacrosID, Driver: "macros"}
	for _, m := range cuerpo.Macros {
		nombre := m.Name
		if nombre == "" {
			nombre = m.ID
		}
		pasos := slices.DeleteFunc(m.Steps, func(p ControlStep) bool { return p.Device == "" })
		equipo.Commands = append(equipo.Commands, m.ID)
		equipo.Controls = append(equipo.Controls, Control{Command: m.ID, Label: nombre, Kind: "button", Steps: pasos})
	}
	return equipo, nil
}

// runMacro lanza una macro y espera un poco a ver cómo acaba.
func (c *Client) runMacro(ctx context.Context, id string) (CommandResult, error) {
	ruta := "/api/macros/" + url.PathEscape(id)
	var cuerpo struct {
		Run *macroRun `json:"run"`
	}
	if err := c.pedir(ctx, http.MethodPost, ruta+"/run", nil, commandTimeout, &cuerpo); err != nil {
		var fallo *Error
		if errors.As(err, &fallo) {
			switch fallo.Status {
			case http.StatusConflict:
				fallo.Message = "Ya se está haciendo."
			case http.StatusNotFound:
				fallo.Message = "Esa macro ya no existe."
			}
		}
		return nil, err
	}
	if cuerpo.Run == nil {
		return CommandResult{}, nil
	}
	lanzada := cuerpo.Run.ID
	for limite := time.Now().Add(esperaMacro); cuerpo.Run.Status == "running" && time.Now().Before(limite); {
		select {
		case <-time.After(pasoMacro):
		case <-ctx.Done():
			return CommandResult{}, nil
		}
		cuerpo.Run = nil
		// Ya está lanzada: no saber cómo va no es un fallo suyo.
		if err := c.pedir(ctx, http.MethodGet, ruta+"/status", nil, defaultTimeout, &cuerpo); err != nil || cuerpo.Run == nil || cuerpo.Run.ID != lanzada {
			return CommandResult{}, nil
		}
	}
	if cuerpo.Run.Status == "error" || cuerpo.Run.Status == "aborted" {
		var mal []string
		vistos := map[string]bool{}
		for _, paso := range cuerpo.Run.Steps {
			if paso.Status == "error" && paso.Device != "" && !vistos[paso.Device] {
				vistos[paso.Device] = true
				mal = append(mal, paso.Device)
			}
		}
		return nil, &Error{Kind: KindDeviceError, Status: http.StatusBadGateway, Detail: "macro " + id + " con fallos", Message: "Ha fallado: " + strings.Join(mal, ", ")}
	}
	return CommandResult{}, nil
}
