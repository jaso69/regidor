package httpsec

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// okHandler responde 200 y expone lo que llegó al handler aguas abajo, para poder
// comprobar que el middleware limpió la query y pobló el contexto.
func okHandler(seen *http.Request) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*seen = *r
		w.WriteHeader(http.StatusOK)
	})
}

func TestRestrictIPs(t *testing.T) {
	nets, err := ParseCIDRs([]string{"192.168.1.0/24", "127.0.0.1/32"})
	if err != nil {
		t.Fatalf("ParseCIDRs: %v", err)
	}
	h := RestrictIPs(nets, quietLogger(), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	cases := []struct {
		remote string
		want   int
	}{
		{"192.168.1.50:1234", http.StatusOK},
		{"127.0.0.1:1234", http.StatusOK},
		{"[::ffff:192.168.1.50]:1234", http.StatusOK}, // IPv4 mapeada en IPv6
		{"192.168.2.50:1234", http.StatusForbidden},
		{"10.0.0.1:1234", http.StatusForbidden},
		{"basura", http.StatusForbidden}, // origen indeterminable: se corta
	}
	for _, c := range cases {
		req := httptest.NewRequest("GET", "/api/devices", nil)
		req.RemoteAddr = c.remote
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("remote %s: estado %d, se esperaba %d", c.remote, rec.Code, c.want)
		}
	}
}

// Sin redes configuradas no se restringe nada: compatibilidad con la config previa.
func TestRestrictIPsSinRedesNoRestringe(t *testing.T) {
	h := RestrictIPs(nil, quietLogger(), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "8.8.8.8:1234"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("estado %d, se esperaba 200", rec.Code)
	}
}

func TestParseCIDRsRechazaRedInvalida(t *testing.T) {
	if _, err := ParseCIDRs([]string{"192.168.1.0"}); err == nil {
		t.Fatal("se esperaba error con una red sin máscara")
	}
}

func newAuth(t *testing.T, tokens ...Token) *Authenticator {
	t.Helper()
	a, err := NewAuthenticator(tokens, quietLogger())
	if err != nil {
		t.Fatalf("NewAuthenticator: %v", err)
	}
	return a
}

func TestNewAuthenticatorRechazaHashInvalido(t *testing.T) {
	if _, err := NewAuthenticator([]Token{{Name: "x", SHA256: "abc"}}, quietLogger()); err == nil {
		t.Fatal("se esperaba error con un SHA-256 demasiado corto")
	}
}

// Sin tokens configurados la API se cierra, no se queda abierta.
func TestRequireSinTokensRechazaTodo(t *testing.T) {
	var seen http.Request
	h := newAuth(t).Require(okHandler(&seen))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/devices?token=loquesea", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("estado %d, se esperaba 401", rec.Code)
	}
}

func TestRequireAceptaBearer(t *testing.T) {
	const raw = "s3cr3t"
	var seen http.Request
	h := newAuth(t, Token{Name: "panel", SHA256: Sum(raw)}).Require(okHandler(&seen))

	req := httptest.NewRequest("GET", "/api/devices", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("estado %d, se esperaba 200", rec.Code)
	}
	if got := TokenName(seen.Context()); got != "panel" {
		t.Errorf("TokenName = %q, se esperaba \"panel\"", got)
	}
	if ReadOnly(seen.Context()) {
		t.Error("el token no es de solo lectura")
	}
}

func TestRequireAceptaTokenEnQuery(t *testing.T) {
	const raw = "s3cr3t"
	var seen http.Request
	h := newAuth(t, Token{Name: "panel", SHA256: Sum(raw)}).Require(okHandler(&seen))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/devices?token="+raw, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("estado %d, se esperaba 200", rec.Code)
	}
}

// El token de la query no debe llegar al handler: runCommand trata la query como
// parámetros del comando, y además no queremos que se propague a ningún sitio.
func TestRequireEliminaTokenDeLaQuery(t *testing.T) {
	const raw = "s3cr3t"
	var seen http.Request
	h := newAuth(t, Token{Name: "panel", SHA256: Sum(raw)}).Require(okHandler(&seen))

	h.ServeHTTP(httptest.NewRecorder(),
		httptest.NewRequest("GET", "/api/devices/x/commands/vol?token="+raw+"&level=30", nil))

	q := seen.URL.Query()
	if q.Has("token") {
		t.Error("el token sigue en la query del handler")
	}
	if got := q.Get("level"); got != "30" {
		t.Errorf("level = %q, se esperaba \"30\": los demás parámetros deben sobrevivir", got)
	}
}

// El token también se elimina de la query cuando la autenticación vino por cabecera.
func TestRequireEliminaTokenDeLaQueryConBearer(t *testing.T) {
	const raw = "s3cr3t"
	var seen http.Request
	h := newAuth(t, Token{Name: "panel", SHA256: Sum(raw)}).Require(okHandler(&seen))

	req := httptest.NewRequest("GET", "/api/devices?token=basura", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("estado %d, se esperaba 200: manda la cabecera", rec.Code)
	}
	if seen.URL.Query().Has("token") {
		t.Error("el token sigue en la query del handler")
	}
}

func TestRequireRechaza(t *testing.T) {
	const raw = "s3cr3t"
	var seen http.Request
	h := newAuth(t, Token{Name: "panel", SHA256: Sum(raw)}).Require(okHandler(&seen))

	cases := []struct {
		nombre string
		url    string
		header string
	}{
		{"sin token", "/api/devices", ""},
		{"token erróneo", "/api/devices?token=otro", ""},
		{"bearer erróneo", "/api/devices", "Bearer otro"},
		{"esquema no bearer", "/api/devices", "Basic " + raw},
		{"token vacío", "/api/devices?token=", ""},
	}
	for _, c := range cases {
		req := httptest.NewRequest("GET", c.url, nil)
		if c.header != "" {
			req.Header.Set("Authorization", c.header)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: estado %d, se esperaba 401", c.nombre, rec.Code)
		}
		if got := rec.Header().Get("WWW-Authenticate"); got == "" {
			t.Errorf("%s: falta la cabecera WWW-Authenticate", c.nombre)
		}
	}
}

// Varios tokens conviven; cada uno se identifica por su nombre y conserva su
// condición de solo lectura.
func TestRequireDistingueTokens(t *testing.T) {
	var seen http.Request
	h := newAuth(t,
		Token{Name: "panel", SHA256: Sum("aaa")},
		Token{Name: "cartelera", SHA256: Sum("bbb"), ReadOnly: true},
	).Require(okHandler(&seen))

	for _, c := range []struct {
		raw      string
		name     string
		readOnly bool
	}{
		{"aaa", "panel", false},
		{"bbb", "cartelera", true},
	} {
		req := httptest.NewRequest("GET", "/api/devices", nil)
		req.Header.Set("Authorization", "Bearer "+c.raw)
		h.ServeHTTP(httptest.NewRecorder(), req)

		if got := TokenName(seen.Context()); got != c.name {
			t.Errorf("TokenName = %q, se esperaba %q", got, c.name)
		}
		if got := ReadOnly(seen.Context()); got != c.readOnly {
			t.Errorf("%s: ReadOnly = %v, se esperaba %v", c.name, got, c.readOnly)
		}
	}
}

// Sin pasar por Require, el contexto no lleva token: los ayudantes deben devolver
// el cero sin entrar en pánico.
func TestAyudantesSinContexto(t *testing.T) {
	ctx := httptest.NewRequest("GET", "/", nil).Context()
	if TokenName(ctx) != "" {
		t.Error("TokenName debería ser vacío")
	}
	if ReadOnly(ctx) {
		t.Error("ReadOnly debería ser false")
	}
}

func TestRequireAdmin(t *testing.T) {
	a, err := NewAuthenticator([]Token{{Name: "panel", SHA256: Sum("panel")}, {Name: "regidor", SHA256: Sum("regidor"), Admin: true}},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	h := a.RequireAdmin(okHandlerSimple())
	for _, c := range []struct {
		ruta, cabecera string
		codigo         int
	}{
		{"/ui/devices", "Bearer regidor", 200},
		{"/ui/devices", "Bearer panel", 401},
		{"/ui/devices", "regidor", 401},
		{"/ui/devices", "", 401},
		{"/ui/devices?token=regidor", "", 401},
	} {
		r := httptest.NewRequest("GET", c.ruta, nil)
		if c.cabecera != "" {
			r.Header.Set("Authorization", c.cabecera)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.codigo {
			t.Errorf("%s con %q = %d, se esperaba %d", c.ruta, c.cabecera, w.Code, c.codigo)
		}
	}
}
