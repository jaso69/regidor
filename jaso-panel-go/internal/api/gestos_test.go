package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"jaso-panel/internal/layout"
)

// Mantener y soltar, de punta a punta. Portado de `describe("gestos: mantener y soltar")`
// de `apps/server/src/routes/panel.test.ts` (6 casos).

var camaraMock = dispositivoMock{ID: "camara", Driver: "generic-tcp", Host: "192.168.1.60", Port: 5678,
	Commands: []string{"preset_recall_1", "preset_store_1", "tilt_up", "ptz_stop"}}

// nuevoArnesConCamara es el arnés de siempre más una cámara PTZ.
func nuevoArnesConCamara(t *testing.T) *arnes {
	t.Helper()
	return nuevoArnesCon(t, time.Second,
		dispositivoMock{ID: "proyector", Driver: "pjlink", Host: "192.168.1.50", Port: 4352,
			Commands: []string{"power_on", "power_off"}},
		dispositivoMock{ID: "luz", Driver: "dali-load", Host: "", Port: 0,
			Commands: []string{"on", "off", "level"}},
		camaraMock,
	)
}

// layoutDeCamara: un preset que se graba manteniendo pulsado y una flecha que se para al
// soltar, más un botón normal sin gestos.
func layoutDeCamara(serverID string) layout.Layout {
	cam := layout.Ref{ServerID: serverID, DeviceID: "camara"}
	proyector := layout.Ref{ServerID: serverID, DeviceID: "proyector"}
	dosSegundos := 2000

	return layout.Layout{
		SchemaVersion: layout.SchemaVersion,
		Name:          "Cámara",
		Pages: []layout.Page{{
			ID: "p1", Title: "Cámara", Columns: 6,
			Widgets: []layout.Widget{
				{ID: "preset1", Kind: layout.KindButton, W: 1, H: 1, Label: "Preset 1",
					Ref: &cam, Command: "preset_recall_1",
					Hold: &layout.Hold{Ms: &dosSegundos, Action: layout.Action{Ref: cam, Command: "preset_store_1"}}},
				{ID: "arriba", Kind: layout.KindIcon, W: 1, H: 1, IconID: "camera",
					Action:  &layout.Action{Ref: cam, Command: "tilt_up"},
					Release: &layout.Action{Ref: cam, Command: "ptz_stop"}},
				{ID: "encender", Kind: layout.KindButton, W: 1, H: 1, Label: "Encender",
					Ref: &proyector, Command: "power_on"},
			},
		}},
	}
}

func (a *arnes) ejecutarGesto(credencial, widgetID string, cuerpo any) int {
	a.t.Helper()
	return a.json(http.MethodPost, "/api/panel/widgets/"+widgetID+"/execute", cuerpo, bearer(credencial), nil)
}

func TestUnToqueRecuperaElPresetYMantenerLoGraba(t *testing.T) {
	a := nuevoArnesConCamara(t)
	credencial := a.emparejar(layoutDeCamara(a.crearServidor()), "tablet")
	a.mock.resetStats()

	if codigo := a.ejecutarGesto(credencial, "preset1", nil); codigo != http.StatusOK {
		t.Fatalf("toque = %d, se esperaba 200", codigo)
	}
	_, comandos := a.mock.stats()
	if len(comandos) != 1 || comandos["camara preset_recall_1"] != 1 {
		t.Errorf("tras el toque, comandos = %v; se esperaba solo preset_recall_1", comandos)
	}

	a.mock.resetStats()
	if codigo := a.ejecutarGesto(credencial, "preset1", map[string]any{"trigger": "hold"}); codigo != http.StatusOK {
		t.Fatalf("mantener = %d, se esperaba 200", codigo)
	}
	_, comandos = a.mock.stats()
	if len(comandos) != 1 || comandos["camara preset_store_1"] != 1 {
		t.Errorf("tras mantener, comandos = %v; se esperaba solo preset_store_1", comandos)
	}
}

func TestPulsarMueveLaCamaraYSoltarLaPara(t *testing.T) {
	a := nuevoArnesConCamara(t)
	credencial := a.emparejar(layoutDeCamara(a.crearServidor()), "tablet")
	a.mock.resetStats()

	if codigo := a.ejecutarGesto(credencial, "arriba", map[string]any{"trigger": "press"}); codigo != http.StatusOK {
		t.Fatalf("pulsar = %d", codigo)
	}
	if codigo := a.ejecutarGesto(credencial, "arriba", map[string]any{"trigger": "release"}); codigo != http.StatusOK {
		t.Fatalf("soltar = %d", codigo)
	}
	_, comandos := a.mock.stats()
	if len(comandos) != 2 || comandos["camara tilt_up"] != 1 || comandos["camara ptz_stop"] != 1 {
		t.Errorf("comandos = %v; se esperaba un tilt_up y un ptz_stop", comandos)
	}
}

func TestUnGestoQueElElementoNoDeclaraNoEjecutaNada(t *testing.T) {
	a := nuevoArnesConCamara(t)
	credencial := a.emparejar(layoutDeCamara(a.crearServidor()), "tablet")
	a.mock.resetStats()

	// «Soltar» sobre un botón sin release no puede caer en su acción de toque: volvería a
	// encender el proyector cada vez que alguien levanta el dedo.
	for _, caso := range []struct{ widget, gesto string }{
		{"encender", "release"},
		{"encender", "hold"},
		{"preset1", "release"},
	} {
		if codigo := a.ejecutarGesto(credencial, caso.widget, map[string]any{"trigger": caso.gesto}); codigo != http.StatusBadRequest {
			t.Errorf("%s con %s = %d, se esperaba 400", caso.widget, caso.gesto, codigo)
		}
	}
	if _, comandos := a.mock.stats(); len(comandos) != 0 {
		t.Errorf("no debería haberse ejecutado nada: %v", comandos)
	}
}

func TestUnGestoInventadoEsUnCuerpoInvalido(t *testing.T) {
	a := nuevoArnesConCamara(t)
	credencial := a.emparejar(layoutDeCamara(a.crearServidor()), "tablet")
	a.mock.resetStats()

	for _, gesto := range []any{"doble-toque", 1, true} {
		if codigo := a.ejecutarGesto(credencial, "preset1", map[string]any{"trigger": gesto}); codigo != http.StatusBadRequest {
			t.Errorf("trigger %v = %d, se esperaba 400", gesto, codigo)
		}
	}
	if _, comandos := a.mock.stats(); len(comandos) != 0 {
		t.Errorf("no debería haberse ejecutado nada: %v", comandos)
	}
}

func TestUnSliderOUnaMacroNoAceptanGestos(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	credencial := a.emparejar(layoutDeAula(a.crearServidor()), "tablet")
	a.mock.resetStats()

	if codigo := a.ejecutarGesto(credencial, "nivel", map[string]any{"trigger": "hold", "value": 10}); codigo != http.StatusBadRequest {
		t.Errorf("slider con hold = %d, se esperaba 400", codigo)
	}
	if codigo := a.ejecutarGesto(credencial, "apagar-todo", map[string]any{"trigger": "release"}); codigo != http.StatusBadRequest {
		t.Errorf("macro con release = %d, se esperaba 400", codigo)
	}
	if _, comandos := a.mock.stats(); len(comandos) != 0 {
		t.Errorf("no debería haberse ejecutado nada: %v", comandos)
	}
}

func TestSiLaCamaraDejaDePublicarGrabarElPresetSaleRoto(t *testing.T) {
	a := nuevoArnesConCamara(t)
	serverID := a.crearServidor()
	credencial := a.emparejar(layoutDeCamara(serverID), "tablet")

	a.mock.setDispositivos(
		dispositivoMock{ID: "proyector", Driver: "pjlink", Host: "h", Port: 1, Commands: []string{"power_on"}},
		dispositivoMock{ID: "camara", Driver: "generic-tcp", Host: "h", Port: 1,
			Commands: []string{"preset_recall_1", "tilt_up", "ptz_stop"}},
	)
	a.json(http.MethodGet, "/api/servers/"+serverID+"/devices?refresh=1", nil, nil, nil)

	var me struct {
		BrokenWidgets []struct {
			WidgetID string `json:"widgetId"`
			Kind     string `json:"kind"`
			Message  string `json:"message"`
		} `json:"brokenWidgets"`
	}
	a.json(http.MethodGet, "/api/panel/me", nil, bearer(credencial), &me)

	if len(me.BrokenWidgets) != 1 {
		t.Fatalf("se esperaba 1 widget roto, hay %d: %+v", len(me.BrokenWidgets), me.BrokenWidgets)
	}
	roto := me.BrokenWidgets[0]
	if roto.WidgetID != "preset1" || roto.Kind != "unknown_command" || !strings.Contains(roto.Message, "preset_store_1") {
		t.Errorf("roto = %+v", roto)
	}
}
