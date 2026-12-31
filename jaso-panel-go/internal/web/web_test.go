package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// pedir lanza una petición contra el manejador, que es lo único que hay que probar:
// no hay estado ni dependencias externas.
func pedir(t *testing.T, m *Manejador, metodo, ruta string, cabeceras map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	peticion := httptest.NewRequest(metodo, ruta, nil)
	for k, v := range cabeceras {
		peticion.Header.Set(k, v)
	}
	grabador := httptest.NewRecorder()
	m.ServeHTTP(grabador, peticion)
	return grabador
}

func nuevo(t *testing.T, sinEditor bool) *Manejador {
	t.Helper()
	m, err := Nuevo(sinEditor)
	if err != nil {
		t.Fatalf("no se pudo preparar el manejador: %v", err)
	}
	return m
}

// unAsset devuelve la ruta de un fichero real con hash del build embebido.
func unAsset(t *testing.T, m *Manejador, sufijo string) string {
	t.Helper()
	for _, ruta := range m.Ficheros() {
		if strings.HasPrefix(ruta, "/assets/") && strings.HasSuffix(ruta, sufijo) {
			return ruta
		}
	}
	t.Fatalf("el build embebido no trae ningún %s en /assets", sufijo)
	return ""
}

func TestSirveElIndiceYSeRevalida(t *testing.T) {
	m := nuevo(t, false)

	// Una ruta del editor no es un fichero: la resuelve el router de React, así que
	// tiene que llegar el índice y no un 404.
	for _, ruta := range []string{"/", "/editor/servers", "/editor/layouts/abc", "/login", "/p"} {
		respuesta := pedir(t, m, http.MethodGet, ruta, nil)

		if respuesta.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, se esperaba 200", ruta, respuesta.Code)
		}
		if tipo := respuesta.Header().Get("Content-Type"); !strings.HasPrefix(tipo, "text/html") {
			t.Errorf("GET %s devolvió Content-Type %q, se esperaba HTML", ruta, tipo)
		}
		if cuerpo := respuesta.Body.String(); !strings.Contains(cuerpo, `<div id="root">`) {
			t.Errorf("GET %s no devolvió el índice del editor", ruta)
		}
		// El índice NUNCA se cachea: es el que apunta al JavaScript de esta versión.
		// Cachearlo deja una tablet sirviendo un bundle viejo tras una actualización.
		if cache := respuesta.Header().Get("Cache-Control"); cache != "no-cache" {
			t.Errorf("GET %s devolvió Cache-Control %q, se esperaba no-cache", ruta, cache)
		}
		if respuesta.Header().Get("ETag") == "" {
			t.Errorf("GET %s no devolvió ETag", ruta)
		}
	}
}

func TestElEtagEvitaReenviarElFichero(t *testing.T) {
	m := nuevo(t, false)

	etag := pedir(t, m, http.MethodGet, "/", nil).Header().Get("ETag")

	for _, cabecera := range []string{etag, "*", "W/" + etag, `"otro", ` + etag} {
		respuesta := pedir(t, m, http.MethodGet, "/", map[string]string{"If-None-Match": cabecera})
		if respuesta.Code != http.StatusNotModified {
			t.Errorf("If-None-Match: %q = %d, se esperaba 304", cabecera, respuesta.Code)
		}
		if respuesta.Body.Len() != 0 {
			t.Errorf("If-None-Match: %q devolvió cuerpo; un 304 no lleva cuerpo", cabecera)
		}
	}

	// Un ETag de otra versión del build debe devolver el fichero entero: es lo que
	// hace que una tablet se actualice al desplegar.
	respuesta := pedir(t, m, http.MethodGet, "/", map[string]string{"If-None-Match": `"caducado"`})
	if respuesta.Code != http.StatusOK {
		t.Errorf("con un ETag viejo = %d, se esperaba 200", respuesta.Code)
	}
}

func TestLosAssetsConHashSeCacheanUnAno(t *testing.T) {
	m := nuevo(t, false)
	js := unAsset(t, m, ".js")

	respuesta := pedir(t, m, http.MethodGet, js, nil)
	if respuesta.Code != http.StatusOK {
		t.Fatalf("GET %s = %d, se esperaba 200", js, respuesta.Code)
	}
	if cache := respuesta.Header().Get("Cache-Control"); !strings.Contains(cache, "immutable") {
		t.Errorf("GET %s devolvió Cache-Control %q; un asset con hash es inmutable", js, cache)
	}
	if tipo := respuesta.Header().Get("Content-Type"); !strings.Contains(tipo, "javascript") {
		t.Errorf("GET %s devolvió Content-Type %q, se esperaba JavaScript", js, tipo)
	}
	if respuesta.Body.Len() == 0 {
		t.Errorf("GET %s devolvió un cuerpo vacío", js)
	}
}

func TestUnAssetQueFaltaNoSeConvierteEnIndice(t *testing.T) {
	m := nuevo(t, false)

	// Si esto devolviera el índice, el navegador cargaría HTML como módulo y el error
	// que vería el técnico sería «expected a JavaScript module», que no dice nada.
	for _, ruta := range []string{"/assets/index-que-no-existe.js", "/favicon.ico", "/manifest.webmanifest"} {
		respuesta := pedir(t, m, http.MethodGet, ruta, nil)
		if respuesta.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, se esperaba 404", ruta, respuesta.Code)
		}
		if tipo := respuesta.Header().Get("Content-Type"); strings.HasPrefix(tipo, "text/html") {
			t.Errorf("GET %s devolvió HTML; un fichero que falta no es una ruta del panel", ruta)
		}
	}
}

func TestSoloSeSirveConGetYHead(t *testing.T) {
	m := nuevo(t, false)

	for _, metodo := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		respuesta := pedir(t, m, metodo, "/", nil)
		if respuesta.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s / = %d, se esperaba 405", metodo, respuesta.Code)
		}
		if permitidos := respuesta.Header().Get("Allow"); permitidos != "GET, HEAD" {
			t.Errorf("%s / devolvió Allow %q", metodo, permitidos)
		}
	}

	// HEAD no lleva cuerpo, pero sí las cabeceras que el navegador necesita para
	// decidir si le hace falta bajarse el fichero.
	respuesta := pedir(t, m, http.MethodHead, "/", nil)
	if respuesta.Code != http.StatusOK {
		t.Errorf("HEAD / = %d, se esperaba 200", respuesta.Code)
	}
	if respuesta.Body.Len() != 0 {
		t.Errorf("HEAD / devolvió %d bytes de cuerpo", respuesta.Body.Len())
	}
	if respuesta.Header().Get("Content-Length") == "" {
		t.Error("HEAD / no devolvió Content-Length")
	}
}

func TestNingunFicheroSeSirveSinCsp(t *testing.T) {
	m := nuevo(t, false)

	for _, ruta := range []string{"/", unAsset(t, m, ".js"), unAsset(t, m, ".css")} {
		respuesta := pedir(t, m, http.MethodGet, ruta, nil)
		csp := respuesta.Header().Get("Content-Security-Policy")
		if csp == "" {
			t.Errorf("GET %s no llevó CSP: una tablet de pared no debe poder cargar nada externo", ruta)
			continue
		}
		if !strings.Contains(csp, "default-src 'self'") {
			t.Errorf("GET %s llevó una CSP que no encierra al propio origen: %q", ruta, csp)
		}
		if respuesta.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("GET %s no llevó X-Content-Type-Options: nosniff", ruta)
		}
	}
}

// TestElBuildSeBastaaSiMismo comprueba la promesa del aparato: la interfaz no pide
// NADA a un tercero. Si algún día el build colara una fuente de Google o un CDN, esto
// falla aquí y no en la casa de un cliente sin salida a internet.
func TestElBuildSeBastaaSiMismo(t *testing.T) {
	m := nuevo(t, false)

	html := m.indice.contenido
	if strings.Contains(string(html), "http://") || strings.Contains(string(html), "https://") {
		t.Error("el index.html cita una URL absoluta: la interfaz dejaría de ser autónoma")
	}

	referencias := referenciasDe(html)
	if len(referencias) < 2 {
		t.Fatalf("solo se encontraron %d referencias en el index.html; el build no se generó bien", len(referencias))
	}
	for _, referencia := range referencias {
		if _, ok := m.ficheros[referencia]; !ok {
			t.Errorf("el index.html cita %s y no está en el build embebido", referencia)
		}
	}

	// Y todo lo que se sirve son ficheros del build, sin sorpresas.
	for _, ruta := range m.Ficheros() {
		if ruta != "/index.html" && !strings.HasPrefix(ruta, "/assets/") {
			t.Errorf("el build trae %s fuera de /assets; revisa qué está generando Vite", ruta)
		}
	}
}

func TestSinEditorSoloQuedaElRuntime(t *testing.T) {
	m := nuevo(t, true)

	// La raíz manda a la tablet: el editor está apagado, mandarla a su login sería
	// mandarla a una puerta que ya no existe.
	raiz := pedir(t, m, http.MethodGet, "/", nil)
	if raiz.Code != http.StatusFound {
		t.Errorf("GET / sin editor = %d, se esperaba 302", raiz.Code)
	}
	if destino := raiz.Header().Get("Location"); destino != "/p" {
		t.Errorf("GET / sin editor redirige a %q, se esperaba /p", destino)
	}

	// El runtime y sus ficheros siguen en pie: es lo que usa la tablet.
	for _, ruta := range []string{"/p", "/p/algo", unAsset(t, m, ".js")} {
		if respuesta := pedir(t, m, http.MethodGet, ruta, nil); respuesta.Code != http.StatusOK {
			t.Errorf("GET %s sin editor = %d, se esperaba 200", ruta, respuesta.Code)
		}
	}

	// El editor deja de existir también en el servidor, no solo en el menú.
	for _, ruta := range []string{"/editor", "/editor/servers", "/login", "/index.html/x"} {
		respuesta := pedir(t, m, http.MethodGet, ruta, nil)
		if respuesta.Code != http.StatusNotFound {
			t.Errorf("GET %s sin editor = %d, se esperaba 404", ruta, respuesta.Code)
		}
	}
}

func TestUnBuildSinIndiceNoArranca(t *testing.T) {
	// El manejador se construye a partir del embed real; lo que se prueba aquí es la
	// comprobación de integridad, que es la que impide servir una interfaz rota.
	indice := &recurso{contenido: []byte(`<script src="/assets/no-existe.js"></script>`)}
	ficheros := map[string]*recurso{"/index.html": indice}

	err := comprobarIntegridad(indice, ficheros)
	if err == nil {
		t.Fatal("un build que cita un fichero ausente debería fallar al arrancar")
	}
	if !strings.Contains(err.Error(), "/assets/no-existe.js") {
		t.Errorf("el error no dice qué falta: %v", err)
	}
}

func TestReferenciasDeSoloMiraLoLocal(t *testing.T) {
	// El orden no forma parte del contrato: esto solo sirve para comprobar que los
	// ficheros citados existen, y para eso da igual en qué orden aparezcan.
	html := []byte(`<link href="/assets/a.css"><script src="/assets/b.js"></script>` +
		`<a href="https://ejemplo.com/x">y</a><img src="data:image/png;base64,AAAA">`)

	obtenidas := map[string]bool{}
	for _, ruta := range referenciasDe(html) {
		obtenidas[ruta] = true
	}

	for _, quiero := range []string{"/assets/a.css", "/assets/b.js"} {
		if !obtenidas[quiero] {
			t.Errorf("no se encontró la referencia local %s en %v", quiero, obtenidas)
		}
	}
	if len(obtenidas) != 2 {
		t.Errorf("se colaron referencias que no son ficheros del build: %v", obtenidas)
	}
}

// TestSirveElBuildEntero recorre todos los ficheros embebidos: si alguno no se pudiera
// servir, la interfaz fallaría en la tablet por un fichero que sí está en el binario.
func TestSirveElBuildEntero(t *testing.T) {
	m := nuevo(t, false)

	for _, ruta := range m.Ficheros() {
		respuesta := pedir(t, m, http.MethodGet, ruta, nil)
		if respuesta.Code != http.StatusOK {
			t.Errorf("GET %s = %d, se esperaba 200", ruta, respuesta.Code)
			continue
		}
		if respuesta.Body.Len() == 0 {
			t.Errorf("GET %s devolvió un cuerpo vacío", ruta)
		}
		if _, err := io.Copy(io.Discard, respuesta.Body); err != nil {
			t.Errorf("no se pudo leer %s: %v", ruta, err)
		}
	}
}
