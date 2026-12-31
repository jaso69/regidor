package api

import (
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// Portado de `apps/server/src/routes/servers.test.ts` (20 casos).

// arnesDeServidores monta el arnés con los equipos por defecto del jaso-rc de mentira: dos,
// y el primero es `proyector-sala1`.
func arnesDeServidores(t *testing.T) *arnes {
	t.Helper()
	return nuevoArnesCon(t, time.Second,
		dispositivoMock{ID: "proyector-sala1", Driver: "pjlink", Host: "192.168.1.50", Port: 4352,
			Commands: []string{"power_on", "power_off", "input_hdmi1"},
			Status:   map[string]any{"power": "on"}},
		dispositivoMock{ID: "luz-sala1", Driver: "dali-load", Host: "", Port: 0,
			Commands: []string{"on", "off", "level", "scene"}},
	)
}

// alta hace el POST de alta y devuelve el código y el cuerpo.
func (a *arnes) alta(nombre, baseURL, token string) (int, map[string]any) {
	a.t.Helper()
	var cuerpo map[string]any
	codigo := a.json(http.MethodPost, "/api/servers",
		map[string]any{"name": nombre, "baseUrl": baseURL, "token": token}, nil, &cuerpo)
	return codigo, cuerpo
}

func TestSinSesionNoSeVeNada(t *testing.T) {
	a := arnesDeServidores(t)

	respuesta := a.pedirCon(http.MethodGet, "/api/servers", nil, nil, false)
	defer func() { _ = respuesta.Body.Close() }()

	if respuesta.StatusCode != http.StatusUnauthorized {
		t.Errorf("estado = %d, se esperaba 401", respuesta.StatusCode)
	}
}

func TestAltaCreaSondeaYNoDevuelveElToken(t *testing.T) {
	a := arnesDeServidores(t)

	codigo, cuerpo := a.alta("planta-1", a.urlMock, "token-bueno")
	if codigo != http.StatusCreated {
		t.Fatalf("alta = %d, se esperaba 201", codigo)
	}
	if cuerpo["name"] != "planta-1" {
		t.Errorf("name = %v", cuerpo["name"])
	}
	if cuerpo["capability"] != "full" {
		t.Errorf("capability = %v, se esperaba full", cuerpo["capability"])
	}

	// Lo que este test protege: el token no debe salir jamás hacia un navegador.
	crudo := a.textoDe(cuerpo)
	if strings.Contains(crudo, "token-bueno") {
		t.Errorf("la respuesta lleva el token: %s", crudo)
	}
}

func TestGuardaElServidorAunqueEsteCaido(t *testing.T) {
	a := arnesDeServidores(t)

	// Un integrador da de alta la sala antes de que el equipo esté enchufado.
	codigo, cuerpo := a.alta("planta-1", "http://127.0.0.1:1", "token-bueno")
	if codigo != http.StatusCreated {
		t.Fatalf("alta = %d, se esperaba 201", codigo)
	}
	if cuerpo["capability"] != "unknown" {
		t.Errorf("capability = %v, se esperaba unknown", cuerpo["capability"])
	}
}

func TestDetectaUnTokenDeSoloLectura(t *testing.T) {
	a := arnesDeServidores(t)

	_, cuerpo := a.alta("planta-1", a.urlMock, "token-solo-lectura")
	if cuerpo["capability"] != "readonly" {
		t.Errorf("capability = %v, se esperaba readonly", cuerpo["capability"])
	}
}

func TestRechazaUnNombreRepetido(t *testing.T) {
	a := arnesDeServidores(t)

	if codigo, _ := a.alta("planta-1", a.urlMock, "token-bueno"); codigo != http.StatusCreated {
		t.Fatalf("la primera alta = %d", codigo)
	}
	if codigo, _ := a.alta("planta-1", a.urlMock, "token-bueno"); codigo != http.StatusConflict {
		t.Errorf("la segunda alta = %d, se esperaba 409", codigo)
	}
}

func TestRechazaUnaURLQueNoEsHTTP(t *testing.T) {
	a := arnesDeServidores(t)

	if codigo, _ := a.alta("planta-1", "ftp://equipo", "token-bueno"); codigo != http.StatusBadRequest {
		t.Errorf("alta = %d, se esperaba 400", codigo)
	}
}

func TestLaListaNuncaIncluyeTokens(t *testing.T) {
	a := arnesDeServidores(t)
	a.alta("planta-1", a.urlMock, "token-bueno")

	var listado struct {
		Servers []map[string]any `json:"servers"`
	}
	if codigo := a.json(http.MethodGet, "/api/servers", nil, nil, &listado); codigo != http.StatusOK {
		t.Fatalf("listar = %d", codigo)
	}
	if strings.Contains(a.textoDe(listado), "token-bueno") {
		t.Error("la lista lleva el token")
	}
	if len(listado.Servers) != 1 || listado.Servers[0]["capability"] != "full" {
		t.Errorf("servers = %+v", listado.Servers)
	}
}

func TestNoVuelveAPreguntarDentroDelTTL(t *testing.T) {
	a := arnesDeServidores(t)
	_, cuerpo := a.alta("planta-1", a.urlMock, "token-bueno")
	id := cuerpo["id"].(string)

	a.mock.resetStats()
	a.json(http.MethodGet, "/api/servers/"+id+"/devices", nil, nil, nil)
	a.json(http.MethodGet, "/api/servers/"+id+"/devices", nil, nil, nil)

	// Servidas de la caché que dejó el alta.
	if lecturas := a.mock.lecturasDeEquipos(); lecturas != 0 {
		t.Errorf("lecturas = %d, se esperaban 0 (caché)", lecturas)
	}
}

func TestRefreshFuerzaLaConsultaYVeElRegistroCambiado(t *testing.T) {
	a := arnesDeServidores(t)
	_, cuerpo := a.alta("planta-1", a.urlMock, "token-bueno")
	id := cuerpo["id"].(string)

	a.mock.setDispositivos(dispositivoMock{ID: "nuevo", Driver: "generic-tcp", Host: "10.0.0.1", Port: 23,
		Commands: []string{"on"}})

	var cacheado struct {
		Devices []map[string]any `json:"devices"`
	}
	a.json(http.MethodGet, "/api/servers/"+id+"/devices", nil, nil, &cacheado)
	if len(cacheado.Devices) == 0 || cacheado.Devices[0]["id"] != "proyector-sala1" {
		t.Errorf("debería venir de la caché (la vieja): %+v", cacheado.Devices)
	}

	var fresco struct {
		Devices []map[string]any `json:"devices"`
	}
	a.json(http.MethodGet, "/api/servers/"+id+"/devices?refresh=1", nil, nil, &fresco)
	if len(fresco.Devices) != 1 || fresco.Devices[0]["id"] != "nuevo" {
		t.Errorf("debería ver el registro nuevo: %+v", fresco.Devices)
	}
}

func TestDiezPeticionesSimultaneasHacenUnaSolaLlamada(t *testing.T) {
	a := arnesDeServidores(t)
	_, cuerpo := a.alta("planta-1", a.urlMock, "token-bueno")
	id := cuerpo["id"].(string)
	a.mock.resetStats()
	// Un jaso-rc real tarda en contestar; con una respuesta instantánea las peticiones no
	// llegarían a solaparse y el test no probaría nada.
	a.mock.setDemoraEquipos(60 * time.Millisecond)

	// Con barrera de salida: las diez salen a la vez de verdad.
	var wg sync.WaitGroup
	empezar := make(chan struct{})
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-empezar
			a.json(http.MethodGet, "/api/servers/"+id+"/devices?refresh=1", nil, nil, nil)
		}()
	}
	close(empezar)
	wg.Wait()

	if lecturas := a.mock.lecturasDeEquipos(); lecturas != 1 {
		t.Errorf("lecturas = %d, se esperaba 1 (aunadas)", lecturas)
	}
}

func TestUnFalloDevuelve502YNoDescartaLoQueYaSabia(t *testing.T) {
	a := arnesDeServidores(t)
	_, cuerpo := a.alta("planta-1", a.urlMock, "token-bueno")
	id := cuerpo["id"].(string)

	a.mock.setProhibirRed(true)
	var fallo map[string]any
	if codigo := a.json(http.MethodGet, "/api/servers/"+id+"/devices?refresh=1", nil, nil, &fallo); codigo != http.StatusBadGateway {
		t.Fatalf("estado = %d, se esperaba 502", codigo)
	}
	if fallo["kind"] != "forbidden_network" {
		t.Errorf("kind = %v, se esperaba forbidden_network", fallo["kind"])
	}

	// Mejor una lista de hace un minuto que una pantalla en blanco.
	a.mock.setProhibirRed(false)
	var cacheado struct {
		Devices []any `json:"devices"`
	}
	a.json(http.MethodGet, "/api/servers/"+id+"/devices", nil, nil, &cacheado)
	if len(cacheado.Devices) != 2 {
		t.Errorf("devices = %d, se esperaban los 2 cacheados", len(cacheado.Devices))
	}
}

func TestDiagnosticoConTodoBien(t *testing.T) {
	a := arnesDeServidores(t)
	_, cuerpo := a.alta("planta-1", a.urlMock, "token-bueno")

	var diag map[string]any
	if codigo := a.json(http.MethodGet, "/api/servers/"+cuerpo["id"].(string)+"/diagnostics", nil, nil, &diag); codigo != http.StatusOK {
		t.Fatalf("diagnóstico = %d", codigo)
	}

	salud, _ := diag["health"].(map[string]any)
	if ok, _ := salud["ok"].(bool); !ok {
		t.Errorf("health = %+v", salud)
	}
	equipos, _ := diag["devices"].(map[string]any)
	if ok, _ := equipos["ok"].(bool); !ok || equipos["count"].(float64) != 2 {
		t.Errorf("devices = %+v", equipos)
	}
	if diag["capability"] != "full" {
		t.Errorf("capability = %v", diag["capability"])
	}
	tls, _ := diag["tls"].(map[string]any)
	if https, _ := tls["https"].(bool); https {
		t.Errorf("https = %v, se esperaba false", tls["https"])
	}
	if verificado, _ := tls["certificateVerified"].(bool); !verificado {
		t.Errorf("certificateVerified = %v", tls["certificateVerified"])
	}
	if ca, _ := tls["customCa"].(bool); ca {
		t.Errorf("customCa = %v", tls["customCa"])
	}
}

func TestDiagnosticoDistingueListaBlancaDeTokenInvalido(t *testing.T) {
	a := arnesDeServidores(t)
	_, cuerpo := a.alta("planta-1", a.urlMock, "token-bueno")
	a.mock.setProhibirRed(true)

	var diag map[string]any
	a.json(http.MethodGet, "/api/servers/"+cuerpo["id"].(string)+"/diagnostics", nil, nil, &diag)

	// El 403 de allow_cidrs llega en texto plano. Un cliente ingenuo lo confunde con un
	// problema de credencial y manda al integrador a regenerar un token sano.
	salud, _ := diag["health"].(map[string]any)
	if ok, _ := salud["ok"].(bool); ok {
		t.Fatalf("health = %+v", salud)
	}
	if salud["kind"] != "forbidden_network" {
		t.Errorf("kind = %v, se esperaba forbidden_network", salud["kind"])
	}
	mensaje, _ := salud["message"].(string)
	if !strings.Contains(mensaje, "lista blanca") {
		t.Errorf("message = %q, debería hablar de la lista blanca", mensaje)
	}
}

func TestUnTokenInvalidoSeDicePorSuNombre(t *testing.T) {
	a := arnesDeServidores(t)
	_, cuerpo := a.alta("planta-1", a.urlMock, "inventado")

	var diag map[string]any
	a.json(http.MethodGet, "/api/servers/"+cuerpo["id"].(string)+"/diagnostics", nil, nil, &diag)

	salud, _ := diag["health"].(map[string]any)
	if ok, _ := salud["ok"].(bool); !ok {
		t.Errorf("health = %+v (/health no exige token)", salud)
	}
	equipos, _ := diag["devices"].(map[string]any)
	if equipos["kind"] != "unauthorized" {
		t.Errorf("devices = %+v, se esperaba unauthorized", equipos)
	}
}

func TestNoDaPorBuenaLaCapacidadDeUnTokenQueYaNoVale(t *testing.T) {
	a := arnesDeServidores(t)
	_, cuerpo := a.alta("planta-1", a.urlMock, "token-bueno")
	id := cuerpo["id"].(string)

	a.json(http.MethodPatch, "/api/servers/"+id, map[string]any{"token": "ya-no-vale"}, nil, nil)

	// Con `full` heredado del token anterior, el editor ofrecería botones de acción sobre
	// una credencial revocada.
	var diag map[string]any
	a.json(http.MethodGet, "/api/servers/"+id+"/diagnostics", nil, nil, &diag)
	if diag["capability"] != "unknown" {
		t.Errorf("capability = %v, se esperaba unknown", diag["capability"])
	}

	var vista map[string]any
	a.json(http.MethodGet, "/api/servers/"+id, nil, nil, &vista)
	if vista["capability"] != "unknown" {
		t.Errorf("la vista dice capability = %v, se esperaba unknown", vista["capability"])
	}
}

func TestConLaInstalacionVaciaLaCapacidadQuedaUnknown(t *testing.T) {
	a := arnesDeServidores(t)
	a.mock.setDispositivos()
	_, cuerpo := a.alta("planta-1", a.urlMock, "token-bueno")

	var diag map[string]any
	a.json(http.MethodGet, "/api/servers/"+cuerpo["id"].(string)+"/diagnostics", nil, nil, &diag)

	equipos, _ := diag["devices"].(map[string]any)
	if ok, _ := equipos["ok"].(bool); !ok || equipos["count"].(float64) != 0 {
		t.Errorf("devices = %+v", equipos)
	}
	if diag["capability"] != "unknown" {
		t.Errorf("capability = %v, se esperaba unknown (no full)", diag["capability"])
	}
}

func TestUnServidorCaidoNoEsUnTokenRoto(t *testing.T) {
	a := arnesDeServidores(t)
	_, cuerpo := a.alta("planta-1", "http://127.0.0.1:1", "token-bueno")

	var diag map[string]any
	a.json(http.MethodGet, "/api/servers/"+cuerpo["id"].(string)+"/diagnostics", nil, nil, &diag)

	salud, _ := diag["health"].(map[string]any)
	if salud["kind"] != "unreachable" {
		t.Errorf("health = %+v, se esperaba unreachable", salud)
	}
}

func TestCambiarElTokenInvalidaElClienteCacheado(t *testing.T) {
	a := arnesDeServidores(t)
	_, cuerpo := a.alta("planta-1", a.urlMock, "token-bueno")
	id := cuerpo["id"].(string)

	a.json(http.MethodPatch, "/api/servers/"+id, map[string]any{"token": "ya-no-vale"}, nil, nil)

	var fallo map[string]any
	a.json(http.MethodGet, "/api/servers/"+id+"/devices?refresh=1", nil, nil, &fallo)
	if fallo["kind"] != "unauthorized" {
		t.Errorf("kind = %v, se esperaba unauthorized", fallo["kind"])
	}
}

func TestEditarSinTokenConservaElVigente(t *testing.T) {
	a := arnesDeServidores(t)
	_, cuerpo := a.alta("planta-1", a.urlMock, "token-bueno")
	id := cuerpo["id"].(string)

	var editado map[string]any
	a.json(http.MethodPatch, "/api/servers/"+id, map[string]any{"name": "planta-baja"}, nil, &editado)
	if editado["name"] != "planta-baja" {
		t.Errorf("name = %v", editado["name"])
	}

	// Y el token sigue valiendo: se puede seguir leyendo.
	if codigo := a.json(http.MethodGet, "/api/servers/"+id+"/devices", nil, nil, nil); codigo != http.StatusOK {
		t.Errorf("listar equipos = %d, se esperaba 200", codigo)
	}
}

func TestBorraYDejaDeExistir(t *testing.T) {
	a := arnesDeServidores(t)
	_, cuerpo := a.alta("planta-1", a.urlMock, "token-bueno")
	id := cuerpo["id"].(string)

	if codigo := a.json(http.MethodDelete, "/api/servers/"+id, nil, nil, nil); codigo != http.StatusNoContent {
		t.Errorf("borrar = %d, se esperaba 204", codigo)
	}
	if codigo := a.json(http.MethodGet, "/api/servers/"+id, nil, nil, nil); codigo != http.StatusNotFound {
		t.Errorf("ver el borrado = %d, se esperaba 404", codigo)
	}
}
