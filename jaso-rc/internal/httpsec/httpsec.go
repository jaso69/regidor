// Package httpsec contiene los controles de acceso HTTP del sistema: la lista
// blanca de redes de origen y la autenticación por token de la API.
//
// Hay dos clientes con amenazas distintas y por eso hay dos mecanismos, que no
// se mezclan:
//
//   - Los paneles e integraciones llaman a /api con un token. No pueden iniciar
//     sesión, así que llevan una credencial fija.
//   - Las personas usan /ui desde un navegador. De momento solo las protege la
//     lista blanca de redes; cuando haya login, será con cookie de sesión.
//
// La regla que no se debe romper: /api NUNCA debe aceptar una cookie de sesión.
// Como un comando se puede ejecutar por GET (ver api.Server.Routes), si la cookie
// bastase para autenticar, cualquier página que visitara un administrador podría
// apagar un equipo con un simple <img src="http://host/api/devices/x/commands/off">;
// el navegador adjuntaría la cookie sola. Con token no ocurre: una página ajena
// no lo conoce.
package httpsec

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
)

// ---------------------------------------------------------------------------
// Lista blanca de redes
// ---------------------------------------------------------------------------

// ParseCIDRs traduce las redes de la configuración a prefijos. Se llama al
// arrancar para fallar rápido ante una red mal escrita.
func ParseCIDRs(cidrs []string) ([]netip.Prefix, error) {
	nets := make([]netip.Prefix, 0, len(cidrs))
	for _, c := range cidrs {
		p, err := netip.ParsePrefix(strings.TrimSpace(c))
		if err != nil {
			return nil, fmt.Errorf("red no válida %q: %w", c, err)
		}
		nets = append(nets, p.Masked())
	}
	return nets, nil
}

// remoteIP extrae la IP de origen de la petición. Devuelve false si no se puede
// determinar, en cuyo caso la petición se rechaza: es preferible cortar una
// petición legítima a dejar pasar una que no sabemos de dónde viene.
//
// Asume que el binario escucha directamente en la red, sin proxy inverso: por eso
// RemoteAddr es la IP real del cliente y no se mira X-Forwarded-For, que cualquiera
// puede falsificar. Si algún día se pone un proxy (Caddy, nginx) delante, RemoteAddr
// pasará a ser siempre la del proxy y esta lista blanca dejará de filtrar nada:
// habrá que añadir aquí una lista de proxies de confianza y leer X-Forwarded-For
// solo cuando la conexión venga de uno de ellos.
func remoteIP(r *http.Request) (netip.Addr, bool) {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		// Algunos transportes (y los tests con httptest) traen la dirección sin
		// puerto.
		addr, err2 := netip.ParseAddr(r.RemoteAddr)
		if err2 != nil {
			return netip.Addr{}, false
		}
		return addr.Unmap(), true
	}
	return ap.Addr().Unmap(), true
}

// RestrictIPs deja pasar solo las peticiones cuya IP de origen caiga en alguna de
// las redes dadas. Con la lista vacía no restringe nada (configuración por
// defecto, compatible con lo de antes); quien la deja vacía recibe un aviso al
// arrancar.
//
// Se monta como capa más externa, de modo que protege tanto la API como la UI.
func RestrictIPs(nets []netip.Prefix, log *slog.Logger, next http.Handler) http.Handler {
	if len(nets) == 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip, ok := remoteIP(r)
		if ok {
			for _, n := range nets {
				if n.Contains(ip) {
					next.ServeHTTP(w, r)
					return
				}
			}
		}
		log.Warn("origen rechazado", "remote", r.RemoteAddr, "path", r.URL.Path)
		http.Error(w, "origen no autorizado", http.StatusForbidden)
	})
}

// ---------------------------------------------------------------------------
// Autenticación por token
// ---------------------------------------------------------------------------

// Token es una credencial de la API tal como se configura: un nombre para poder
// revocarla sin tocar las demás, el SHA-256 del token en hexadecimal (el token en
// claro nunca se guarda) y si es de solo lectura.
type Token struct {
	Name     string
	SHA256   string
	ReadOnly bool
	// Admin abre también la interfaz de administración integrada (ver RequireAdmin).
	Admin bool
}

// token es la forma interna, con el hash ya decodificado.
type token struct {
	name     string
	sum      [32]byte
	readOnly bool
	admin    bool
}

// Authenticator valida los tokens de la API.
type Authenticator struct {
	tokens []token
	log    *slog.Logger
}

// NewAuthenticator prepara el autenticador. Falla si algún hash no es un SHA-256
// hexadecimal de 64 caracteres. Con la lista vacía el autenticador rechaza todas
// las peticiones: la API se cierra en vez de quedarse abierta, que es el fallo
// seguro (quien arranca así recibe un aviso y un puntero a -gen-token).
func NewAuthenticator(tokens []Token, log *slog.Logger) (*Authenticator, error) {
	out := make([]token, 0, len(tokens))
	for _, t := range tokens {
		raw, err := hex.DecodeString(t.SHA256)
		if err != nil || len(raw) != sha256.Size {
			return nil, fmt.Errorf("token %q: 'sha256' debe ser un SHA-256 en hexadecimal (64 caracteres)", t.Name)
		}
		tk := token{name: t.Name, readOnly: t.ReadOnly, admin: t.Admin}
		copy(tk.sum[:], raw)
		out = append(out, tk)
	}
	return &Authenticator{tokens: out, log: log}, nil
}

// lookup busca el token cuyo hash coincide. Compara contra todos sin cortar en el
// primer acierto y con comparación en tiempo constante, para no filtrar por el
// tiempo de respuesta cuántos tokens hay ni cuál acertó parcialmente.
func (a *Authenticator) lookup(raw string) (token, bool) {
	sum := sha256.Sum256([]byte(raw))
	var found token
	hit := 0
	for _, t := range a.tokens {
		if subtle.ConstantTimeCompare(sum[:], t.sum[:]) == 1 {
			found, hit = t, 1
		}
	}
	return found, hit == 1
}

// extract saca el token de la petición y lo devuelve junto con la petición ya
// limpia. Se admiten dos formas:
//
//   - "Authorization: Bearer <token>", la principal.
//   - "?token=<token>", respaldo para los paneles AV que solo saben abrir una URL
//     y no pueden fijar cabeceras.
//
// El parámetro token se elimina siempre de la query, venga o no por cabecera, por
// dos motivos: para que runCommand no lo confunda con un parámetro del comando (lee
// toda la query string), y para que no acabe en ningún sitio aguas abajo.
//
// Hoy el token en la query tampoco llega al log porque logRequests registra
// r.URL.Path, no la query. Si eso se cambiara a r.URL.String() se empezarían a
// escribir tokens en claro en el log.
func extract(r *http.Request) (string, *http.Request) {
	raw := ""
	if h := r.Header.Get("Authorization"); h != "" {
		if v, ok := strings.CutPrefix(h, "Bearer "); ok {
			raw = strings.TrimSpace(v)
		}
	}
	if q := r.URL.Query(); q.Has("token") {
		if raw == "" {
			raw = q.Get("token")
		}
		q.Del("token")
		u := *r.URL
		u.RawQuery = q.Encode()
		r = r.Clone(r.Context())
		r.URL = &u
	}
	return raw, r
}

type ctxKey struct{}

// Require exige un token válido. Es el middleware que envuelve /api.
func (a *Authenticator) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, r := extract(r)
		if raw == "" {
			a.deny(w, r, "sin token")
			return
		}
		tk, ok := a.lookup(raw)
		if !ok {
			a.deny(w, r, "token no reconocido")
			return
		}
		ctx := context.WithValue(r.Context(), ctxKey{}, tk)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// RequireAdmin exige un token con Admin. Es lo que envuelve /ui cuando la interfaz va integrada en
// otro programa. Solo vale por cabecera, que un navegador no manda por su cuenta: una dirección con
// el token acabaría en un historial.
func (a *Authenticator) RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if tk, hay := a.lookup(strings.TrimSpace(raw)); !ok || !hay || !tk.admin {
			a.deny(w, r, "la interfaz integrada pide un token de administración")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// deny responde 401 sin revelar nada sobre el token recibido.
func (a *Authenticator) deny(w http.ResponseWriter, r *http.Request, reason string) {
	a.log.Warn("api no autorizada", "remote", r.RemoteAddr, "path", r.URL.Path, "motivo", reason)
	w.Header().Set("WWW-Authenticate", `Bearer realm="jaso-rc"`)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(`{"error":"token no válido o ausente"}` + "\n"))
}

// TokenName devuelve el nombre del token con el que se autenticó la petición, para
// la traza de auditoría. Vacío si la petición no pasó por Require.
func TokenName(ctx context.Context) string {
	tk, _ := ctx.Value(ctxKey{}).(token)
	return tk.name
}

// ReadOnly indica si la petición viene de un token de solo lectura, que puede
// consultar equipos y estado pero no ejecutar comandos. Los handlers que actúan
// sobre un equipo deben consultarlo.
func ReadOnly(ctx context.Context) bool {
	tk, _ := ctx.Value(ctxKey{}).(token)
	return tk.readOnly
}

// Sum devuelve el SHA-256 en hexadecimal de un token en claro. Lo usa -gen-token
// para imprimir lo que hay que pegar en system.yaml.
func Sum(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
