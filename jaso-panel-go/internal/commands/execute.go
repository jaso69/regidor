package commands

import (
	"context"
	"errors"
	"fmt"
	"time"

	"jaso-panel/internal/jasorc"
	"jaso-panel/internal/layout"
	"jaso-panel/internal/servers"
)

// CodigoError clasifica por qué un widget no se pudo ejecutar.
type CodigoError string

// Motivos por los que una ejecución se rechaza antes de tocar ningún equipo.
const (
	ErrNoEncontrado  CodigoError = "not_found"
	ErrNoEjecutable  CodigoError = "not_executable"
	ErrValorInvalido CodigoError = "bad_value"
)

// WidgetExecutionError es un fallo de ejecución que sí corta (a diferencia de un equipo
// caído, que se reporta en el parte del paso y no interrumpe la macro).
type WidgetExecutionError struct {
	Codigo  CodigoError
	Mensaje string
}

func (e *WidgetExecutionError) Error() string { return e.Mensaje }

// Paso es el parte de un paso de la ejecución.
type Paso struct {
	Step   int                  `json:"step"`
	OK     bool                 `json:"ok"`
	Result jasorc.CommandResult `json:"result,omitempty"`
	Error  *jasorc.Failure      `json:"error,omitempty"`
}

// Deps son las dependencias de la ejecución.
type Deps struct {
	Registro *servers.Registry
	Cerrojo  *DeviceLock
}

// Entrada es lo que la tablet manda al pulsar: el gesto (vacío = toque); en un slider, el valor, y
// en una matriz, los cruces.
type Entrada struct {
	Valor  any
	Gesto  layout.Trigger
	Cruces []string
}

// EjecutarWidget ejecuta un widget **del layout de ese panel**, y nada más.
//
// Aquí está la autorización del runtime, y por eso no se acepta un `deviceId` suelto: una
// tablet emparejada al Aula 3 no puede apagar el proyector del auditorio aunque alguien
// manipule la petición desde el navegador. Lo único que la tablet elige es *qué botón de su
// propio panel* pulsa, con qué gesto (`press`, `hold`, `release`; solo los que el editor
// declaró para ese elemento), y —en un slider— un número que se valida contra el rango que
// el editor declaró.
//
// Devuelve un parte por paso. Un botón o un slider tienen un paso; una macro, uno por
// comando. Los fallos de un equipo **no cortan** la ejecución: «Apagar la sala» con el
// proyector desenchufado apaga la luz igualmente y reporta que el proyector no contestó.
func EjecutarWidget(ctx context.Context, l layout.Layout, widgetID string, entrada Entrada, deps Deps) ([]Paso, error) {
	widget, existe := layout.FindWidget(l, widgetID)
	if !existe {
		return nil, &WidgetExecutionError{Codigo: ErrNoEncontrado, Mensaje: "ese widget no está en tu panel"}
	}

	pasos, err := pasosDe(widget, entrada)
	if err != nil {
		return nil, err
	}

	resultados := make([]Paso, 0, len(pasos))
	for i, paso := range pasos {
		// Los equipos AV son lentos: la espera es parte de la receta del integrador.
		if paso.DelayMs != nil && *paso.DelayMs > 0 {
			select {
			case <-time.After(time.Duration(*paso.DelayMs) * time.Millisecond):
			case <-ctx.Done():
				return resultados, ctx.Err()
			}
		}
		resultados = append(resultados, ejecutarPaso(ctx, i, paso, deps))
	}
	return resultados, nil
}

// pasosDe son los comandos concretos que un widget dispara, ya con el valor del slider
// resuelto.
func pasosDe(widget layout.Widget, entrada Entrada) ([]layout.MacroStep, error) {
	if entrada.Gesto != "" && entrada.Gesto != layout.TriggerPress {
		// Mantener o soltar solo ejecutan lo que el editor colgó de ese gesto. Un elemento sin
		// ese gesto no cae en su acción de toque: «soltar» no puede volver a encender nada.
		action := layout.GestureActionOf(widget, entrada.Gesto)
		if action == nil {
			gesto := "soltar"
			if entrada.Gesto == layout.TriggerHold {
				gesto = "mantener pulsado"
			}
			return nil, &WidgetExecutionError{
				Codigo:  ErrNoEjecutable,
				Mensaje: "este elemento no hace nada al " + gesto,
			}
		}
		return []layout.MacroStep{{Ref: action.Ref, Command: action.Command, Params: action.Params}}, nil
	}

	switch widget.Kind {
	case layout.KindButton:
		paso := layout.MacroStep{Command: widget.Command, Params: widget.Params}
		if widget.Ref != nil {
			paso.Ref = *widget.Ref
		}
		return []layout.MacroStep{paso}, nil

	case layout.KindSlider:
		numero, err := leerValorDeSlider(widget, entrada.Valor)
		if err != nil {
			return nil, err
		}
		param := widget.Param
		if param == "" {
			param = "value"
		}
		paso := layout.MacroStep{Command: widget.Command, Params: layout.Params{param: numero}}
		if widget.Ref != nil {
			paso.Ref = *widget.Ref
		}
		return []layout.MacroStep{paso}, nil

	case layout.KindMacro:
		// Sin atomicidad: jaso-rc no la ofrece (§7.5). Pero con orden garantizado, ejecutado
		// en el servidor, y con un solo viaje desde la tablet.
		return widget.Steps, nil

	case layout.KindMatrix:
		if err := comprobarCruces(widget, entrada.Cruces); err != nil {
			return nil, err
		}
		pasos := make([]layout.MacroStep, 0, len(entrada.Cruces))
		for _, c := range entrada.Cruces {
			pasos = append(pasos, layout.MacroStep{Ref: *widget.Ref, Command: c})
		}
		return pasos, nil
	}

	// Un elemento presentacional (etiqueta, imagen, icono) con `action` dispara su comando
	// como un botón. Sin `action` es decorativo y no ejecuta nada: se falla seguro.
	if action := layout.ActionOf(widget); action != nil {
		return []layout.MacroStep{{Ref: action.Ref, Command: action.Command, Params: action.Params}}, nil
	}

	return nil, &WidgetExecutionError{
		Codigo:  ErrNoEjecutable,
		Mensaje: fmt.Sprintf("un widget %q no ejecuta nada", widget.Kind),
	}
}

// comprobarCruces: los que pide la tablet son de esa matriz, y a cada salida va una sola entrada.
func comprobarCruces(widget layout.Widget, cruces []string) error {
	mal := func(mensaje string) error {
		return &WidgetExecutionError{Codigo: ErrValorInvalido, Mensaje: mensaje}
	}
	if len(cruces) == 0 {
		return mal("la matriz necesita los cruces")
	}
	salidas, usadas := map[string]string{}, map[string]bool{}
	for _, c := range layout.CrossesOf(widget) {
		salidas[c.Command] = c.Output
	}
	for _, c := range cruces {
		salida, hay := salidas[c]
		if !hay {
			return mal("ese cruce no está en la matriz")
		}
		if usadas[salida] {
			return mal("una salida solo puede tener una entrada")
		}
		usadas[salida] = true
	}
	return nil
}

func ejecutarPaso(ctx context.Context, indice int, paso layout.MacroStep, deps Deps) Paso {
	resultado, err := ConCerrojo(deps.Cerrojo, paso.Ref, func() (jasorc.CommandResult, error) {
		cliente, err := deps.Registro.Client(paso.Ref.ServerID)
		if err != nil {
			return nil, err
		}
		return cliente.RunCommand(ctx, paso.Ref.DeviceID, paso.Command, jasorc.CommandParams(paso.Params))
	})
	if err == nil {
		return Paso{Step: indice, OK: true, Result: resultado}
	}

	// Un equipo caído es el fallo más común en producción (§5): un proyector desenchufado.
	// Se registra en el parte y la macro sigue con el resto de pasos.
	var fallo *jasorc.Error
	if errors.As(err, &fallo) {
		failure := fallo.Failure()
		return Paso{Step: indice, OK: false, Error: &failure}
	}
	// Un servidor borrado o un error de programación sí cortan: no hay nada que reportar.
	return Paso{Step: indice, OK: false, Error: &jasorc.Failure{
		Kind:      jasorc.KindServerError,
		Message:   err.Error(),
		Retryable: false,
	}}
}

// leerValorDeSlider valida el valor contra el rango que fijó el editor.
//
// Se exige un número de verdad, sin coerción: en JavaScript `Number(null)`, `Number("")` y
// `Number(false)` valen 0, que está dentro de casi cualquier rango, así que mandar `null` a
// un slider apagaría la luz. En Go el problema es el mismo por otra puerta: un JSON `null`
// llega como nil y un `"50"` llega como string.
func leerValorDeSlider(widget layout.Widget, valor any) (float64, error) {
	numero, ok := valor.(float64)
	if !ok {
		return 0, &WidgetExecutionError{Codigo: ErrValorInvalido, Mensaje: "el slider necesita un número"}
	}
	if widget.Min == nil || widget.Max == nil {
		return 0, &WidgetExecutionError{Codigo: ErrValorInvalido, Mensaje: "el slider no tiene rango declarado"}
	}
	if numero < *widget.Min || numero > *widget.Max {
		return 0, &WidgetExecutionError{
			Codigo:  ErrValorInvalido,
			Mensaje: fmt.Sprintf("el valor debe estar entre %v y %v", *widget.Min, *widget.Max),
		}
	}
	return numero, nil
}
