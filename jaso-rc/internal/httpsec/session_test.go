package httpsec

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// cheapHash deriva el hash con el coste mínimo: los tests hacen muchos logins y el
// coste de producción (12) los haría tardar segundos.
func cheapHash(t *testing.T, pw string) string {
	t.Helper()
	h, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt: %v", err)
	}
	return string(h)
}

func newUI(t *testing.T, pw string, ttl time.Duration) *UIAuth {
	t.Helper()
	hash := ""
	if pw != "" {
		hash = cheapHash(t, pw)
	}
	a, err := NewUIAuth(hash, ttl, quietLogger())
	if err != nil {
		t.Fatalf("NewUIAuth: %v", err)
	}
	return a
}

// req construye una petición con IP de origen, para que el freno por IP distinga.
func req(method, target, remote string) *http.Request {
	r := httptest.NewRequest(method, target, nil)
	r.RemoteAddr = remote
	return r
}

func TestNewUIAuthRechazaHashInvalido(t *testing.T) {
	if _, err := NewUIAuth("no-es-bcrypt", time.Hour, quietLogger()); err == nil {
		t.Fatal("se esperaba error con un hash que no es bcrypt")
	}
}

// Sin contraseña configurada la UI queda abierta: es la vía de escape para no dejar
// fuera a quien actualiza el binario antes de fijarla.
func TestUIAuthDeshabilitadoDejaPasar(t *testing.T) {
	a := newUI(t, "", time.Hour)
	if a.Enabled() {
		t.Fatal("no debería estar habilitado")
	}
	if !a.LoggedIn(req("GET", "/ui/devices", "1.2.3.4:1")) {
		t.Error("sin contraseña, toda petición cuenta como autenticada")
	}
	rec := httptest.NewRecorder()
	a.Require(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rec, req("GET", "/ui/devices", "1.2.3.4:1"))
	if rec.Code != http.StatusOK {
		t.Errorf("estado %d, se esperaba 200", rec.Code)
	}
	// Y no se puede entrar por la puerta del login, que no existe.
	if ok, _ := a.Login(httptest.NewRecorder(), req("POST", "/login", "1.2.3.4:1"), ""); ok {
		t.Error("Login no debería aceptar nada con la autenticación deshabilitada")
	}
}

// okHandlerSimple responde 200; sirve para comprobar si Require dejó pasar.
func okHandlerSimple() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
}

func TestRequireSinSesionRedirigeAlLogin(t *testing.T) {
	a := newUI(t, "secreta1", time.Hour)
	rec := httptest.NewRecorder()
	a.Require(okHandlerSimple()).ServeHTTP(rec, req("GET", "/ui/devices/proy/edit", "1.2.3.4:1"))

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("estado %d, se esperaba 303", rec.Code)
	}
	loc := rec.Header().Get("Location")
	if !strings.HasPrefix(loc, "/login?next=") {
		t.Fatalf("Location = %q, se esperaba redirección al login", loc)
	}
	if !strings.Contains(loc, "%2Fui%2Fdevices%2Fproy%2Fedit") {
		t.Errorf("Location = %q: el destino debe ir escapado en la query", loc)
	}
}

// HTMX no puede seguir un 303 (metería la página de login dentro de un fragmento):
// se le responde con HX-Redirect, que sí obedece navegando.
func TestRequireSinSesionRespondeHXRedirect(t *testing.T) {
	a := newUI(t, "secreta1", time.Hour)
	r := req("GET", "/ui/devices/proy/status", "1.2.3.4:1")
	r.Header.Set("HX-Request", "true")
	rec := httptest.NewRecorder()
	a.Require(okHandlerSimple()).ServeHTTP(rec, r)

	if rec.Code != http.StatusOK {
		t.Errorf("estado %d, se esperaba 200", rec.Code)
	}
	if got := rec.Header().Get("HX-Redirect"); got != "/login" {
		t.Errorf("HX-Redirect = %q, se esperaba /login", got)
	}
	if rec.Header().Get("Location") != "" {
		t.Error("no debe haber redirección HTTP para una petición de htmx")
	}
}

// loginAndCookie hace login y devuelve la cookie de sesión resultante.
func loginAndCookie(t *testing.T, a *UIAuth, pw, remote string) *http.Cookie {
	t.Helper()
	rec := httptest.NewRecorder()
	ok, wait := a.Login(rec, req("POST", "/login", remote), pw)
	if !ok {
		t.Fatalf("login falló (espera %v)", wait)
	}
	res := rec.Result()
	for _, c := range res.Cookies() {
		if c.Name == CookieName {
			return c
		}
	}
	t.Fatal("no se recibió la cookie de sesión")
	return nil
}

func TestLoginCorrectoAbreSesion(t *testing.T) {
	a := newUI(t, "secreta1", time.Hour)
	c := loginAndCookie(t, a, "secreta1", "1.2.3.4:1")

	if !c.HttpOnly {
		t.Error("la cookie debe ser HttpOnly: fuera del alcance de JS")
	}
	if c.SameSite != http.SameSiteLaxMode {
		t.Error("la cookie debe ser SameSite=Lax: es lo que corta el CSRF")
	}
	if c.Value == "" {
		t.Error("la cookie no lleva identificador")
	}

	r := req("GET", "/ui/devices", "1.2.3.4:1")
	r.AddCookie(c)
	if !a.LoggedIn(r) {
		t.Error("la sesión recién creada debería valer")
	}
	rec := httptest.NewRecorder()
	a.Require(okHandlerSimple()).ServeHTTP(rec, r)
	if rec.Code != http.StatusOK {
		t.Errorf("estado %d, se esperaba 200", rec.Code)
	}
}

func TestLoginContrasenaIncorrecta(t *testing.T) {
	a := newUI(t, "secreta1", time.Hour)
	rec := httptest.NewRecorder()
	ok, _ := a.Login(rec, req("POST", "/login", "1.2.3.4:1"), "otra")
	if ok {
		t.Fatal("no debería aceptar una contraseña incorrecta")
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Error("un login fallido no debe dejar cookie")
	}
}

// Cada login genera un identificador nuevo: una cookie fijada de antemano no sirve.
func TestLoginRenuevaElIdentificador(t *testing.T) {
	a := newUI(t, "secreta1", time.Hour)
	c1 := loginAndCookie(t, a, "secreta1", "1.2.3.4:1")
	c2 := loginAndCookie(t, a, "secreta1", "1.2.3.4:1")
	if c1.Value == c2.Value {
		t.Error("dos logins no deben compartir identificador de sesión")
	}
}

// Cerrar sesión debe invalidarla en el servidor, no solo borrar la cookie: si no,
// quien hubiera copiado el identificador seguiría dentro.
func TestLogoutInvalidaEnServidor(t *testing.T) {
	a := newUI(t, "secreta1", time.Hour)
	c := loginAndCookie(t, a, "secreta1", "1.2.3.4:1")

	r := req("POST", "/logout", "1.2.3.4:1")
	r.AddCookie(c)
	rec := httptest.NewRecorder()
	a.Logout(rec, r)

	var cleared bool
	for _, got := range rec.Result().Cookies() {
		if got.Name == CookieName && got.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Error("la cookie debería borrarse en el navegador")
	}

	r2 := req("GET", "/ui/devices", "1.2.3.4:1")
	r2.AddCookie(c) // el atacante conserva el valor antiguo
	if a.LoggedIn(r2) {
		t.Error("la sesión debería estar invalidada en el servidor")
	}
}

func TestSesionCaduca(t *testing.T) {
	a := newUI(t, "secreta1", 30*time.Millisecond)
	c := loginAndCookie(t, a, "secreta1", "1.2.3.4:1")

	r := req("GET", "/ui/devices", "1.2.3.4:1")
	r.AddCookie(c)
	if !a.LoggedIn(r) {
		t.Fatal("debería valer recién creada")
	}
	time.Sleep(60 * time.Millisecond)
	if a.LoggedIn(r) {
		t.Error("la sesión debería haber caducado")
	}
}

func TestCookieDesconocidaNoVale(t *testing.T) {
	a := newUI(t, "secreta1", time.Hour)
	r := req("GET", "/ui/devices", "1.2.3.4:1")
	r.AddCookie(&http.Cookie{Name: CookieName, Value: "inventado"})
	if a.LoggedIn(r) {
		t.Error("un identificador inventado no debería valer")
	}
}

// Tras varios fallos la IP se frena, y el freno cede tras un acierto... que ya no
// llega, porque durante el bloqueo ni siquiera se comprueba la contraseña.
func TestFrenoDeFuerzaBruta(t *testing.T) {
	a := newUI(t, "secreta1", time.Hour)
	const ip = "9.9.9.9:1"

	// Los tres primeros fallos no imponen espera: un humano se equivoca.
	for i := 1; i <= 2; i++ {
		if _, wait := a.Login(httptest.NewRecorder(), req("POST", "/login", ip), "mala"); wait != 0 {
			t.Fatalf("fallo #%d: espera %v, se esperaba 0", i, wait)
		}
	}
	// El tercero ya frena.
	_, wait := a.Login(httptest.NewRecorder(), req("POST", "/login", ip), "mala")
	if wait <= 0 {
		t.Fatal("tras 3 fallos debería imponerse una espera")
	}
	// Y ahora ni la contraseña buena entra, mientras dure el bloqueo.
	ok, wait := a.Login(httptest.NewRecorder(), req("POST", "/login", ip), "secreta1")
	if ok {
		t.Error("durante el bloqueo no se debe aceptar el login")
	}
	if wait <= 0 {
		t.Error("debería informar de cuánto queda de bloqueo")
	}

	// El freno es por IP: otro cliente no queda castigado.
	if ok, _ := a.Login(httptest.NewRecorder(), req("POST", "/login", "8.8.8.8:1"), "secreta1"); !ok {
		t.Error("otra IP no debería estar frenada")
	}
}

// Insistir durante el bloqueo debe alargarlo. Si no, a un atacante le bastaría con
// esperar el bloqueo mínimo entre intentos para martillear a ritmo constante.
func TestInsistirDuranteElBloqueoEscalaLaEspera(t *testing.T) {
	a := newUI(t, "secreta1", time.Hour)
	const ip = "6.6.6.6:1"

	var wait time.Duration
	for i := 0; i < 3; i++ { // llega al primer bloqueo
		_, wait = a.Login(httptest.NewRecorder(), req("POST", "/login", ip), "mala")
	}
	if wait <= 0 {
		t.Fatal("debería haber bloqueo tras 3 fallos")
	}

	// Cada intento durante el bloqueo lo alarga.
	prev := wait
	for i := 0; i < 3; i++ {
		_, wait = a.Login(httptest.NewRecorder(), req("POST", "/login", ip), "mala")
		if wait <= prev {
			t.Fatalf("intento #%d durante el bloqueo: espera %v, no crece respecto a %v", i+1, wait, prev)
		}
		prev = wait
	}
}

// Un acierto olvida el historial de fallos.
func TestAciertoLimpiaElFreno(t *testing.T) {
	a := newUI(t, "secreta1", time.Hour)
	const ip = "7.7.7.7:1"
	a.Login(httptest.NewRecorder(), req("POST", "/login", ip), "mala")
	a.Login(httptest.NewRecorder(), req("POST", "/login", ip), "mala")
	if ok, _ := a.Login(httptest.NewRecorder(), req("POST", "/login", ip), "secreta1"); !ok {
		t.Fatal("dos fallos no deberían bloquear todavía")
	}
	if d := a.lockedFor("7.7.7.7"); d != 0 {
		t.Errorf("tras acertar, la IP no debería seguir frenada (queda %v)", d)
	}
}

func TestLockoutCrece(t *testing.T) {
	if lockoutFor(2) != 0 {
		t.Error("los dos primeros fallos no frenan")
	}
	if lockoutFor(3) != time.Second {
		t.Errorf("lockoutFor(3) = %v, se esperaba 1s", lockoutFor(3))
	}
	if lockoutFor(4) != 2*time.Second {
		t.Errorf("lockoutFor(4) = %v, se esperaba 2s", lockoutFor(4))
	}
	if lockoutFor(100) != 5*time.Minute {
		t.Errorf("lockoutFor(100) = %v, se esperaba el techo de 5min", lockoutFor(100))
	}
}

// safeNext no debe permitir que /login?next=... mande al usuario fuera del sitio.
func TestSafeNext(t *testing.T) {
	cases := map[string]string{
		"/ui/devices":          "/ui/devices",
		"/ui/system?ok=1":      "/ui/system?ok=1",
		"":                     "/ui/devices",
		"/api/devices":         "/ui/devices",
		"/login":               "/ui/devices",
		"https://malo.example": "/ui/devices",
		"//malo.example":       "/ui/devices",
		"//malo.example/ui/":   "/ui/devices",
	}
	for in, want := range cases {
		if got := SafeNext(in); got != want {
			t.Errorf("SafeNext(%q) = %q, se esperaba %q", in, got, want)
		}
	}
}
