package api

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"sort"
	"strings"
	"sync"
	"time"

	"jaso-panel/internal/auth"
	"jaso-panel/internal/server"
	"jaso-panel/internal/store"

	"regidor-idioma"
)

// Lo que hace que Regidor sea un solo programa para quien lo usa:
//
//   - Desde el icono del escritorio se entra sin contraseña (pase y /entrar).
//   - La interfaz de jaso-rc se sirve desde aquí, con esta misma sesión (/ui y /static).
//   - La contraseña solo hace falta para configurar desde otro ordenador, y se pone desde dentro.
//
// El servidor TypeScript no lo tiene: solo existe en un equipo con los dos programas.

const (
	duracionDelPase = time.Minute
	minContrasena   = 8
)

// pases son las entradas de un solo uso. En memoria: duran un minuto.
type pases struct {
	mu    sync.Mutex
	vivos map[[32]byte]time.Time
}

func (p *pases) nuevo(ahora time.Time) (string, error) {
	crudo := make([]byte, 32)
	if _, err := rand.Read(crudo); err != nil {
		return "", err
	}
	pase := base64.RawURLEncoding.EncodeToString(crudo)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.vivos == nil {
		p.vivos = map[[32]byte]time.Time{}
	}
	for k, caduca := range p.vivos {
		if ahora.After(caduca) {
			delete(p.vivos, k)
		}
	}
	p.vivos[sha256.Sum256([]byte(pase))] = ahora.Add(duracionDelPase)
	return pase, nil
}

func (p *pases) gastar(pase string, ahora time.Time) bool {
	clave := sha256.Sum256([]byte(pase))
	p.mu.Lock()
	defer p.mu.Unlock()
	caduca, hay := p.vivos[clave]
	delete(p.vivos, clave)
	return hay && !ahora.After(caduca)
}

func (a *App) rutasLocales() {
	a.mux.HandleFunc("GET /api/system", a.soloAdmin(a.sistema))
	a.mux.HandleFunc("PUT /api/auth/password", a.soloAdmin(a.cambiarContrasena))
	if a.deps.Config.AppPath != "" {
		a.mux.HandleFunc("GET /regidor.apk", a.servirApp)
	}
	if a.deps.Config.LocalToken != "" {
		a.mux.HandleFunc("POST /api/auth/pase", a.darPase)
		a.mux.HandleFunc("GET /entrar", a.entrarConPase)
	}
	if a.deps.Config.ControlURL != nil {
		control := http.NewCrossOriginProtection().Handler(a.control())
		a.mux.Handle("/ui/", control)
		a.mux.Handle("GET /static/", control)
		a.mux.HandleFunc("GET /api/backup", a.soloAdmin(a.guardarCopia))
		a.mux.Handle("POST /api/backup", http.NewCrossOriginProtection().Handler(a.soloAdmin(a.recuperarCopia)))
	}
}

// servirApp da la aplicación a la tablet. Sin sesión: todavía no está conectada, y no lleva nada
// de esta sala.
func (a *App) servirApp(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/vnd.android.package-archive")
	w.Header().Set("Content-Disposition", `attachment; filename="regidor.apk"`)
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, a.deps.Config.AppPath)
}

// darPase lo pide el icono del escritorio, que conoce el token local. El navegador recibe el
// pase, no el token: queda en su historial y en la lista de procesos, y ya no sirve.
func (a *App) darPase(w http.ResponseWriter, r *http.Request) {
	dado, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	x, y := sha256.Sum256([]byte(dado)), sha256.Sum256([]byte(a.deps.Config.LocalToken))
	if subtle.ConstantTimeCompare(x[:], y[:]) != 1 {
		escribirError(w, http.StatusUnauthorized, "token local no válido")
		return
	}
	pase, err := a.pases.nuevo(time.Now())
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{"pase": pase})
}

func (a *App) entrarConPase(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	// Gastado o caducado (por ejemplo, al recargar): si la sesión sigue viva no pasa nada.
	if a.pases.gastar(r.URL.Query().Get("pase"), time.Now()) {
		if !a.abrirSesion(w) {
			return
		}
		a.deps.Log.Info("entrada desde el escritorio")
	}
	http.Redirect(w, r, "/editor", http.StatusSeeOther)
}

// cambiarContrasena pone la que hace falta para entrar desde otro ordenador; vacía, la quita.
func (a *App) cambiarContrasena(w http.ResponseWriter, r *http.Request) {
	var cuerpo cuerpoLogin
	if err := leerJSON(r, &cuerpo); err != nil {
		escribirError(w, http.StatusBadRequest, "cuerpo inválido")
		return
	}
	var err error
	switch {
	case cuerpo.Password == "" && a.deps.Config.LocalToken == "":
		escribirError(w, http.StatusConflict, "sin contraseña no se podría volver a entrar")
		return
	case cuerpo.Password == "":
		err = a.deps.Store.DeleteSetting(store.AdminPasswordHash)
	case len([]rune(cuerpo.Password)) < minContrasena:
		escribirError(w, http.StatusBadRequest, "la contraseña debe tener al menos 8 caracteres")
		return
	default:
		var hash string
		if hash, err = auth.HashPassword(cuerpo.Password); err == nil {
			err = a.deps.Store.SetSetting(store.AdminPasswordHash, hash)
		}
	}
	if err == nil {
		galleta, _ := r.Cookie(auth.SessionCookie) // soloAdmin ya la ha comprobado
		err = auth.DestroyOtherSessions(a.deps.Store.DB(), galleta.Value)
	}
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{"hasPassword": cuerpo.Password != ""})
}

// sistema es lo que la interfaz necesita saber del equipo donde está.
func (a *App) sistema(w http.ResponseWriter, _ *http.Request) {
	_, hay, err := a.deps.Store.Setting(store.AdminPasswordHash)
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{
		"integrated":  a.deps.Config.ControlURL != nil,
		"hasPassword": hay,
		"version":     server.Version,
		"port":        a.deps.Config.Port,
		"addresses":   direcciones(),
	})
}

// direcciones son las IPv4 de este equipo en la red, primero la de salida. Sin las de
// contenedores y máquinas virtuales, donde no hay ninguna tablet.
func direcciones() []string {
	salida := ""
	// Un UDP «conectado» no manda nada: solo elige la dirección de origen.
	if c, err := net.Dial("udp4", "192.0.2.1:9"); err == nil {
		salida = c.LocalAddr().(*net.UDPAddr).IP.String()
		_ = c.Close()
	}
	lista := []string{}
	tarjetas, _ := net.Interfaces()
	for _, t := range tarjetas {
		if t.Flags&net.FlagUp == 0 || t.Flags&net.FlagLoopback != 0 || virtual(t.Name) {
			continue
		}
		dirs, _ := t.Addrs()
		for _, d := range dirs {
			if red, ok := d.(*net.IPNet); ok && red.IP.To4() != nil && !red.IP.IsLinkLocalUnicast() {
				lista = append(lista, red.IP.String())
			}
		}
	}
	sort.SliceStable(lista, func(i, j int) bool { return lista[i] == salida && lista[j] != salida })
	return lista
}

func virtual(nombre string) bool {
	for _, p := range []string{"docker", "br-", "veth", "virbr", "podman"} {
		if strings.HasPrefix(nombre, p) {
			return true
		}
	}
	return false
}

// control sirve la interfaz de jaso-rc con la sesión del editor. jaso-rc solo escucha dentro del
// equipo, y no ve ni la cookie ni la contraseña: recibe su propio token.
func (a *App) control() http.Handler {
	proxy := &httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(a.deps.Config.ControlURL)
			p.Out.Header.Del("Cookie")
			p.Out.Header.Set("Accept-Language", "es")
			if idioma.Ingles(p.In) {
				p.Out.Header.Set("Accept-Language", "en")
			}
			p.Out.Header.Set("Authorization", "Bearer "+a.deps.Config.ControlToken)
		},
		ModifyResponse: func(r *http.Response) error {
			if r.StatusCode == http.StatusUnauthorized {
				return errors.New("jaso-rc no acepta el token de este panel")
			}
			r.Header.Del("Set-Cookie")
			r.Header.Set("X-Frame-Options", "SAMEORIGIN")
			r.Header.Set("X-Content-Type-Options", "nosniff")
			r.Header.Set("Referrer-Policy", "same-origin")
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			a.deps.Log.Error("interfaz de jaso-rc", "error", err)
			aviso(w, http.StatusBadGateway, "El control de los equipos no responde. Prueba otra vez dentro de unos segundos.")
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !a.conSesion(r) {
			aviso(w, http.StatusUnauthorized, "La sesión ha caducado. Cierra Regidor y vuelve a abrirlo.")
			return
		}
		proxy.ServeHTTP(w, r)
	})
}

// aviso es una página mínima: se ve dentro del marco de la interfaz.
func aviso(w http.ResponseWriter, codigo int, texto string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	w.WriteHeader(codigo)
	lengua := "es"
	if idioma.En(w) {
		lengua = "en"
	}
	_, _ = io.WriteString(w, `<!doctype html><html lang="`+lengua+`"><meta charset="utf-8"><body style="background:#14161a;color:#e6e8ec;font:16px system-ui;padding:2rem">`+idioma.Para(w, texto)+`</body></html>`)
}
