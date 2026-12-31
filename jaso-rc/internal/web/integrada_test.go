package web

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"jaso-rc/internal/catalog"
	"jaso-rc/internal/config"
	"jaso-rc/internal/core"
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
	if !strings.Contains(pagina(t, true, "/ui/system").Body.String(), "/ui/system/backup") {
		t.Error("integrada, falta la copia de seguridad")
	}
}

func TestPuertosSerieDesdeLaInterfaz(t *testing.T) {
	if b := pagina(t, true, "/ui/serial-ports").Body.String(); !strings.Contains(b, `"ports":[`) {
		t.Errorf("puertos = %s", b)
	}
}
