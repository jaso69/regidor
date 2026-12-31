package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"jaso-panel/internal/assets"
	"jaso-panel/internal/layout"
)

// Portado de `apps/server/src/routes/assets.test.ts` (9 casos).

// pngMinimo es un PNG válido de 1×1 transparente: sirve de cuerpo binario real.
const pngMinimoBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg=="

func pngMinimo(t *testing.T) []byte {
	t.Helper()
	datos, err := base64.StdEncoding.DecodeString(pngMinimoBase64)
	if err != nil {
		t.Fatalf("el PNG de prueba no decodifica: %v", err)
	}
	return datos
}

// subir manda la imagen y devuelve el código y los metadatos.
func subir(t *testing.T, a *arnes, datos []byte, contentType, nombre string) (int, map[string]any) {
	t.Helper()

	ruta := "/api/assets"
	if nombre != "" {
		ruta += "?name=" + url.QueryEscape(nombre)
	}
	respuesta := a.subirBinario(ruta, datos, contentType, true)
	defer func() { _ = respuesta.Body.Close() }()

	var cuerpo map[string]any
	if err := json.NewDecoder(respuesta.Body).Decode(&cuerpo); err != nil && err != io.EOF {
		t.Fatalf("respuesta no es JSON: %v", err)
	}
	return respuesta.StatusCode, cuerpo
}

func TestSubidaGuardaUnaImagenYSinSesionNoDeja(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	png := pngMinimo(t)

	sinSesion := a.subirBinario("/api/assets", png, "image/png", false)
	defer func() { _ = sinSesion.Body.Close() }()
	if sinSesion.StatusCode != http.StatusUnauthorized {
		t.Errorf("sin sesión = %d, se esperaba 401", sinSesion.StatusCode)
	}

	codigo, asset := subir(t, a, png, "image/png", "logo.png")
	if codigo != http.StatusCreated {
		t.Fatalf("subida = %d, se esperaba 201", codigo)
	}
	if asset["name"] != "logo.png" || asset["mime"] != "image/png" {
		t.Errorf("metadatos = %v", asset)
	}
	if bytes, _ := asset["bytes"].(float64); int(bytes) != len(png) {
		t.Errorf("bytes = %v, se esperaban %d", asset["bytes"], len(png))
	}
	if id, _ := asset["id"].(string); id == "" {
		t.Error("el asset debería tener id")
	}
	if huella, _ := asset["sha256"].(string); len(huella) != 64 {
		t.Errorf("sha256 = %q, debería tener 64 caracteres", huella)
	}
}

func TestSubidaRechazaUnTipoNoAdmitido(t *testing.T) {
	a := nuevoArnes(t, time.Second)

	codigo, _ := subir(t, a, []byte("hola"), "text/plain", "")
	if codigo != http.StatusUnsupportedMediaType {
		t.Errorf("estado = %d, se esperaba 415", codigo)
	}
}

func TestSubidaRechazaUnCuerpoVacio(t *testing.T) {
	a := nuevoArnes(t, time.Second)

	codigo, _ := subir(t, a, []byte{}, "image/png", "")
	if codigo != http.StatusBadRequest {
		t.Errorf("estado = %d, se esperaba 400", codigo)
	}
}

func TestSubidaDeduplicaPorContenido(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	png := pngMinimo(t)

	_, primero := subir(t, a, png, "image/png", "")
	_, segundo := subir(t, a, png, "image/png", "")

	if primero["id"] != segundo["id"] {
		t.Errorf("la misma imagen debería devolver el mismo id: %v vs %v", primero["id"], segundo["id"])
	}

	var listado struct {
		Assets []any `json:"assets"`
	}
	a.json(http.MethodGet, "/api/assets", nil, nil, &listado)
	if len(listado.Assets) != 1 {
		t.Errorf("la lista debería tener 1 asset, tiene %d", len(listado.Assets))
	}
}

func TestServidoEsPublicoConCabecerasDeEndurecimiento(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	png := pngMinimo(t)
	_, asset := subir(t, a, png, "image/png", "")
	id := asset["id"].(string)

	// Público: sin cookie ni credencial. Un <img src> de la tablet no puede autenticarse.
	respuesta := a.pedirCon(http.MethodGet, "/api/assets/"+id, nil, nil, false)
	defer func() { _ = respuesta.Body.Close() }()

	if respuesta.StatusCode != http.StatusOK {
		t.Fatalf("estado = %d, se esperaba 200", respuesta.StatusCode)
	}
	if tipo := respuesta.Header.Get("Content-Type"); tipo != "image/png" {
		t.Errorf("Content-Type = %q", tipo)
	}
	if opciones := respuesta.Header.Get("X-Content-Type-Options"); opciones != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q", opciones)
	}
	if csp := respuesta.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") {
		t.Errorf("CSP = %q, debería llevar sandbox", csp)
	}
	if cache := respuesta.Header.Get("Cache-Control"); !strings.Contains(cache, "immutable") {
		t.Errorf("Cache-Control = %q, debería ser inmutable", cache)
	}

	recibido, err := io.ReadAll(respuesta.Body)
	if err != nil {
		t.Fatalf("no se pudo leer el cuerpo: %v", err)
	}
	if !bytes.Equal(recibido, png) {
		t.Error("los bytes servidos no son los subidos")
	}
}

func TestServido404ParaUnAssetQueNoExiste(t *testing.T) {
	a := nuevoArnes(t, time.Second)

	if codigo := a.json(http.MethodGet, "/api/assets/nope", nil, nil, nil); codigo != http.StatusNotFound {
		t.Errorf("estado = %d, se esperaba 404", codigo)
	}
}

func TestBorraUnAsset(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	_, asset := subir(t, a, pngMinimo(t), "image/png", "")
	id := asset["id"].(string)

	if codigo := a.json(http.MethodDelete, "/api/assets/"+id, nil, nil, nil); codigo != http.StatusNoContent {
		t.Errorf("borrar = %d, se esperaba 204", codigo)
	}
	if codigo := a.json(http.MethodGet, "/api/assets/"+id, nil, nil, nil); codigo != http.StatusNotFound {
		t.Errorf("tras borrar = %d, se esperaba 404", codigo)
	}
}

func TestGcRespetaLaVentanaDeGracia(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	subir(t, a, pngMinimo(t), "image/png", "")

	var resultado struct {
		Removed int `json:"removed"`
	}
	if codigo := a.json(http.MethodPost, "/api/assets/gc", nil, nil, &resultado); codigo != http.StatusOK {
		t.Fatalf("gc = %d", codigo)
	}
	// Recién subido y sin layout que lo use, pero dentro de la gracia: no se toca.
	if resultado.Removed != 0 {
		t.Errorf("removed = %d, se esperaba 0", resultado.Removed)
	}

	var listado struct {
		Assets []any `json:"assets"`
	}
	a.json(http.MethodGet, "/api/assets", nil, nil, &listado)
	if len(listado.Assets) != 1 {
		t.Errorf("debería seguir habiendo 1 asset, hay %d", len(listado.Assets))
	}
}

func TestUnAssetReferenciadoPorUnLayoutNoSeRecoge(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	_, asset := subir(t, a, pngMinimo(t), "image/png", "")
	id := asset["id"].(string)

	documento := layout.Layout{
		SchemaVersion: layout.SchemaVersion,
		Name:          "Con fondo",
		Pages: []layout.Page{{
			ID: "p1", Title: "Principal", Columns: 6,
			Canvas:     &layout.Canvas{W: 1280, H: 800},
			Background: &layout.Background{Kind: "image", AssetID: id, Fit: "cover"},
			Widgets:    []layout.Widget{},
		}},
	}
	if codigo := a.json(http.MethodPost, "/api/layouts", documento, nil, nil); codigo != http.StatusCreated {
		t.Fatalf("crear layout = %d, se esperaba 201", codigo)
	}

	// Se fuerza la recogida con gracia CERO, para no depender del reloj: el asset está
	// referenciado, así que aunque no haya gracia, sobrevive.
	referenciados, err := assets.ReferencedIDs(a.layouts)
	if err != nil {
		t.Fatalf("ReferencedIDs falló: %v", err)
	}
	if !referenciados[id] {
		t.Fatalf("el asset debería estar referenciado: %v", referenciados)
	}

	quitados, err := a.assets.CollectGarbage(referenciados, 0, time.Now().UnixMilli())
	if err != nil {
		t.Fatalf("CollectGarbage falló: %v", err)
	}
	if quitados != 0 {
		t.Errorf("removed = %d, no debería borrarse un asset en uso", quitados)
	}
	if _, existe, _ := a.assets.Get(id); !existe {
		t.Error("el asset referenciado sigue teniendo que existir")
	}
}
