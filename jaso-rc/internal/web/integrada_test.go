package web

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"jaso-rc/internal/catalog"
	"jaso-rc/internal/config"
	"jaso-rc/internal/core"
	_ "jaso-rc/internal/drivers/pjlink"
	"jaso-rc/internal/httpsec"
)

func pagina(t *testing.T, integrada bool, ruta string) *httptest.ResponseRecorder {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	auth, err := httpsec.NewUIAuth("", 0, log)
	if err != nil {
		t.Fatal(err)
	}
	var sys config.System
	sys.UI.Integrated = integrada
	reg, err := core.NewManager(t.Context(), core.Paths{}, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(reg, nil, &catalog.Store{}, sys, auth, log)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	s.Routes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", ruta, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("%s = %d %s", ruta, w.Code, w.Body)
	}
	return w
}

// Integrada, la cabecera y lo que describe la máquina sobran: lo pone el programa de fuera.
func TestInterfazIntegrada(t *testing.T) {
	for _, ruta := range []string{"/ui/devices", "/ui/system"} {
		suelta, dentro := pagina(t, false, ruta).Body.String(), pagina(t, true, ruta).Body.String()
		for _, x := range []string{`class="brand"`, `href="/ui/endpoints"`, `href="/ui/system"`} {
			if !strings.Contains(suelta, x) || strings.Contains(dentro, x) {
				t.Errorf("%s: %s debe salir suelta y no integrada", ruta, x)
			}
		}
	}
	// La copia integrada la hace el panel, con los mandos y las tablets.
	if strings.Contains(pagina(t, true, "/ui/system").Body.String(), "/ui/system/backup") {
		t.Error("integrada, sobra la copia de solo los equipos")
	}
}

func TestPuertosSerieDesdeLaInterfaz(t *testing.T) {
	if b := pagina(t, true, "/ui/serial-ports").Body.String(); !strings.Contains(b, `"ports":[`) {
		t.Errorf("puertos = %s", b)
	}
}

func TestCopiaParaElPanel(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	auth, _ := httpsec.NewUIAuth("", 0, log)
	dir := t.TempDir()
	reg, err := core.NewManager(t.Context(), core.Paths{Devices: dir + "/d", Gateways: dir + "/g", Macros: dir + "/m"}, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	const fabrica = "categories:\n  - id: video\n    label: Vídeo\n"
	for _, f := range []string{"/c", "/base"} {
		if err := os.WriteFile(dir+f, []byte(fabrica), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cat, err := catalog.Load(dir + "/c")
	if err != nil {
		t.Fatal(err)
	}
	base, err := catalog.Load(dir + "/base")
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(reg, nil, cat, config.System{}, auth, log)
	if err != nil {
		t.Fatal(err)
	}
	s.WithBaseCatalog(base)
	mux := http.NewServeMux()
	s.Routes(mux)
	pedir := func(metodo, consulta, cuerpo string) (int, string) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(metodo, "/ui/system/backup"+consulta, strings.NewReader(cuerpo)))
		return w.Code, w.Body.String()
	}

	// El catálogo que trae el programa no va: al recuperar una copia vieja quitaría los productos nuevos.
	if _, b := pedir("GET", "", ""); strings.Contains(b, "catalog:") || !strings.Contains(b, "devices:") {
		t.Fatalf("copia = %s", b)
	}
	if err := cat.SaveCategory("", "audio", "Audio"); err != nil {
		t.Fatal(err)
	}
	if _, b := pedir("GET", "", ""); !strings.Contains(b, "id: audio") {
		t.Fatalf("falta el catálogo cambiado: %s", b)
	}

	const buena = "version: 1\ndevices:\n  - id: proyector\n    driver: pjlink\n    network: {host: 10.0.0.1, port: 4352, transport: tcp}\n    commands: {on: POWR 1}\n"
	if c, b := pedir("PUT", "?probar=1", buena); c != 200 || !strings.Contains(b, `"equipos":1`) || len(reg.List()) != 0 {
		t.Fatalf("probar = %d %s", c, b)
	}
	if c, b := pedir("PUT", "", "version: 7\n"); c != 400 || !strings.Contains(b, `"error"`) {
		t.Fatalf("mala = %d %s", c, b)
	}
	if c, b := pedir("PUT", "", buena); c != 200 || len(reg.List()) != 1 || len(cat.Categories()) != 2 {
		t.Fatalf("poner = %d %s", c, b)
	}
}
