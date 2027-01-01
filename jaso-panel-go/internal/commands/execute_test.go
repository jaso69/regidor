package commands

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"jaso-panel/internal/jasorc"
	"jaso-panel/internal/layout"
	"jaso-panel/internal/servers"
	"jaso-panel/internal/store"
)

// mockEjecucion es un jaso-rc de mentira: lista equipos y ejecuta comandos, con la opción
// de que algunos contesten 502 (el equipo desenchufado).
type mockEjecucion struct {
	servidor *httptest.Server
	fallan   map[string]bool

	mu           sync.Mutex
	comandos     []string
	ultimoCuerpo map[string]any
}

func montarEjecucion(t *testing.T, fallan ...string) (Deps, *mockEjecucion, string) {
	t.Helper()

	almacen, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("no se pudo abrir la base de datos: %v", err)
	}
	t.Cleanup(func() { _ = almacen.Close() })

	mock := &mockEjecucion{fallan: map[string]bool{}}
	for _, cmd := range fallan {
		mock.fallan[cmd] = true
	}

	equipos := []map[string]any{
		{"id": "proyector", "driver": "pjlink", "host": "h", "port": 4352,
			"commands": []string{"power_on", "power_off", "freeze"}},
		{"id": "luz", "driver": "dali-load", "host": "", "port": 0,
			"commands": []string{"level", "off"}},
	}

	mock.servidor = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")

		if r.URL.Path == "/api/devices" {
			_ = json.NewEncoder(w).Encode(map[string]any{"devices": equipos})
			return
		}

		partes := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		// api devices {id} commands {cmd}
		if len(partes) == 5 && partes[3] == "commands" {
			dispositivo, cmd := partes[2], partes[4]

			var cuerpo map[string]any
			if r.Body != nil {
				_ = json.NewDecoder(r.Body).Decode(&cuerpo)
			}
			mock.mu.Lock()
			mock.comandos = append(mock.comandos, dispositivo+" "+cmd)
			mock.ultimoCuerpo = cuerpo
			mock.mu.Unlock()

			if mock.fallan[cmd] {
				w.WriteHeader(http.StatusBadGateway)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "el equipo no responde: i/o timeout"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": dispositivo, "command": cmd,
				"result": map[string]any{"raw": "OK " + cmd},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "no encontrado"})
	}))
	t.Cleanup(mock.servidor.Close)

	clave := make([]byte, 32)
	repo := servers.NewRepo(almacen.DB(), clave)
	vista, err := repo.Create(servers.CreateInput{
		Name: "planta-1", BaseURL: mock.servidor.URL, Token: "token-bueno",
	}, 1)
	if err != nil {
		t.Fatalf("no se pudo crear el servidor: %v", err)
	}

	registro := servers.NewRegistry(repo)
	t.Cleanup(registro.CloseAll)

	return Deps{Registro: registro, Cerrojo: NewDeviceLock()}, mock, vista.ID
}

func (m *mockEjecucion) ejecutados() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.comandos...)
}

func (m *mockEjecucion) cuerpo() map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ultimoCuerpo
}

// panelDePrueba construye un layout con los elementos que usan los tests.
func panelDePrueba(serverID string) layout.Layout {
	proyector := &layout.Ref{ServerID: serverID, DeviceID: "proyector"}
	luz := &layout.Ref{ServerID: serverID, DeviceID: "luz"}

	return layout.Layout{
		SchemaVersion: layout.SchemaVersion,
		Name:          "Aula 3",
		Pages: []layout.Page{{
			ID: "p1", Title: "Principal",
			Widgets: []layout.Widget{
				{ID: "encender", Kind: layout.KindButton, W: 1, H: 1, Label: "Encender",
					Ref: proyector, Command: "power_on"},
				{ID: "nivel", Kind: layout.KindSlider, W: 1, H: 1, Label: "Luz",
					Ref: luz, Command: "level", Param: "value", Min: floatPtr(0), Max: floatPtr(254), Step: floatPtr(1)},
				{ID: "apagar", Kind: layout.KindMacro, W: 1, H: 1, Label: "Apagar sala",
					Steps: []layout.MacroStep{
						{Ref: *proyector, Command: "power_off"},
						{Ref: *luz, Command: "off"},
					}},
				{ID: "rotulo", Kind: layout.KindLabel, W: 1, H: 1, Text: "Sala",
					Action: &layout.Action{Ref: *proyector, Command: "freeze"}},
				{ID: "decorativo", Kind: layout.KindSpacer, W: 1, H: 1},
			},
		}},
	}
}

func floatPtr(v float64) *float64 { return &v }

func TestEjecutarUnBoton(t *testing.T) {
	deps, mock, serverID := montarEjecucion(t)

	pasos, err := EjecutarWidget(context.Background(), panelDePrueba(serverID), "encender", Entrada{}, deps)
	if err != nil {
		t.Fatalf("EjecutarWidget falló: %v", err)
	}
	if len(pasos) != 1 {
		t.Fatalf("un botón tiene 1 paso, salieron %d", len(pasos))
	}
	if !pasos[0].OK || pasos[0].Result.Raw() != "OK power_on" {
		t.Errorf("paso = %+v", pasos[0])
	}
	if got := mock.ejecutados(); len(got) != 1 || got[0] != "proyector power_on" {
		t.Errorf("comandos ejecutados = %v", got)
	}
}

func TestElSliderValidaElValorContraElRangoDelEditor(t *testing.T) {
	casos := []struct {
		nombre string
		valor  any
		ok     bool
		espera string
	}{
		{"sin valor", nil, false, "número"},
		{"texto", "50", false, "número"},
		{"booleano", true, false, "número"},
		{"por debajo", 0.0 - 1, false, "entre"},
		{"por encima", 300.0, false, "entre"},
		{"en el rango", 128.0, true, ""},
	}

	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			deps, mock, serverID := montarEjecucion(t)

			pasos, err := EjecutarWidget(context.Background(), panelDePrueba(serverID), "nivel", Entrada{Valor: caso.valor}, deps)
			if caso.ok {
				if err != nil {
					t.Fatalf("debería aceptarse: %v", err)
				}
				if len(pasos) != 1 || !pasos[0].OK {
					t.Fatalf("paso = %+v", pasos)
				}
				// El valor viaja con el nombre de parámetro que declaró el editor.
				if valor, hay := mock.cuerpo()["value"]; !hay || valor != 128.0 {
					t.Errorf("el cuerpo enviado no lleva value=128: %v", mock.cuerpo())
				}
				return
			}

			var ejecucion *WidgetExecutionError
			if !errors.As(err, &ejecucion) {
				t.Fatalf("err = %v, se esperaba un error de ejecución", err)
			}
			if ejecucion.Codigo != ErrValorInvalido {
				t.Errorf("código = %q, se esperaba bad_value", ejecucion.Codigo)
			}
			if !strings.Contains(ejecucion.Mensaje, caso.espera) {
				t.Errorf("mensaje = %q, debería mencionar %q", ejecucion.Mensaje, caso.espera)
			}
			if comandos := mock.ejecutados(); len(comandos) != 0 {
				t.Errorf("con un valor inválido no debería ejecutarse nada: %v", comandos)
			}
		})
	}
}

func TestUnaMacroNoSeCortaConUnPasoFallido(t *testing.T) {
	// El proyector está desenchufado: «Apagar la sala» apaga la luz igualmente.
	deps, _, serverID := montarEjecucion(t, "power_off")

	pasos, err := EjecutarWidget(context.Background(), panelDePrueba(serverID), "apagar", Entrada{}, deps)
	if err != nil {
		t.Fatalf("una macro responde 200 aunque un paso falle: %v", err)
	}
	if len(pasos) != 2 {
		t.Fatalf("se esperaban 2 pasos, hay %d", len(pasos))
	}

	if pasos[0].OK || pasos[0].Error == nil {
		t.Fatalf("el primer paso debería fallar: %+v", pasos[0])
	}
	if pasos[0].Error.Kind != jasorc.KindDeviceError || !pasos[0].Error.Retryable {
		t.Errorf("el fallo del paso debería ser device_error reintentable: %+v", pasos[0].Error)
	}
	if !pasos[1].OK {
		t.Errorf("el segundo paso debería ejecutarse igual: %+v", pasos[1])
	}
	if pasos[0].Step != 0 || pasos[1].Step != 1 {
		t.Errorf("los pasos deben ir numerados: %+v", pasos)
	}
}

func TestUnElementoDecorativoNoEjecutaNada(t *testing.T) {
	deps, _, serverID := montarEjecucion(t)

	_, err := EjecutarWidget(context.Background(), panelDePrueba(serverID), "decorativo", Entrada{}, deps)

	var ejecucion *WidgetExecutionError
	if !errors.As(err, &ejecucion) {
		t.Fatalf("err = %v, se esperaba un error de ejecución", err)
	}
	if ejecucion.Codigo != ErrNoEjecutable {
		t.Errorf("código = %q, se esperaba not_executable", ejecucion.Codigo)
	}
}

func TestUnWidgetQueNoEsDeTuPanelNoExiste(t *testing.T) {
	deps, _, serverID := montarEjecucion(t)

	// La autorización es por layout: la tablet solo puede nombrar sus propios widgets.
	_, err := EjecutarWidget(context.Background(), panelDePrueba(serverID), "del-auditorio", Entrada{}, deps)

	var ejecucion *WidgetExecutionError
	if !errors.As(err, &ejecucion) {
		t.Fatalf("err = %v, se esperaba un error de ejecución", err)
	}
	if ejecucion.Codigo != ErrNoEncontrado {
		t.Errorf("código = %q, se esperaba not_found", ejecucion.Codigo)
	}
}

func TestUnElementoConActionEjecutaSuComando(t *testing.T) {
	deps, mock, serverID := montarEjecucion(t)

	pasos, err := EjecutarWidget(context.Background(), panelDePrueba(serverID), "rotulo", Entrada{}, deps)
	if err != nil {
		t.Fatalf("EjecutarWidget falló: %v", err)
	}
	if len(pasos) != 1 || !pasos[0].OK {
		t.Fatalf("pasos = %+v", pasos)
	}
	if got := mock.ejecutados(); len(got) != 1 || got[0] != "proyector freeze" {
		t.Errorf("comandos = %v, se esperaba el del action de la etiqueta", got)
	}
}

func TestElSilencioDeUnFader(t *testing.T) {
	deps, mock, serverID := montarEjecucion(t)
	l := panelDePrueba(serverID)
	ref := &layout.Ref{ServerID: serverID, DeviceID: "luz"}
	l.Pages[0].Widgets = append(l.Pages[0].Widgets, layout.Widget{ID: "canal", Kind: layout.KindSlider, W: 1, H: 1, Label: "C", Ref: ref, Command: "level",
		Min: floatPtr(0), Max: floatPtr(1), Step: floatPtr(0.005), Display: "db", Mute: &layout.Mute{On: "off", Off: "on"}})
	if err := layout.Validar(l); err != nil {
		t.Fatal(err)
	}
	for _, g := range []layout.Trigger{layout.TriggerMute, layout.TriggerUnmute} {
		if _, err := EjecutarWidget(context.Background(), l, "canal", Entrada{Gesto: g}, deps); err != nil {
			t.Fatal(err)
		}
	}
	if e := strings.Join(mock.ejecutados(), ","); e != "luz off,luz on" {
		t.Errorf("ejecutados = %s", e)
	}
	n := 0
	for _, c := range layout.CommandRefsOf(l) {
		if c.Ref == *ref && (c.Command == "off" || c.Command == "on") {
			n++
		}
	}
	if n != 2 {
		t.Errorf("la autorización tiene que conocer los dos comandos: %d", n)
	}
}

func TestUnaMatrizLlevaVariosCrucesDeUnaVez(t *testing.T) {
	deps, mock, serverID := montarEjecucion(t)
	l := panelDePrueba(serverID)
	ref := &layout.Ref{ServerID: serverID, DeviceID: "luz"}
	l.Pages[0].Widgets = append(l.Pages[0].Widgets, layout.Widget{ID: "matriz", Kind: layout.KindMatrix, W: 1, H: 1, Ref: ref,
		Inputs:  []layout.Point{{Key: "in1", Label: "PC"}, {Key: "in2", Label: "Cámara"}},
		Outputs: []layout.Point{{Key: "out1", Label: "Tele"}, {Key: "out2", Label: "Proyector"}},
		Covers:  []layout.Point{{Key: "blank1", Label: "Tele"}}})
	if err := layout.Validar(l); err != nil {
		t.Fatal(err)
	}
	for _, mal := range [][]string{nil, {"out1_in3"}, {"off"}, {"out1_in1", "out1_in2"}, {"out1_in1", "out1_in1"}, {"blank2_on"}, {"blank1_on", "blank1_off"}} {
		_, err := EjecutarWidget(context.Background(), l, "matriz", Entrada{Cruces: mal}, deps)
		var fallo *WidgetExecutionError
		if !errors.As(err, &fallo) || fallo.Codigo != ErrValorInvalido {
			t.Errorf("%v: err = %v", mal, err)
		}
	}
	if e := mock.ejecutados(); len(e) != 0 {
		t.Fatalf("lo rechazado no llega al equipo: %v", e)
	}
	pasos, err := EjecutarWidget(context.Background(), l, "matriz", Entrada{Cruces: []string{"out1_in2", "out2_in2"}}, deps)
	if err != nil || len(pasos) != 2 {
		t.Fatalf("pasos = %v, err = %v", pasos, err)
	}
	if e := strings.Join(mock.ejecutados(), ","); e != "luz out1_in2,luz out2_in2" {
		t.Errorf("ejecutados = %s", e)
	}
	if _, err := EjecutarWidget(context.Background(), l, "matriz", Entrada{Cruces: []string{"blank1_on"}}, deps); err != nil {
		t.Errorf("tapar: %v", err)
	}
	n := 0
	for _, c := range layout.CommandRefsOf(l) {
		if strings.HasPrefix(c.Command, "out") || strings.HasPrefix(c.Command, "blank") {
			n++
		}
	}
	if n != 6 {
		t.Errorf("la autorización tiene que conocer los cuatro cruces y las dos de tapar: %d", n)
	}
	l.Pages[0].Widgets[len(l.Pages[0].Widgets)-1].Outputs = nil
	if layout.Validar(l) == nil {
		t.Error("una matriz sin salidas no vale")
	}
}
