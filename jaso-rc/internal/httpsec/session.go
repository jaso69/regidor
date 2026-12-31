package httpsec

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// CookieName es el nombre de la cookie de sesión de la UI.
const CookieName = "jaso_session"

// bcryptCost es el coste de la función de derivación. 12 tarda ~250 ms en una
// máquina modesta: suficiente para que probar contraseñas a mano no compense, y
// tolerable para un login humano ocasional.
const bcryptCost = 12

// UIAuth protege la UI de administración con contraseña y cookie de sesión.
//
// Es deliberadamente independiente de Authenticator (el token de /api). La API no
// debe aceptar nunca esta cookie: ver el comentario de paquete.
//
// Si no hay contraseña configurada, UIAuth queda deshabilitado y deja pasar todo.
// Es una decisión consciente: cerrar la UI por defecto dejaría fuera a quien
// actualiza el binario antes de fijar la contraseña, sin forma de entrar a
// configurarla. Quien arranca así recibe un aviso, y la UI sigue protegida por la
// lista blanca de redes.
type UIAuth struct {
	enabled bool
	hash    []byte
	ttl     time.Duration
	log     *slog.Logger

	mu   sync.Mutex
	live map[string]time.Time // id de sesión -> instante de caducidad
	// fails cuenta los intentos fallidos por IP, para frenar la fuerza bruta.
	fails map[string]*attempt
}

// attempt es el historial de fallos de una IP.
type attempt struct {
	n     int
	until time.Time // hasta cuándo está bloqueada
}

// NewUIAuth prepara la autenticación de la UI. Con passwordHash vacío queda
// deshabilitada. El hash debe ser un bcrypt (lo genera `jaso-rc -gen-password`).
func NewUIAuth(passwordHash string, ttl time.Duration, log *slog.Logger) (*UIAuth, error) {
	a := &UIAuth{ttl: ttl, log: log, live: map[string]time.Time{}, fails: map[string]*attempt{}}
	if passwordHash == "" {
		return a, nil
	}
	if _, err := bcrypt.Cost([]byte(passwordHash)); err != nil {
		return nil, fmt.Errorf("system.ui.password_hash no es un hash bcrypt válido (genéralo con: jaso-rc -gen-password): %w", err)
	}
	a.enabled = true
	a.hash = []byte(passwordHash)
	return a, nil
}

// Enabled indica si la UI pide contraseña. Las plantillas lo usan para mostrar (o
// no) el botón de salir.
func (a *UIAuth) Enabled() bool { return a.enabled }

// HashPassword deriva el hash bcrypt de una contraseña. Lo usa -gen-password.
func HashPassword(pw string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(pw), bcryptCost)
	return string(h), err
}

// ---------------------------------------------------------------------------
// Freno a la fuerza bruta
// ---------------------------------------------------------------------------

// lockedFor devuelve cuánto queda de bloqueo para esa IP, o 0 si puede intentarlo.
// Solo lo usan los tests: Login consulta y penaliza en el mismo bloqueo del mutex.
func (a *UIAuth) lockedFor(ip string) time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	at, ok := a.fails[ip]
	if !ok {
		return 0
	}
	if d := time.Until(at.until); d > 0 {
		return d
	}
	return 0
}

// penalizeIfLocked comprueba si la IP está bloqueada y, en tal caso, **cuenta el
// intento y alarga el bloqueo**. Devuelve 0 si puede probar la contraseña.
//
// Que un intento hecho durante el bloqueo también penalice es lo que hace que la
// espera crezca de verdad: si solo contaran los intentos que llegan a comparar la
// contraseña, a un atacante le bastaría con espaciarlos justo por encima del bloqueo
// mínimo para martillear a un intento por segundo indefinidamente, sin escalar nunca.
func (a *UIAuth) penalizeIfLocked(ip string) time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	at, ok := a.fails[ip]
	if !ok {
		return 0
	}
	now := time.Now()
	if now.After(at.until) {
		return 0
	}
	at.n++
	d := lockoutFor(at.n)
	at.until = now.Add(d)
	return d
}

// lockoutFor traduce el número de fallos en un tiempo de espera. Los tres primeros
// son gratis (un humano se equivoca), y a partir de ahí crece exponencialmente
// hasta un techo de 5 minutos: un atacante queda limitado a unos pocos intentos por
// hora, y el administrador legítimo nunca espera demasiado.
func lockoutFor(n int) time.Duration {
	if n < 3 {
		return 0
	}
	// El techo se aplica ANTES de desplazar: con un exponente grande, time.Second
	// << (n-3) desborda int64 y vuelve a 0, que dejaría sin freno precisamente al
	// atacante más insistente.
	if n-3 >= 30 {
		return 5 * time.Minute
	}
	d := time.Second << (n - 3) // 1s, 2s, 4s, 8s...
	if d > 5*time.Minute {
		d = 5 * time.Minute
	}
	return d
}

// noteFailure registra un intento fallido y devuelve la espera impuesta.
func (a *UIAuth) noteFailure(ip string) time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	at, ok := a.fails[ip]
	if !ok {
		at = &attempt{}
		a.fails[ip] = at
	}
	at.n++
	d := lockoutFor(at.n)
	at.until = time.Now().Add(d)
	return d
}

// clearFailures olvida el historial de una IP tras un acierto.
func (a *UIAuth) clearFailures(ip string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.fails, ip)
}

// clientIP identifica al cliente para el freno de fuerza bruta. Vale con la IP
// (sin puerto): el mismo supuesto de "sin proxy inverso" que remoteIP.
func clientIP(r *http.Request) string {
	if ip, ok := remoteIP(r); ok {
		return ip.String()
	}
	return r.RemoteAddr
}

// ---------------------------------------------------------------------------
// Sesiones
// ---------------------------------------------------------------------------

// newSessionID genera un identificador de sesión imprevisible.
func newSessionID() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// sweep elimina las sesiones caducadas. Se llama al crear una nueva: no hay
// suficientes administradores como para que merezca la pena una goroutine.
func (a *UIAuth) sweep(now time.Time) {
	for id, exp := range a.live {
		if now.After(exp) {
			delete(a.live, id)
		}
	}
}

// valid comprueba que la sesión exista y no haya caducado. La caducidad es
// absoluta, no deslizante: una sesión robada expira aunque se siga usando.
func (a *UIAuth) valid(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	exp, ok := a.live[id]
	if !ok {
		return false
	}
	if time.Now().After(exp) {
		delete(a.live, id)
		return false
	}
	return true
}

// Login comprueba la contraseña y, si es correcta, abre una sesión y deja la
// cookie. Devuelve la espera pendiente si la IP está frenada por intentos fallidos.
//
// La contraseña se compara siempre contra el hash, aunque esté vacía: bcrypt tarda
// lo mismo con una contraseña incorrecta que con una correcta, así que el tiempo de
// respuesta no revela nada.
func (a *UIAuth) Login(w http.ResponseWriter, r *http.Request, password string) (ok bool, retryAfter time.Duration) {
	if !a.enabled {
		return false, 0
	}
	ip := clientIP(r)
	if d := a.penalizeIfLocked(ip); d > 0 {
		a.log.Warn("login frenado", "remote", ip, "espera", d)
		return false, d
	}
	if bcrypt.CompareHashAndPassword(a.hash, []byte(password)) != nil {
		d := a.noteFailure(ip)
		a.log.Warn("login fallido", "remote", ip, "espera", d)
		return false, d
	}
	a.clearFailures(ip)

	id, err := newSessionID()
	if err != nil {
		a.log.Error("login", "error", err)
		return false, 0
	}
	now := time.Now()
	a.mu.Lock()
	a.sweep(now)
	// Identificador nuevo en cada login: si alguien fijó la cookie de antemano
	// (session fixation), el valor que conoce no sirve.
	a.live[id] = now.Add(a.ttl)
	a.mu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    id,
		Path:     "/",
		HttpOnly: true,                 // fuera del alcance de cualquier JS
		SameSite: http.SameSiteLaxMode, // un POST desde otro sitio no adjunta la cookie: cubre el CSRF
		Secure:   r.TLS != nil,         // solo por HTTPS cuando lo haya
		MaxAge:   int(a.ttl.Seconds()),
	})
	a.log.Info("login correcto", "remote", ip)
	return true, 0
}

// Logout cierra la sesión en el servidor y borra la cookie. Invalidar en servidor
// importa: borrar solo la cookie dejaría el identificador válido para quien lo
// hubiera copiado.
func (a *UIAuth) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(CookieName); err == nil {
		a.mu.Lock()
		delete(a.live, c.Value)
		a.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: "", Path: "/",
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil,
		MaxAge: -1,
	})
}

// LoggedIn indica si la petición trae una sesión válida.
func (a *UIAuth) LoggedIn(r *http.Request) bool {
	if !a.enabled {
		return true
	}
	c, err := r.Cookie(CookieName)
	return err == nil && a.valid(c.Value)
}

// Require exige sesión. Envuelve el router de la UI.
//
// Sin sesión, un navegador va a /login conservando el destino; una petición de HTMX
// no puede seguir un 303 (reemplazaría un fragmento por la página de login entera),
// así que se le responde con la cabecera HX-Redirect, que htmx sí obedece navegando.
func (a *UIAuth) Require(next http.Handler) http.Handler {
	if !a.enabled {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.LoggedIn(r) {
			next.ServeHTTP(w, r)
			return
		}
		if r.Header.Get("HX-Request") != "" {
			w.Header().Set("HX-Redirect", "/login")
			w.WriteHeader(http.StatusOK)
			return
		}
		http.Redirect(w, r, "/login?next="+url.QueryEscape(safeNext(r.URL.RequestURI())), http.StatusSeeOther)
	})
}

// safeNext filtra el destino tras el login para no convertirlo en un redirector
// abierto: solo se admiten rutas de la propia UI. Todo lo demás cae a /ui/devices.
// Se rechaza "//host" porque el navegador lo lee como URL absoluta con esquema
// heredado, no como ruta.
func safeNext(next string) string {
	if !strings.HasPrefix(next, "/ui/") || strings.HasPrefix(next, "//") {
		return "/ui/devices"
	}
	return next
}

// SafeNext expone safeNext al handler de login, que recibe el destino por query.
func SafeNext(next string) string { return safeNext(next) }
