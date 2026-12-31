package api

import (
	"net/http"
	"net/url"
	"sort"
	"strings"
	"testing"
	"time"

	"jaso-panel/internal/layout"
)

// Portado de `apps/server/src/routes/panel.test.ts` (20 casos).

func bearer(credencial string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + credencial}
}

// --- ayudas de montaje ---

func (a *arnes) crearLayout(documento layout.Layout) string {
	a.t.Helper()
	var creado map[string]any
	if codigo := a.json(http.MethodPost, "/api/layouts", documento, nil, &creado); codigo != http.StatusCreated {
		a.t.Fatalf("crear layout = %d, se esperaba 201", codigo)
	}
	return creado["id"].(string)
}

func (a *arnes) crearPanel(nombre, layoutID string) string {
	a.t.Helper()
	var panel map[string]any
	codigo := a.json(http.MethodPost, "/api/panels",
		map[string]any{"name": nombre, "layoutId": layoutID}, nil, &panel)
	if codigo != http.StatusCreated {
		a.t.Fatalf("crear panel = %d, se esperaba 201", codigo)
	}
	return panel["id"].(string)
}

func (a *arnes) emparejarLayout(layoutID, nombre string) string {
	a.t.Helper()
	panelID := a.crearPanel(nombre, layoutID)

	var codigo map[string]any
	if estado := a.json(http.MethodPost, "/api/panels/"+panelID+"/pairing-code", nil, nil, &codigo); estado != http.StatusOK {
		a.t.Fatalf("pedir código = %d", estado)
	}

	var emparejado map[string]any
	if estado := a.json(http.MethodPost, "/api/panel/pair",
		map[string]any{"code": codigo["code"]}, nil, &emparejado); estado != http.StatusOK {
		a.t.Fatalf("emparejar = %d", estado)
	}
	return emparejado["credential"].(string)
}

// primerPanelID devuelve el id del primer panel de la lista (el que creó emparejarLayout).
func (a *arnes) primerPanelID(t *testing.T) string {
	t.Helper()
	var listado struct {
		Panels []map[string]any `json:"panels"`
	}
	if codigo := a.json(http.MethodGet, "/api/panels", nil, nil, &listado); codigo != http.StatusOK {
		t.Fatalf("listar paneles = %d", codigo)
	}
	if len(listado.Panels) == 0 {
		t.Fatal("no hay paneles")
	}
	return listado.Panels[0]["id"].(string)
}

func (a *arnes) crearServidorLlamado(nombre string) string {
	a.t.Helper()
	var creado map[string]any
	codigo := a.json(http.MethodPost, "/api/servers", map[string]any{
		"name": nombre, "baseUrl": a.urlMock, "token": "token-bueno",
	}, nil, &creado)
	if codigo != http.StatusCreated {
		a.t.Fatalf("crear servidor = %d, se esperaba 201", codigo)
	}
	return creado["id"].(string)
}

// --- emparejamiento ---

func TestPanelCanjeaElCodigoYRecibeSuLayout(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	serverID := a.crearServidor()
	credencial := a.emparejar(layoutDeAula(serverID), "tablet-aula-3")

	var me map[string]any
	if codigo := a.json(http.MethodGet, "/api/panel/me", nil, bearer(credencial), &me); codigo != http.StatusOK {
		t.Fatalf("me = %d, se esperaba 200", codigo)
	}

	panel, _ := me["panel"].(map[string]any)
	if panel["name"] != "tablet-aula-3" {
		t.Errorf("panel.name = %v", panel["name"])
	}
	documento, _ := me["layout"].(map[string]any)
	if documento["name"] != "Aula 3" {
		t.Errorf("layout.name = %v", documento["name"])
	}
	rotos, _ := me["brokenWidgets"].([]any)
	if len(rotos) != 0 {
		t.Errorf("no debería haber widgets rotos: %v", rotos)
	}
}

func TestElCodigoEsDeUnSoloUso(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	serverID := a.crearServidor()
	layoutID := a.crearLayout(layoutDeAula(serverID))
	panelID := a.crearPanel("tablet", layoutID)

	var codigo map[string]any
	a.json(http.MethodPost, "/api/panels/"+panelID+"/pairing-code", nil, nil, &codigo)

	if estado := a.json(http.MethodPost, "/api/panel/pair", map[string]any{"code": codigo["code"]}, nil, nil); estado != http.StatusOK {
		t.Fatalf("el primer canje = %d, se esperaba 200", estado)
	}
	// Dos tablets con el mismo papel no se emparejan las dos.
	if estado := a.json(http.MethodPost, "/api/panel/pair", map[string]any{"code": codigo["code"]}, nil, nil); estado != http.StatusUnauthorized {
		t.Errorf("el segundo canje = %d, se esperaba 401", estado)
	}
}

func TestUnCodigoInventadoNoVale(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	a.crearServidor()

	if estado := a.json(http.MethodPost, "/api/panel/pair", map[string]any{"code": "ABCD2345"}, nil, nil); estado != http.StatusUnauthorized {
		t.Errorf("estado = %d, se esperaba 401", estado)
	}
}

func TestSinCredencialNoSeVeNada(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	a.crearServidor()

	respuesta := a.pedir(http.MethodGet, "/api/panel/me", nil, nil)
	defer func() { _ = respuesta.Body.Close() }()

	if respuesta.StatusCode != http.StatusUnauthorized {
		t.Errorf("estado = %d, se esperaba 401", respuesta.StatusCode)
	}
	if autenticacion := respuesta.Header.Get("WWW-Authenticate"); autenticacion == "" ||
		!strings.Contains(autenticacion, "Bearer") {
		t.Errorf("WWW-Authenticate = %q, debería invitar a usar Bearer", autenticacion)
	}
}

func TestLaCookieDelEditorNoAutenticaUnPanel(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	a.crearServidor()

	// El mismo principio que separa /api de /ui en jaso-rc: dos clientes, dos mecanismos.
	// (La cookie viaja en la petición; el runtime la ignora.)
	if estado := a.json(http.MethodGet, "/api/panel/me", nil, nil, nil); estado != http.StatusUnauthorized {
		t.Errorf("estado = %d, se esperaba 401", estado)
	}
}

func TestRevocarUnPanelDejaSuCredencialInservible(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	serverID := a.crearServidor()
	layoutID := a.crearLayout(layoutDeAula(serverID))
	credencial := a.emparejarLayout(layoutID, "tablet")
	panelID := a.primerPanelID(t)

	if estado := a.json(http.MethodPost, "/api/panels/"+panelID+"/revoke", nil, nil, nil); estado != http.StatusOK {
		t.Fatalf("revocar = %d", estado)
	}
	if estado := a.json(http.MethodGet, "/api/panel/me", nil, bearer(credencial), nil); estado != http.StatusUnauthorized {
		t.Errorf("estado = %d, se esperaba 401", estado)
	}
}

func TestVolverAEmparejarRotaLaCredencial(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	serverID := a.crearServidor()
	layoutID := a.crearLayout(layoutDeAula(serverID))
	vieja := a.emparejarLayout(layoutID, "tablet")

	panelID := a.primerPanelID(t)
	var codigo map[string]any
	a.json(http.MethodPost, "/api/panels/"+panelID+"/pairing-code", nil, nil, &codigo)
	var emparejado map[string]any
	a.json(http.MethodPost, "/api/panel/pair", map[string]any{"code": codigo["code"]}, nil, &emparejado)
	nueva := emparejado["credential"].(string)

	if nueva == vieja {
		t.Error("la credencial nueva debería ser distinta")
	}
	// La tablet robada deja de valer.
	if estado := a.json(http.MethodGet, "/api/panel/me", nil, bearer(vieja), nil); estado != http.StatusUnauthorized {
		t.Errorf("la credencial vieja = %d, se esperaba 401", estado)
	}
	if estado := a.json(http.MethodGet, "/api/panel/me", nil, bearer(nueva), nil); estado != http.StatusOK {
		t.Errorf("la credencial nueva = %d, se esperaba 200", estado)
	}
}

// --- ejecución ---

func TestPulsaUnBotonYElComandoLlegaAlEquipo(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	serverID := a.crearServidor()
	credencial := a.emparejar(layoutDeAula(serverID), "tablet")
	a.mock.resetStats()

	codigo := a.json(http.MethodPost, "/api/panel/widgets/encender/execute", nil, bearer(credencial), nil)
	if codigo != http.StatusOK {
		t.Fatalf("ejecutar = %d, se esperaba 200", codigo)
	}
	_, comandos := a.mock.stats()
	if comandos["proyector power_on"] != 1 {
		t.Errorf("comandos = %v, se esperaba un power_on", comandos)
	}
}

func TestUnaMacroEjecutaSusPasosEnOrden(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	serverID := a.crearServidor()
	credencial := a.emparejar(layoutDeAula(serverID), "tablet")
	a.mock.resetStats()

	var respuesta struct {
		Results []map[string]any `json:"results"`
	}
	if codigo := a.json(http.MethodPost, "/api/panel/widgets/apagar-todo/execute", nil, bearer(credencial), &respuesta); codigo != http.StatusOK {
		t.Fatalf("ejecutar = %d", codigo)
	}
	if len(respuesta.Results) != 2 {
		t.Fatalf("la macro tiene 2 pasos, salieron %d", len(respuesta.Results))
	}
	_, comandos := a.mock.stats()
	if comandos["proyector power_off"] != 1 || comandos["luz off"] != 1 {
		t.Errorf("comandos = %v, se esperaban los dos pasos", comandos)
	}
}

func TestUnaMacroNoAbortaCuandoUnEquipoNoResponde(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	serverID := a.crearServidor()
	credencial := a.emparejar(layoutDeAula(serverID), "tablet")

	// El proyector está desenchufado de la pared; la luz, no.
	a.mock.setDispositivos(
		dispositivoMock{ID: "proyector", Driver: "pjlink", Host: "h", Port: 1,
			Commands: []string{"power_off"}, Down: "http_502"},
		dispositivoMock{ID: "luz", Driver: "dali-load", Host: "", Port: 0,
			Commands: []string{"on", "off", "level"}},
	)
	a.mock.resetStats()

	var respuesta struct {
		Results []map[string]any `json:"results"`
	}
	// 200, no 502: la macro hizo lo que pudo. Un equipo muerto no deja la luz encendida.
	if codigo := a.json(http.MethodPost, "/api/panel/widgets/apagar-todo/execute", nil, bearer(credencial), &respuesta); codigo != http.StatusOK {
		t.Fatalf("ejecutar = %d, se esperaba 200", codigo)
	}

	primero := respuesta.Results[0]
	if ok, _ := primero["ok"].(bool); ok {
		t.Errorf("el primer paso debería fallar: %v", primero)
	}
	fallo, _ := primero["error"].(map[string]any)
	if fallo["kind"] != "device_error" {
		t.Errorf("kind = %v, se esperaba device_error", fallo["kind"])
	}
	if reintentable, _ := fallo["retryable"].(bool); !reintentable {
		t.Errorf("retryable = %v, se esperaba true", fallo["retryable"])
	}
	if ok, _ := respuesta.Results[1]["ok"].(bool); !ok {
		t.Errorf("el segundo paso debería ejecutarse: %v", respuesta.Results[1])
	}

	// Y la luz se apagó de verdad, pese a que el paso anterior falló.
	_, comandos := a.mock.stats()
	if comandos["luz off"] != 1 {
		t.Errorf("comandos = %v, la luz debería haberse apagado", comandos)
	}
}

func TestUnSliderMandaElValorConSuTipoJSON(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	serverID := a.crearServidor()
	credencial := a.emparejar(layoutDeAula(serverID), "tablet")

	if codigo := a.json(http.MethodPost, "/api/panel/widgets/nivel/execute",
		map[string]any{"value": 200}, bearer(credencial), nil); codigo != http.StatusOK {
		t.Errorf("ejecutar = %d, se esperaba 200", codigo)
	}
}

func TestUnTextoNoEjecutaNada(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	serverID := a.crearServidor()
	credencial := a.emparejar(layoutDeAula(serverID), "tablet")

	if codigo := a.json(http.MethodPost, "/api/panel/widgets/rotulo/execute", nil, bearer(credencial), nil); codigo != http.StatusBadRequest {
		t.Errorf("estado = %d, se esperaba 400", codigo)
	}
}

func TestEl502SePresentaComoElEquipoNoRespondio(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	serverID := a.crearServidor()
	credencial := a.emparejar(layoutDeAula(serverID), "tablet")

	a.mock.setDispositivos(dispositivoMock{ID: "proyector", Driver: "pjlink", Host: "h", Port: 1,
		Commands: []string{"power_on"}, Down: "http_502"})

	var cuerpo map[string]any
	if codigo := a.json(http.MethodPost, "/api/panel/widgets/encender/execute", nil, bearer(credencial), &cuerpo); codigo != http.StatusBadGateway {
		t.Fatalf("estado = %d, se esperaba 502", codigo)
	}
	if cuerpo["kind"] != "device_error" {
		t.Errorf("kind = %v, se esperaba device_error", cuerpo["kind"])
	}
	if reintentable, _ := cuerpo["retryable"].(bool); !reintentable {
		t.Errorf("retryable = %v, se esperaba true", cuerpo["retryable"])
	}
	mensaje, _ := cuerpo["error"].(string)
	if !strings.Contains(mensaje, "no respondió") {
		t.Errorf("error = %q, debería decir que el equipo no respondió", mensaje)
	}
}

// --- autorización ---

func TestNoPuedeEjecutarUnWidgetQueNoEsSuyo(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	serverID := a.crearServidor()
	credencial := a.emparejar(layoutDeAula(serverID), "tablet")

	if codigo := a.json(http.MethodPost, "/api/panel/widgets/no-existe/execute", nil, bearer(credencial), nil); codigo != http.StatusNotFound {
		t.Errorf("estado = %d, se esperaba 404", codigo)
	}
}

func TestNoPuedeApagarElProyectorDelAuditorio(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	serverID := a.crearServidor()
	credencial := a.emparejar(layoutDeAula(serverID), "tablet")
	a.mock.resetStats()

	// El auditorio existe en jaso-rc y el token tiene permiso para apagarlo. Lo único que lo
	// impide es que la tablet del Aula 3 no puede nombrar un equipo: solo pulsa widgets de su
	// propio layout. Por eso la API no acepta un `deviceId`.
	rutas := []string{
		"/api/panel/widgets/auditorio-proy/execute",
		"/api/panel/widgets/power_off/execute",
		"/api/panel/widgets/" + url.PathEscape(serverID+" auditorio-proy") + "/execute",
	}
	for _, ruta := range rutas {
		if codigo := a.json(http.MethodPost, ruta, nil, bearer(credencial), nil); codigo != http.StatusNotFound {
			t.Errorf("%s = %d, se esperaba 404", ruta, codigo)
		}
	}

	_, comandos := a.mock.stats()
	if len(comandos) != 0 {
		t.Errorf("no debería haberse ejecutado nada: %v", comandos)
	}
}

func TestUnSliderNoAceptaUnValorFueraDelRangoQueDeclaroElEditor(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	serverID := a.crearServidor()
	credencial := a.emparejar(layoutDeAula(serverID), "tablet")
	a.mock.resetStats()

	// `null`, `""` y `false` se convierten en 0 con la coerción de JavaScript: mandar `null`
	// a un slider de luz la apagaría si el servidor coaccionara el tipo.
	valores := []any{-1.0, 255.0, 10000.0, "mucho", nil, "", false, []any{}, "200"}
	for _, valor := range valores {
		codigo := a.json(http.MethodPost, "/api/panel/widgets/nivel/execute",
			map[string]any{"value": valor}, bearer(credencial), nil)
		if codigo != http.StatusBadRequest {
			t.Errorf("value=%#v → %d, se esperaba 400", valor, codigo)
		}
	}

	_, comandos := a.mock.stats()
	if len(comandos) != 0 {
		t.Errorf("con un valor inválido no debería ejecutarse nada: %v", comandos)
	}
}

func TestUnaCredencialDeOtroPanelNoSirveParaEsteLayout(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	serverID := a.crearServidor()
	layoutA := a.crearLayout(layoutDeAula(serverID))
	credencialA := a.emparejarLayout(layoutA, "tablet-aula")

	luz := layout.Ref{ServerID: serverID, DeviceID: "luz"}
	soloLuz := layout.Layout{
		SchemaVersion: layout.SchemaVersion,
		Name:          "Pasillo",
		Pages: []layout.Page{{
			ID: "p1", Title: "Pasillo", Columns: 6,
			Widgets: []layout.Widget{{ID: "luz-on", Kind: layout.KindButton, W: 1, H: 1,
				Label: "Luz", Ref: &luz, Command: "on"}},
		}},
	}
	layoutB := a.crearLayout(soloLuz)
	a.crearPanel("tablet-pasillo", layoutB)

	// La tablet del aula no puede pulsar el botón del pasillo aunque sepa su id.
	if codigo := a.json(http.MethodPost, "/api/panel/widgets/luz-on/execute", nil, bearer(credencialA), nil); codigo != http.StatusNotFound {
		t.Errorf("estado = %d, se esperaba 404", codigo)
	}
}

// --- widgets rotos ---

func TestUnEquipoQueDesapareceDejaElWidgetMarcado(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	serverID := a.crearServidor()
	credencial := a.emparejar(layoutDeAula(serverID), "tablet")

	// El integrador borra el proyector de jaso-rc mientras la tablet sigue colgada.
	a.mock.setDispositivos(dispositivoMock{ID: "luz", Driver: "dali-load", Host: "", Port: 0,
		Commands: []string{"on", "off", "level"}})
	a.json(http.MethodGet, "/api/servers/"+serverID+"/devices?refresh=1", nil, nil, nil)

	var me struct {
		BrokenWidgets []struct {
			WidgetID string `json:"widgetId"`
			Kind     string `json:"kind"`
		} `json:"brokenWidgets"`
	}
	a.json(http.MethodGet, "/api/panel/me", nil, bearer(credencial), &me)

	var ids []string
	for _, roto := range me.BrokenWidgets {
		ids = append(ids, roto.WidgetID)
		if roto.Kind != "unknown_device" {
			t.Errorf("kind = %q, se esperaba unknown_device", roto.Kind)
		}
	}
	sort.Strings(ids)
	if len(ids) != 2 || ids[0] != "apagar-todo" || ids[1] != "encender" {
		t.Errorf("widgets rotos = %v, se esperaban [apagar-todo encender]", ids)
	}
}

func TestUnComandoQueElEquipoDejaDePublicarTambien(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	serverID := a.crearServidor()
	credencial := a.emparejar(layoutDeAula(serverID), "tablet")

	// El proyector ya no publica power_on.
	a.mock.setDispositivos(
		dispositivoMock{ID: "proyector", Driver: "pjlink", Host: "h", Port: 1,
			Commands: []string{"power_off"}},
		dispositivoMock{ID: "luz", Driver: "dali-load", Host: "", Port: 0,
			Commands: []string{"on", "off", "level"}},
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
	if roto.WidgetID != "encender" || roto.Kind != "unknown_command" {
		t.Errorf("roto = %+v", roto)
	}
	if !strings.Contains(roto.Message, "power_on") {
		t.Errorf("message = %q, debería nombrar el comando", roto.Message)
	}
}

func TestUnServidorQueNoRespondeNoMarcaLosWidgetsComoRotos(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	a.crearServidor() // planta-1, con el mock accesible

	// El servidor se da de alta con jaso-rc ya inaccesible: así su caché de equipos nunca
	// llega a calentarse. Apagar la red DESPUÉS del alta no probaría nada, porque la lista
	// cacheada seguiría contestando y este camino no se ejercitaría.
	a.mock.setProhibirRed(true)
	caido := a.crearServidorLlamado("planta-2")

	proyector := layout.Ref{ServerID: caido, DeviceID: "proyector"}
	documento := layout.Layout{
		SchemaVersion: layout.SchemaVersion,
		Name:          "Aula 4",
		Pages: []layout.Page{{
			ID: "p1", Title: "Principal", Columns: 6,
			Widgets: []layout.Widget{{ID: "encender", Kind: layout.KindButton, W: 1, H: 1,
				Label: "Encender", Ref: &proyector, Command: "power_on"}},
		}},
	}
	layoutID := a.crearLayout(documento)
	credencial := a.emparejarLayout(layoutID, "tablet-aula4")

	// No saber si un equipo existe no es lo mismo que saber que no existe. Atenuar media
	// pantalla porque una instancia está reiniciando sería peor que dejarla intentarlo.
	var me struct {
		BrokenWidgets []any `json:"brokenWidgets"`
	}
	a.json(http.MethodGet, "/api/panel/me", nil, bearer(credencial), &me)
	if len(me.BrokenWidgets) != 0 {
		t.Errorf("no debería marcar nada como roto: %v", me.BrokenWidgets)
	}

	// Y el editor sí distingue las dos cosas: el widget no está roto, está sin verificar.
	var validacion struct {
		Problems     []any `json:"problems"`
		SinVerificar []struct {
			ServerID string `json:"serverId"`
		} `json:"unverifiedServers"`
	}
	a.json(http.MethodGet, "/api/layouts/"+layoutID+"/validation", nil, nil, &validacion)
	if len(validacion.Problems) != 0 {
		t.Errorf("problems = %v, no debería haber ninguno", validacion.Problems)
	}
	if len(validacion.SinVerificar) != 1 || validacion.SinVerificar[0].ServerID != caido {
		t.Errorf("unverifiedServers = %+v, se esperaba [%s]", validacion.SinVerificar, caido)
	}
}
