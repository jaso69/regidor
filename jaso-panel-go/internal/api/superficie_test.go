package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"jaso-panel/internal/config"
)

// --- rutas que no existen ---

func TestUnaRutaDesconocidaRespondeJSON(t *testing.T) {
	a := nuevoArnes(t, time.Hour)

	// También el método equivocado sobre una ruta conocida: para el que llama, «esa
	// ruta no existe» es la verdad útil, y es lo que responde el servidor original.
	// `/api/assets/gc` NO está aquí a propósito: casa con `/api/assets/{id}` (id = "gc"),
	// igual que en el servidor original, y responde «asset no encontrado».
	for _, ruta := range []string{"/api/no-existe", "/api/auth/login", "/api/locuras/profundo"} {
		respuesta := a.pedir(http.MethodGet, ruta, nil, nil)
		cuerpo := leerCuerpo(t, respuesta)

		if respuesta.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s = %d, se esperaba 404", ruta, respuesta.StatusCode)
		}
		if tipo := respuesta.Header.Get("Content-Type"); !strings.HasPrefix(tipo, "application/json") {
			t.Errorf("GET %s devolvió Content-Type %q; una ruta de API desconocida no es texto plano", ruta, tipo)
		}
		// Misma forma que el servidor original: statusCode + error + message.
		if cuerpo["error"] != "Not Found" || cuerpo["message"] == nil {
			t.Errorf("GET %s no devolvió el error del original: %v", ruta, cuerpo)
		}
	}

	// La sonda sigue siendo la sonda: el comodín no se la come.
	if codigo := a.json(http.MethodGet, "/api/health", nil, nil, nil); codigo != http.StatusOK {
		t.Errorf("GET /api/health = %d, se esperaba 200", codigo)
	}
	if codigo := a.json(http.MethodGet, "/health", nil, nil, nil); codigo != http.StatusOK {
		t.Errorf("GET /health = %d, se esperaba 200", codigo)
	}
}

// --- aparato sin editor ---

func TestSinEditorNoQuedaNiUnaRutaDeAdministracion(t *testing.T) {
	a := nuevoArnesAjustado(t, time.Hour, func(cfg *config.Config) { cfg.SinEditor = true })

	// No es que pidan sesión: no existen. Un aparato en casa de un cliente no debe
	// tener una pantalla de login esperando a que alguien la encuentre.
	prohibidas := []struct {
		metodo string
		ruta   string
		cuerpo any
	}{
		{http.MethodPost, "/api/auth/login", map[string]any{"password": "contraseña-de-prueba"}},
		{http.MethodPost, "/api/auth/logout", nil},
		{http.MethodGet, "/api/auth/me", nil},
		{http.MethodGet, "/api/servers", nil},
		{http.MethodPost, "/api/servers", map[string]any{}},
		{http.MethodGet, "/api/layouts", nil},
		{http.MethodGet, "/api/panels", nil},
		{http.MethodGet, "/api/assets", nil},
		{http.MethodPost, "/api/assets", nil},
		{http.MethodPost, "/api/assets/gc", nil},
		{http.MethodDelete, "/api/assets/loquesea", nil},
	}

	for _, caso := range prohibidas {
		respuesta := a.pedir(caso.metodo, caso.ruta, caso.cuerpo, nil)
		cuerpo := leerCuerpo(t, respuesta)

		// La forma del 404 es la del servidor original (`statusCode`/`error`/`message`),
		// que es lo que el banco de paridad compara. Que el editor esté apagado no
		// cambia la forma de decir «esa ruta no existe».
		if respuesta.StatusCode != http.StatusNotFound {
			t.Errorf("%s %s sin editor = %d, se esperaba 404", caso.metodo, caso.ruta, respuesta.StatusCode)
		}
		if codigo, _ := cuerpo["statusCode"].(float64); codigo != http.StatusNotFound {
			t.Errorf("%s %s sin editor respondió %v; la ruta debería no existir", caso.metodo, caso.ruta, cuerpo)
		}
	}
}

func TestSinEditorLaTabletSigueEmparejandoseYEjecutando(t *testing.T) {
	// El ciclo real del aparato: se provisiona con el editor encendido y se entrega
	// con el editor apagado. Si esto se rompiera, el cliente recibiría un aparato
	// muerto y solo se sabría al instalarlo.
	a := nuevoArnes(t, time.Hour)
	credencial := a.emparejar(layoutDeAula(a.crearServidor()), "tablet del aula")
	a.mock.resetStats()

	sinEditor := a.servidorSinEditor()

	// La tablet se identifica con su credencial: la ruta existe y responde.
	respuesta := pedirA(t, sinEditor, http.MethodGet, "/api/panel/me", nil, bearer(credencial))
	if respuesta.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/panel/me sin editor = %d, se esperaba 200", respuesta.StatusCode)
	}
	cuerpo := leerCuerpo(t, respuesta)
	if cuerpo["panel"] == nil {
		t.Errorf("GET /api/panel/me no devolvió el panel: %v", cuerpo)
	}

	// Y ejecuta de verdad: el comando llega al equipo.
	respuesta = pedirA(t, sinEditor, http.MethodPost, "/api/panel/widgets/encender/execute", nil, bearer(credencial))
	if respuesta.StatusCode != http.StatusOK {
		t.Fatalf("ejecutar sin editor = %d, se esperaba 200", respuesta.StatusCode)
	}
	if _, comandos := a.mock.stats(); comandos["proyector power_on"] != 1 {
		t.Errorf("comandos = %v, se esperaba un power_on", comandos)
	}

	// Y sin credencial sigue diciendo que no, en vez de desaparecer.
	respuesta = pedirA(t, sinEditor, http.MethodGet, "/api/panel/me", nil, nil)
	if respuesta.StatusCode != http.StatusUnauthorized {
		t.Errorf("GET /api/panel/me sin credencial = %d, se esperaba 401", respuesta.StatusCode)
	}
	_ = leerCuerpo(t, respuesta)

	// La imagen de un panel es pública (un <img src> no lleva cabeceras), así que
	// también sobrevive al editor apagado.
	respuesta = pedirA(t, sinEditor, http.MethodGet, "/api/assets/no-existe", nil, nil)
	cuerpo = leerCuerpo(t, respuesta)
	if respuesta.StatusCode != http.StatusNotFound {
		t.Errorf("GET /api/assets/no-existe = %d, se esperaba 404", respuesta.StatusCode)
	}
	if mensaje, _ := cuerpo["error"].(string); mensaje != "asset no encontrado" {
		t.Errorf("la ruta pública de imágenes respondió %v; debería seguir registrada", cuerpo)
	}
}

// --- ayudas ---

// servidorSinEditor levanta una SEGUNDA app sobre las mismas piezas con el editor
// apagado. No registra su cierre a propósito: comparte el motor de estado y los
// clientes de jaso-rc con la primera app, que ya los cierra.
func (a *arnes) servidorSinEditor() *httptest.Server {
	a.t.Helper()
	deps := a.app.deps
	deps.Config.SinEditor = true
	servidor := httptest.NewServer(Nuevo(deps).Handler())
	a.t.Cleanup(servidor.Close)
	return servidor
}

func pedirA(t *testing.T, servidor *httptest.Server, metodo, ruta string, cuerpo any, cabeceras map[string]string) *http.Response {
	t.Helper()

	var lector io.Reader
	if cuerpo != nil {
		datos, err := json.Marshal(cuerpo)
		if err != nil {
			t.Fatalf("no se pudo serializar el cuerpo: %v", err)
		}
		lector = bytes.NewReader(datos)
	}

	peticion, err := http.NewRequest(metodo, servidor.URL+ruta, lector)
	if err != nil {
		t.Fatalf("no se pudo construir la petición: %v", err)
	}
	for k, v := range cabeceras {
		peticion.Header.Set(k, v)
	}

	respuesta, err := servidor.Client().Do(peticion)
	if err != nil {
		t.Fatalf("%s %s falló: %v", metodo, ruta, err)
	}
	return respuesta
}

func leerCuerpo(t *testing.T, respuesta *http.Response) map[string]any {
	t.Helper()
	defer func() { _ = respuesta.Body.Close() }()

	var cuerpo map[string]any
	if err := json.NewDecoder(respuesta.Body).Decode(&cuerpo); err != nil && err != io.EOF {
		t.Fatalf("la respuesta no es JSON: %v", err)
	}
	return cuerpo
}
