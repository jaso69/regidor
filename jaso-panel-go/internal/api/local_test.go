package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"jaso-panel/internal/auth"
	"jaso-panel/internal/config"
)

// arnesLocal monta el panel como en un equipo de verdad: con token local y un jaso-rc detrás.
func arnesLocal(t *testing.T) (*arnes, *[]*http.Request) {
	t.Helper()
	recibidas := &[]*http.Request{}
	control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*recibidas = append(*recibidas, r)
		if r.URL.Path == "/ui/mover" {
			http.Redirect(w, r, "/ui/devices", http.StatusSeeOther)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "jaso_session", Value: "x"})
		_, _ = io.WriteString(w, "interfaz de jaso-rc")
	}))
	t.Cleanup(control.Close)
	u, _ := url.Parse(control.URL)
	return nuevoArnesAjustado(t, time.Second, func(c *config.Config) {
		c.LocalToken, c.ControlURL, c.ControlToken = "local", u, "token-control"
	}), recibidas
}

// pedirCrudo hace la petición sin seguir redirecciones.
func (a *arnes) pedirCrudo(metodo, ruta, cuerpo string, cabeceras map[string]string) (*http.Response, string) {
	a.t.Helper()
	p, _ := http.NewRequest(metodo, a.servidor.URL+ruta, strings.NewReader(cuerpo))
	for k, v := range cabeceras {
		p.Header.Set(k, v)
	}
	c := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := c.Do(p)
	if err != nil {
		a.t.Fatal(err)
	}
	defer func() { _ = r.Body.Close() }()
	b, _ := io.ReadAll(r.Body)
	return r, string(b)
}

func galletaDe(r *http.Response) string {
	for _, c := range r.Cookies() {
		if c.Name == auth.SessionCookie {
			return c.Name + "=" + c.Value
		}
	}
	return ""
}

func (a *arnes) entrarConPase() string {
	a.t.Helper()
	r, cuerpo := a.pedirCrudo("POST", "/api/auth/pase", "", map[string]string{"Authorization": "Bearer local"})
	var d struct{ Pase string }
	if err := json.Unmarshal([]byte(cuerpo), &d); err != nil || r.StatusCode != 200 || d.Pase == "" {
		a.t.Fatalf("pase = %d %s", r.StatusCode, cuerpo)
	}
	r, _ = a.pedirCrudo("GET", "/entrar?pase="+d.Pase, "", nil)
	galleta := galletaDe(r)
	if r.StatusCode != http.StatusSeeOther || r.Header.Get("Location") != "/editor" || galleta == "" {
		a.t.Fatalf("entrar = %d %v", r.StatusCode, r.Header)
	}
	// De un solo uso.
	r, _ = a.pedirCrudo("GET", "/entrar?pase="+d.Pase, "", nil)
	if galletaDe(r) != "" {
		a.t.Fatal("el pase ha valido dos veces")
	}
	return galleta
}

func TestEntradaLocalSinContrasena(t *testing.T) {
	a, _ := arnesLocal(t)
	galleta := a.entrarConPase()
	if r, _ := a.pedirCrudo("GET", "/api/auth/me", "", map[string]string{"Cookie": galleta}); r.StatusCode != 200 {
		t.Fatalf("me = %d", r.StatusCode)
	}
	for _, cab := range []map[string]string{nil, {"Authorization": "Bearer otro"}, {"Authorization": "Bearer "}, {"Cookie": galleta}} {
		if r, _ := a.pedirCrudo("POST", "/api/auth/pase", "", cab); r.StatusCode != http.StatusUnauthorized {
			t.Errorf("pase con %v = %d, se esperaba 401", cab, r.StatusCode)
		}
	}
	if r, _ := a.pedirCrudo("GET", "/entrar?pase=inventado", "", nil); galletaDe(r) != "" {
		t.Error("un pase inventado ha abierto sesión")
	}
}

func TestPaseCaduca(t *testing.T) {
	var p pases
	ahora := time.Now()
	pase, _ := p.nuevo(ahora)
	if p.gastar(pase, ahora.Add(duracionDelPase+time.Second)) {
		t.Error("ha valido caducado")
	}
}

func TestSinTokenLocalNoHayEntrada(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	for _, ruta := range []string{"/entrar?pase=", "/ui/devices", "/static/style.css"} {
		if r, _ := a.pedirCrudo("GET", ruta, "", nil); r.StatusCode != http.StatusNotFound {
			t.Errorf("%s = %d, se esperaba 404", ruta, r.StatusCode)
		}
	}
	if r, _ := a.pedirCrudo("POST", "/api/auth/pase", "", map[string]string{"Authorization": "Bearer "}); r.StatusCode != http.StatusNotFound {
		t.Errorf("pase = %d, se esperaba 404", r.StatusCode)
	}
}

func TestLaInterfazDelControlPideSesion(t *testing.T) {
	a, recibidas := arnesLocal(t)
	if r, _ := a.pedirCrudo("GET", "/ui/devices", "", nil); r.StatusCode != http.StatusUnauthorized || len(*recibidas) != 0 {
		t.Fatalf("sin sesión = %d, y han llegado %d peticiones", r.StatusCode, len(*recibidas))
	}
	galleta := a.entrarConPase()
	r, cuerpo := a.pedirCrudo("GET", "/ui/devices?x=1", "", map[string]string{"Cookie": galleta, "Authorization": "Bearer colado"})
	if r.StatusCode != 200 || cuerpo != "interfaz de jaso-rc" {
		t.Fatalf("con sesión = %d %q", r.StatusCode, cuerpo)
	}
	p := (*recibidas)[0]
	if p.Header.Get("Authorization") != "Bearer token-control" || p.Header.Get("Cookie") != "" || p.URL.RawQuery != "x=1" {
		t.Errorf("a jaso-rc le ha llegado %v %v", p.URL, p.Header)
	}
	if r.Header.Get("Set-Cookie") != "" || r.Header.Get("X-Frame-Options") != "SAMEORIGIN" {
		t.Errorf("cabeceras de vuelta: %v", r.Header)
	}
	// Las redirecciones se quedan en este origen.
	if r, _ := a.pedirCrudo("POST", "/ui/mover", "", map[string]string{"Cookie": galleta}); r.Header.Get("Location") != "/ui/devices" {
		t.Errorf("Location = %q", r.Header.Get("Location"))
	}
	// Otra página no puede mandar formularios con la sesión de quien la visita.
	n := len(*recibidas)
	r, _ = a.pedirCrudo("POST", "/ui/devices", "", map[string]string{"Cookie": galleta, "Sec-Fetch-Site": "same-site"})
	if r.StatusCode != http.StatusForbidden || len(*recibidas) != n {
		t.Errorf("formulario de otro origen = %d", r.StatusCode)
	}
}

func TestPonerYQuitarLaContrasena(t *testing.T) {
	a, _ := arnesLocal(t)
	mia, otra := a.entrarConPase(), a.entrarConPase()
	poner := func(p string) int {
		r, _ := a.pedirCrudo("PUT", "/api/auth/password", `{"password":"`+p+`"}`, map[string]string{"Cookie": mia, "Content-Type": "application/json"})
		return r.StatusCode
	}
	entrar := func(p string) int {
		r, _ := a.pedirCrudo("POST", "/api/auth/login", `{"password":"`+p+`"}`, map[string]string{"Content-Type": "application/json"})
		return r.StatusCode
	}
	if poner("corta") != 400 || poner("una-nueva-larga") != 200 {
		t.Fatal("no se ha validado o no se ha guardado")
	}
	if r, _ := a.pedirCrudo("GET", "/api/auth/me", "", map[string]string{"Cookie": otra}); r.StatusCode != 401 {
		t.Error("la otra sesión sigue abierta")
	}
	if entrar("contraseña-de-prueba") != 401 || entrar("una-nueva-larga") != 200 {
		t.Error("vale la vieja, o no vale la nueva")
	}
	if poner("") != 200 || entrar("una-nueva-larga") != 409 {
		t.Error("no se ha quitado")
	}
}

func TestSistemaSoloConSesion(t *testing.T) {
	a, _ := arnesLocal(t)
	if r, _ := a.pedirCrudo("GET", "/api/system", "", nil); r.StatusCode != 401 {
		t.Errorf("sin sesión = %d", r.StatusCode)
	}
	_, cuerpo := a.pedirCrudo("GET", "/api/system", "", map[string]string{"Cookie": a.entrarConPase()})
	if !strings.Contains(cuerpo, `"integrated":true`) || strings.Contains(cuerpo, "token") {
		t.Errorf("sistema = %s", cuerpo)
	}
}

func TestLaAplicacionSeDaSinSesion(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "x.apk")
	if err := os.WriteFile(ruta, []byte("PK"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := nuevoArnesAjustado(t, time.Second, func(c *config.Config) { c.AppPath = ruta })
	r, cuerpo := a.pedirCrudo("GET", "/regidor.apk", "", nil)
	if r.StatusCode != 200 || cuerpo != "PK" || r.Header.Get("Content-Type") != "application/vnd.android.package-archive" {
		t.Fatalf("%d %q %q", r.StatusCode, r.Header.Get("Content-Type"), cuerpo)
	}
	a = nuevoArnesAjustado(t, time.Second, func(*config.Config) {})
	if r, _ := a.pedirCrudo("GET", "/regidor.apk", "", nil); r.StatusCode != 404 {
		t.Fatalf("sin aplicación: %d", r.StatusCode)
	}
}
