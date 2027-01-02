package layout

import (
	"encoding/json"
	"strings"
	"testing"
)

// Mantener y soltar: los presets de una cámara se graban manteniendo pulsado, y el
// movimiento PTZ se para al soltar. Son comandos como cualquier otro y la autorización
// tiene que verlos. Portado de los casos de `layout.test.ts` y ampliado con la validación,
// que aquí es explícita.

func layoutDeCamara() Layout {
	cam := Ref{ServerID: "s1", DeviceID: "cam"}
	return Layout{
		SchemaVersion: SchemaVersion,
		Name:          "Cámara",
		Pages: []Page{{
			ID: "p1", Title: "Cámara", Columns: 6,
			Widgets: []Widget{
				{ID: "preset1", Kind: KindButton, W: 1, H: 1, Label: "Preset 1",
					Ref: &cam, Command: "preset_recall_1",
					Hold: &Hold{Action: Action{Ref: cam, Command: "preset_store_1"}}},
				{ID: "arriba", Kind: KindIcon, W: 1, H: 1, IconID: "camera",
					Action:  &Action{Ref: cam, Command: "tilt_up"},
					Release: &Action{Ref: Ref{ServerID: "s1", DeviceID: "cam-stop"}, Command: "ptz_stop"}},
			},
		}},
	}
}

func TestValidarAceptaHoldYRelease(t *testing.T) {
	if err := Validar(layoutDeCamara()); err != nil {
		t.Fatalf("un layout con hold y release debería validar: %v", err)
	}
}

func TestLosComandosDeMantenerYSoltarCuentanParaLaAutorizacion(t *testing.T) {
	comandos := map[string]bool{}
	for _, c := range CommandRefsOf(layoutDeCamara()) {
		comandos[c.Ref.DeviceID+" "+c.Command] = true
	}
	for _, esperado := range []string{"cam preset_recall_1", "cam preset_store_1", "cam tilt_up", "cam-stop ptz_stop"} {
		if !comandos[esperado] {
			t.Errorf("falta el par (%s) en la autorización: %v", esperado, comandos)
		}
	}

	sondeados := map[string]bool{}
	for _, ref := range DeviceRefsOf(layoutDeCamara()) {
		sondeados[ref.DeviceID] = true
	}
	if !sondeados["cam-stop"] {
		t.Errorf("el equipo de un release también se sondea: %v", sondeados)
	}
}

func TestGestureActionOfDevuelveSoloElGestoDeclarado(t *testing.T) {
	widgets := layoutDeCamara().Pages[0].Widgets
	preset, arriba := widgets[0], widgets[1]

	if a := GestureActionOf(preset, TriggerHold); a == nil || a.Command != "preset_store_1" {
		t.Errorf("hold del preset = %+v", a)
	}
	if a := GestureActionOf(preset, TriggerRelease); a != nil {
		t.Errorf("el preset no tiene release: %+v", a)
	}
	if a := GestureActionOf(arriba, TriggerRelease); a == nil || a.Command != "ptz_stop" {
		t.Errorf("release de la flecha = %+v", a)
	}
	if a := GestureActionOf(arriba, TriggerHold); a != nil {
		t.Errorf("la flecha no tiene hold: %+v", a)
	}
	// El toque no es un gesto «extra»: lo resuelve la ejecución con el enlace de siempre.
	if a := GestureActionOf(preset, TriggerPress); a != nil {
		t.Errorf("press no debería devolver nada: %+v", a)
	}
}

func TestMantenerDuraDosSegundosPorDefecto(t *testing.T) {
	if ms := HoldMsOf(Hold{}); ms != 2000 {
		t.Errorf("por defecto = %d, se esperaba 2000", ms)
	}
	if ms := HoldMsOf(Hold{Ms: ptr(800)}); ms != 800 {
		t.Errorf("con ms = %d, se esperaba 800", ms)
	}
}

func TestValidarRechazaGestosMalMontados(t *testing.T) {
	cam := Ref{ServerID: "s1", DeviceID: "cam"}
	casos := []struct {
		nombre string
		tocar  func(l *Layout)
		espera string
	}{
		{"un roce no graba un preset", func(l *Layout) { l.Pages[0].Widgets[0].Hold.Ms = ptr(100) }, "hold.ms"},
		{"ni hay que esperar un minuto", func(l *Layout) { l.Pages[0].Widgets[0].Hold.Ms = ptr(60_000) }, "hold.ms"},
		{"un aviso que no cabe en pantalla", func(l *Layout) { l.Pages[0].Widgets[0].Hold.Message = strings.Repeat("a", 121) }, "hold.message"},
		{"hold sin comando", func(l *Layout) { l.Pages[0].Widgets[0].Hold.Action.Command = "" }, "command"},
		{"release sin ref", func(l *Layout) { l.Pages[0].Widgets[1].Release.Ref = Ref{} }, "ref"},
		{"un slider no se mantiene", func(l *Layout) {
			minimo, maximo, paso := 0.0, 100.0, 1.0
			l.Pages[0].Widgets = append(l.Pages[0].Widgets, Widget{
				ID: "zoom", Kind: KindSlider, W: 1, H: 1, Label: "Zoom", Ref: &cam, Command: "zoom",
				Min: &minimo, Max: &maximo, Step: &paso,
				Release: &Action{Ref: cam, Command: "ptz_stop"},
			})
		}, "no admite mantener ni soltar"},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			l := layoutDeCamara()
			caso.tocar(&l)
			err := Validar(l)
			if err == nil {
				t.Fatal("se esperaba un error")
			}
			if !strings.Contains(err.Error(), caso.espera) {
				t.Errorf("error = %q, debería mencionar %q", err, caso.espera)
			}
		})
	}
}

// La pregunta antes de grabar no se puede perder al guardar el mando: sin ella, mantener pulsado grabaría.
func TestPreguntarAntesDeGrabar(t *testing.T) {
	var h Hold
	if err := json.Unmarshal([]byte(`{"ms":4000,"ask":true,"action":{"ref":{"serverId":"s","deviceId":"m"},"command":"scene_7_save"}}`), &h); err != nil || !h.Ask {
		t.Fatalf("%+v %v", h, err)
	}
	if b, _ := json.Marshal(h); !strings.Contains(string(b), `"ask":true`) {
		t.Errorf("se pierde la pregunta: %s", b)
	}
}
