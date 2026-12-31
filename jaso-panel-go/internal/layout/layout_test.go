package layout

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func ptr[T any](v T) *T { return &v }

func ref(deviceID string) *Ref { return &Ref{ServerID: "s1", DeviceID: deviceID} }

// layoutCompleto usa todos los tipos de elemento: es el caso que tiene que pasar.
func layoutCompleto() Layout {
	return Layout{
		SchemaVersion: SchemaVersion,
		Name:          "Aula 3",
		Pages: []Page{{
			ID: "p1", Title: "Principal",
			Widgets: []Widget{
				{ID: "encender", Kind: KindButton, W: 1, H: 1, Label: "Encender", Ref: ref("proyector"), Command: "power_on"},
				{ID: "estado", Kind: KindStatus, W: 1, H: 1, Ref: ref("proyector")},
				{ID: "nivel", Kind: KindSlider, W: 1, H: 1, Label: "Luz", Ref: ref("luz"),
					Command: "level", Param: "value", Min: ptr(0.0), Max: ptr(254.0), Step: ptr(1.0)},
				{ID: "escena", Kind: KindMacro, W: 1, H: 1, Label: "Apagar sala", Steps: []MacroStep{
					{Ref: *ref("proyector"), Command: "power_off"},
					{Ref: *ref("luz"), Command: "off", DelayMs: ptr(1500)},
				}},
				{ID: "rotulo", Kind: KindLabel, W: 1, H: 1, Text: "Sala 3",
					Action: &Action{Ref: *ref("proyector"), Command: "freeze"}},
				{ID: "foto", Kind: KindImage, W: 1, H: 1, AssetID: "asset-1"},
				{ID: "icono", Kind: KindIcon, W: 1, H: 1, IconID: "projector"},
				{ID: "texto", Kind: KindText, W: 1, H: 1, Text: "Bienvenido"},
				{ID: "hueco", Kind: KindSpacer, W: 1, H: 1},
			},
			Background: &Background{Kind: "image", AssetID: "asset-fondo"},
			Canvas:     &Canvas{W: 1280, H: 800},
		}},
	}
}

func TestValidarAceptaUnLayoutCompleto(t *testing.T) {
	if err := Validar(layoutCompleto()); err != nil {
		t.Fatalf("un layout completo debería validar: %v", err)
	}
}

func TestValidarRechazaLoQueEstaMal(t *testing.T) {
	casos := []struct {
		nombre string
		tocar  func(l *Layout)
		espera string
	}{
		{"versión ajena", func(l *Layout) { l.SchemaVersion = 1 }, "schemaVersion"},
		{"sin nombre", func(l *Layout) { l.Name = "  " }, "nombre"},
		{"sin páginas", func(l *Layout) { l.Pages = nil }, "al menos una página"},
		{"página sin id", func(l *Layout) { l.Pages[0].ID = "" }, "id"},
		{"página sin título", func(l *Layout) { l.Pages[0].Title = "" }, "título"},
		{"columns fuera de rango", func(l *Layout) { l.Pages[0].Columns = 99 }, "columns"},
		{"lienzo sin tamaño", func(l *Layout) { l.Pages[0].Canvas = &Canvas{W: 0, H: 800} }, "lienzo"},
		{"fondo de color sin color", func(l *Layout) { l.Pages[0].Background = &Background{Kind: "color"} }, "color"},
		{"fondo de gradiente sin css", func(l *Layout) { l.Pages[0].Background = &Background{Kind: "gradient"} }, "css"},
		{"fondo de imagen sin asset", func(l *Layout) { l.Pages[0].Background = &Background{Kind: "image"} }, "assetId"},
		{"fondo desconocido", func(l *Layout) { l.Pages[0].Background = &Background{Kind: "purpurina"} }, "fondo desconocido"},
		{"botón sin etiqueta", func(l *Layout) { l.Pages[0].Widgets[0].Label = "" }, "etiqueta"},
		{"botón sin ref", func(l *Layout) { l.Pages[0].Widgets[0].Ref = nil }, "ref"},
		{"botón sin comando", func(l *Layout) { l.Pages[0].Widgets[0].Command = "" }, "command"},
		{"estado sin ref", func(l *Layout) { l.Pages[0].Widgets[1].Ref = nil }, "ref"},
		{"slider sin rango", func(l *Layout) { l.Pages[0].Widgets[2].Max = nil }, "min y max"},
		{"slider con min >= max", func(l *Layout) { l.Pages[0].Widgets[2].Min = ptr(300.0) }, "menor que el máximo"},
		{"slider sin step", func(l *Layout) { l.Pages[0].Widgets[2].Step = nil }, "step"},
		{"macro sin pasos", func(l *Layout) { l.Pages[0].Widgets[3].Steps = nil }, "al menos un paso"},
		{"macro con paso sin comando", func(l *Layout) { l.Pages[0].Widgets[3].Steps[0].Command = "" }, "command"},
		{"macro con espera excesiva", func(l *Layout) { l.Pages[0].Widgets[3].Steps[1].DelayMs = ptr(99_000) }, "delayMs"},
		{"imagen sin asset", func(l *Layout) { l.Pages[0].Widgets[5].AssetID = "" }, "assetId"},
		{"icono sin id", func(l *Layout) { l.Pages[0].Widgets[6].IconID = "" }, "iconId"},
		{"action sin comando", func(l *Layout) { l.Pages[0].Widgets[4].Action = &Action{Ref: *ref("x")} }, "command"},
		{"tipo desconocido", func(l *Layout) { l.Pages[0].Widgets[0].Kind = "holograma" }, "desconocido"},
		{"x negativo", func(l *Layout) { l.Pages[0].Widgets[0].X = -1 }, "negativos"},
		{"w cero", func(l *Layout) { l.Pages[0].Widgets[0].W = 0 }, "al menos 1"},
	}

	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			l := layoutCompleto()
			caso.tocar(&l)

			err := Validar(l)
			if err == nil {
				t.Fatal("debería rechazarse")
			}
			if !errors.Is(err, ErrInvalido) {
				t.Errorf("el error debería ser ErrInvalido: %v", err)
			}
			if !strings.Contains(err.Error(), caso.espera) {
				t.Errorf("el error %q debería mencionar %q", err, caso.espera)
			}
		})
	}
}

func TestParseRechazaUnJSONIlegible(t *testing.T) {
	if _, err := Parse([]byte("no soy json")); !errors.Is(err, ErrInvalido) {
		t.Errorf("err = %v, se esperaba ErrInvalido", err)
	}
}

func TestParseAceptaUnDocumentoValido(t *testing.T) {
	crudo, err := json.Marshal(layoutCompleto())
	if err != nil {
		t.Fatalf("no se pudo serializar: %v", err)
	}
	l, err := Parse(crudo)
	if err != nil {
		t.Fatalf("Parse falló: %v", err)
	}
	if l.Name != "Aula 3" || len(l.Pages) != 1 {
		t.Errorf("documento mal leído: %+v", l)
	}
}

func TestUpgradeSubeV1YDejaLoDemasIgual(t *testing.T) {
	v1 := []byte(`{"schemaVersion":1,"name":"Viejo","pages":[{"id":"p","title":"P","columns":6,"widgets":[]}]}`)
	subido := Upgrade(v1)

	var l Layout
	if err := json.Unmarshal(subido, &l); err != nil {
		t.Fatalf("no se pudo leer: %v", err)
	}
	if l.SchemaVersion != SchemaVersion {
		t.Errorf("schemaVersion = %d, se esperaba %d", l.SchemaVersion, SchemaVersion)
	}
	// La migración es aditiva: no toca columnas ni coordenadas.
	if l.Pages[0].Columns != 6 {
		t.Errorf("columns = %d, no debería tocarse", l.Pages[0].Columns)
	}

	// Un v2 ya está bien y no se toca.
	v2 := []byte(`{"schemaVersion":2,"name":"Nuevo","pages":[]}`)
	if string(Upgrade(v2)) != string(v2) {
		t.Error("un v2 no debería reescribirse")
	}

	// Y algo que no es un documento se devuelve tal cual, sin reventar.
	basura := []byte("no soy json")
	if string(Upgrade(basura)) != string(basura) {
		t.Error("un documento ilegible debería devolverse tal cual")
	}
}

func TestRefsOfWidgetCubreTodosLosTipos(t *testing.T) {
	l := layoutCompleto()
	pagina := l.Pages[0]

	casos := map[string]int{
		"encender": 1, // button
		"estado":   1, // status
		"nivel":    1, // slider
		"escena":   2, // macro: un ref por paso
		"rotulo":   1, // label CON action: si esto falla, la autorización no lo ve
		"foto":     0, // image sin action: decorativo
		"icono":    0,
		"texto":    0,
		"hueco":    0,
	}
	for _, w := range pagina.Widgets {
		quiero := casos[w.ID]
		if got := len(RefsOfWidget(w)); got != quiero {
			t.Errorf("RefsOfWidget(%s) = %d refs, se esperaban %d", w.ID, got, quiero)
		}
	}
}

func TestDeviceRefsOfNoRepiteEquipos(t *testing.T) {
	l := layoutCompleto()
	refs := DeviceRefsOf(l)

	// proyector (botón, estado, macro, label) y luz (slider, macro) → dos equipos.
	if len(refs) != 2 {
		t.Fatalf("refs = %v, se esperaban 2 equipos", refs)
	}
	vistos := map[string]bool{}
	for _, r := range refs {
		if vistos[r.Key()] {
			t.Errorf("el equipo %s aparece repetido", r.Key())
		}
		vistos[r.Key()] = true
	}
}

func TestCommandRefsOfIncluyeMacrosYAcciones(t *testing.T) {
	comandos := map[string]bool{}
	for _, c := range CommandRefsOf(layoutCompleto()) {
		comandos[c.Ref.DeviceID+" "+c.Command] = true
	}

	for _, esperado := range []string{
		"proyector power_on",  // botón
		"luz level",           // slider
		"proyector power_off", // paso de macro
		"luz off",             // paso de macro
		"proyector freeze",    // action de una etiqueta
	} {
		if !comandos[esperado] {
			t.Errorf("falta el par (%s) en la autorización: %v", esperado, comandos)
		}
	}
	// Un elemento decorativo no autoriza nada.
	if comandos["s1 foto"] {
		t.Error("un elemento sin action no debería autorizar comandos")
	}
}

func TestAssetIDsOfRecogeFondosYElementos(t *testing.T) {
	ids := AssetIDsOf(layoutCompleto())
	if len(ids) != 2 {
		t.Fatalf("assets = %v, se esperaban 2 (fondo y elemento)", ids)
	}
	vistos := map[string]bool{}
	for _, id := range ids {
		if vistos[id] {
			t.Errorf("asset repetido: %s", id)
		}
		vistos[id] = true
	}
	if !vistos["asset-1"] || !vistos["asset-fondo"] {
		t.Errorf("faltan assets: %v", ids)
	}
}

func TestFindWidgetBuscaEnTodasLasPaginas(t *testing.T) {
	l := layoutCompleto()
	l.Pages = append(l.Pages, Page{ID: "p2", Title: "Segunda", Widgets: []Widget{
		{ID: "otro", Kind: KindSpacer, W: 1, H: 1},
	}})

	if _, ok := FindWidget(l, "otro"); !ok {
		t.Error("debería encontrarlo en la segunda página")
	}
	if _, ok := FindWidget(l, "no-existe"); ok {
		t.Error("no debería inventarse un widget")
	}
}
