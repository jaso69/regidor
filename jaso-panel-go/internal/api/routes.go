package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"jaso-panel/internal/auth"
	"jaso-panel/internal/jasorc"
	"jaso-panel/internal/layout"
	"jaso-panel/internal/layouts"
	"jaso-panel/internal/servers"
	"jaso-panel/internal/store"
)

// --- sesión del editor ---

type cuerpoLogin struct {
	Password string `json:"password"`
}

func (a *App) login(w http.ResponseWriter, r *http.Request) {
	ip := ipDelCliente(r)

	// Insistir durante el bloqueo también penaliza: si no, un atacante espaciaría los
	// intentos justo por encima del bloqueo mínimo y nunca escalaría.
	if espera := a.throttle.RetryAfter(ip, time.Now()); espera > 0 {
		a.demasiadosIntentos(w, a.throttle.Fail(ip, time.Now()))
		return
	}

	var cuerpo cuerpoLogin
	if err := leerJSON(r, &cuerpo); err != nil || strings.TrimSpace(cuerpo.Password) == "" {
		escribirError(w, http.StatusBadRequest, "falta la contraseña")
		return
	}

	hash, hay, err := a.deps.Store.Setting(store.AdminPasswordHash)
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	if !hay {
		// Al revés que jaso-rc con su UI: aquí no hay nada que configurar desde dentro, así
		// que fallar cerrado no deja a nadie fuera de forma irrecuperable.
		escribirError(w, http.StatusConflict,
			"no hay contraseña de administrador. Ejecuta: jaso-panel -gen-password")
		return
	}

	if !auth.VerifyPassword(cuerpo.Password, hash) {
		espera := a.throttle.Fail(ip, time.Now())
		a.deps.Log.Warn("login fallido", "ip", ip)
		if espera > 0 {
			a.demasiadosIntentos(w, espera)
			return
		}
		escribirError(w, http.StatusUnauthorized, "contraseña incorrecta")
		return
	}

	a.throttle.Succeed(ip)
	if !a.abrirSesion(w) {
		return
	}
	a.deps.Log.Info("login correcto", "ip", ip)
	escribirJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// abrirSesion crea la sesión del editor y deja su cookie. Si falla, ya ha respondido.
func (a *App) abrirSesion(w http.ResponseWriter) bool {
	if _, err := auth.PurgeExpiredSessions(a.deps.Store.DB(), time.Now()); err != nil {
		a.errorInterno(w, err)
		return false
	}

	id, err := auth.CreateSession(a.deps.Store.DB(), a.deps.Config.SessionTTL, time.Now())
	if err != nil {
		a.errorInterno(w, err)
		return false
	}

	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookie,
		Value:    id,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   a.deps.Config.SecureCookies,
		MaxAge:   int(a.deps.Config.SessionTTL / time.Second),
	})
	return true
}

func (a *App) demasiadosIntentos(w http.ResponseWriter, espera time.Duration) {
	segundos := int(math.Ceil(espera.Seconds()))
	w.Header().Set("Retry-After", strconv.Itoa(segundos))
	escribirError(w, http.StatusTooManyRequests,
		fmt.Sprintf("demasiados intentos, espera %d s", segundos))
}

func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	if galleta, err := r.Cookie(auth.SessionCookie); err == nil && galleta.Value != "" {
		_ = auth.DestroySession(a.deps.Store.DB(), galleta.Value)
	}
	// Los mismos atributos que la cookie de sesión: el servidor original también los
	// manda al borrarla, y el banco de paridad compara las cabeceras.
	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookie,
		Value:    "",
		Path:     "/",
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
	escribirJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *App) sesionActual(w http.ResponseWriter, _ *http.Request) {
	escribirJSON(w, http.StatusOK, map[string]any{"authenticated": true})
}

// --- servidores (administración) ---

func (a *App) listarServidores(w http.ResponseWriter, _ *http.Request) {
	lista, err := a.deps.Servers.List()
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{"servers": lista})
}

type cuerpoServidor struct {
	Name     string `json:"name"`
	BaseURL  string `json:"baseUrl"`
	Token    string `json:"token"`
	CACert   string `json:"caCert"`
	Insecure bool   `json:"insecure"`
}

func (a *App) crearServidor(w http.ResponseWriter, r *http.Request) {
	var cuerpo cuerpoServidor
	if err := leerJSON(r, &cuerpo); err != nil ||
		strings.TrimSpace(cuerpo.Name) == "" ||
		strings.TrimSpace(cuerpo.BaseURL) == "" ||
		cuerpo.Token == "" {
		escribirError(w, http.StatusBadRequest, "nombre, baseUrl y token son obligatorios")
		return
	}
	if !esURLHTTP(cuerpo.BaseURL) {
		escribirError(w, http.StatusBadRequest, "baseUrl: la URL debe ser http:// o https://")
		return
	}

	vista, err := a.deps.Servers.Create(servers.CreateInput{
		Name:     cuerpo.Name,
		BaseURL:  cuerpo.BaseURL,
		Token:    cuerpo.Token,
		CACert:   cuerpo.CACert,
		Insecure: cuerpo.Insecure,
	}, a.ahora())
	if err != nil {
		if esConflictoUnico(err) {
			escribirError(w, http.StatusConflict, "ya existe un servidor con ese nombre")
			return
		}
		a.errorInterno(w, err)
		return
	}

	// Se sondea la capacidad del token al darla de alta: un token `readonly` no ejecuta
	// comandos, y el runtime debe saberlo antes de pintar botones que fallarían con un 403.
	a.sondearCapacidad(r, vista.ID)

	if actualizada, existe, err := a.deps.Servers.Get(vista.ID); err == nil && existe {
		vista = actualizada
	}
	escribirJSON(w, http.StatusCreated, vista)
}

func (a *App) sondearCapacidad(r *http.Request, serverID string) {
	ctx := r.Context()

	equipos, err := a.deps.Registry.Devices(ctx, serverID, false)
	if err != nil || len(equipos) == 0 {
		// Instalación vacía o servidor caído: la capacidad se sabrá al primer 403 real.
		return
	}
	cliente, err := a.deps.Registry.Client(serverID)
	if err != nil {
		return
	}
	capacidad, err := cliente.ProbeTokenCapability(ctx, equipos[0].ID)
	if err != nil {
		return
	}
	if err := a.deps.Servers.SetCapability(serverID, capacidad); err != nil {
		a.deps.Log.Warn("no se pudo guardar la capacidad del token", "serverId", serverID, "err", err)
	}
}

func (a *App) verServidor(w http.ResponseWriter, r *http.Request) {
	vista, existe, err := a.deps.Servers.Get(r.PathValue("id"))
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	if !existe {
		escribirError(w, http.StatusNotFound, "servidor no encontrado")
		return
	}
	escribirJSON(w, http.StatusOK, vista)
}

// listaEquiposDeServidor sirve la caché (o la refresca con ?refresh=1). Es lo que el editor
// usa para rellenar el alta guiada y lo que el integrador pulsa tras cambiar jaso-rc.
func (a *App) listaEquiposDeServidor(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	if _, existe, err := a.deps.Servers.Get(id); err != nil {
		a.errorInterno(w, err)
		return
	} else if !existe {
		escribirError(w, http.StatusNotFound, "servidor no encontrado")
		return
	}

	forzar := r.URL.Query().Get("refresh") == "1"
	equipos, err := a.deps.Registry.Devices(r.Context(), id, forzar)
	if err != nil {
		a.errorDeJasoRc(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{"devices": equipos})
}

// diagnostico existe por una razón concreta: un 403 puede ser «tu IP no está en
// allow_cidrs» o «tu token es de solo lectura», y un 401 puede parecer un servidor caído.
// Sin esta pantalla, el integrador persigue el fallo equivocado.
func (a *App) diagnostico(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	vista, existe, err := a.deps.Servers.Get(id)
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	if !existe {
		escribirError(w, http.StatusNotFound, "servidor no encontrado")
		return
	}

	salida := map[string]any{
		"baseUrl": vista.BaseURL,
		"tls": map[string]any{
			"https":               strings.HasPrefix(vista.BaseURL, "https:"),
			"certificateVerified": !vista.Insecure,
			"customCa":            vista.HasCACert,
		},
	}

	cliente, err := a.deps.Registry.Client(id)
	if err != nil {
		salida["health"] = descripcionDe(err)
		salida["devices"] = descripcionDe(err)
		salida["capability"] = string(jasorc.CapabilityUnknown)
		escribirJSON(w, http.StatusOK, salida)
		return
	}

	// El diagnóstico informa de lo que acaba de comprobar, nunca de lo que recuerda.
	if _, err := cliente.Health(r.Context()); err != nil {
		salida["health"] = descripcionDe(err)
	} else {
		salida["health"] = map[string]any{"ok": true}
	}

	equipos, err := a.deps.Registry.Devices(r.Context(), id, true)
	if err != nil {
		salida["devices"] = descripcionDe(err)
		salida["capability"] = string(jasorc.CapabilityUnknown)
		escribirJSON(w, http.StatusOK, salida)
		return
	}
	salida["devices"] = map[string]any{"ok": true, "count": len(equipos)}

	// Un token revocado que siguiera marcado `full` haría que el editor ofreciera botones
	// de acción sobre una credencial rota.
	capacidad := jasorc.CapabilityUnknown
	if len(equipos) > 0 {
		if sondeada, err := cliente.ProbeTokenCapability(r.Context(), equipos[0].ID); err == nil {
			capacidad = sondeada
			if err := a.deps.Servers.SetCapability(id, sondeada); err != nil {
				a.deps.Log.Warn("no se pudo guardar la capacidad", "serverId", id, "err", err)
			}
		}
	}
	salida["capability"] = string(capacidad)
	escribirJSON(w, http.StatusOK, salida)
}

// actualizarServidor cambia lo indicado y conserva lo ausente.
func (a *App) actualizarServidor(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	var cuerpo struct {
		Name     *string         `json:"name"`
		BaseURL  *string         `json:"baseUrl"`
		Token    *string         `json:"token"`
		CACert   *opcionalString `json:"caCert"`
		Insecure *bool           `json:"insecure"`
	}
	if err := leerJSON(r, &cuerpo); err != nil {
		escribirError(w, http.StatusBadRequest, "petición inválida")
		return
	}
	if cuerpo.Name != nil && strings.TrimSpace(*cuerpo.Name) == "" {
		escribirError(w, http.StatusBadRequest, "name: no puede estar vacío")
		return
	}
	if cuerpo.BaseURL != nil && !esURLHTTP(*cuerpo.BaseURL) {
		escribirError(w, http.StatusBadRequest, "baseUrl: la URL debe ser http:// o https://")
		return
	}
	if cuerpo.Token != nil && *cuerpo.Token == "" {
		escribirError(w, http.StatusBadRequest, "token: no puede estar vacío")
		return
	}

	entrada := servers.UpdateInput{
		Name: cuerpo.Name, BaseURL: cuerpo.BaseURL, Token: cuerpo.Token, Insecure: cuerpo.Insecure,
	}
	if cuerpo.CACert != nil && cuerpo.CACert.Presente {
		if cuerpo.CACert.Valor == nil {
			vacio := "" // `null` en el original borra la CA
			entrada.CACert = &vacio
		} else {
			entrada.CACert = cuerpo.CACert.Valor
		}
	}

	vista, existe, err := a.deps.Servers.Update(id, entrada, a.ahora())
	if err != nil {
		if esConflictoUnico(err) {
			escribirError(w, http.StatusConflict, "ya existe un servidor con ese nombre")
			return
		}
		a.errorInterno(w, err)
		return
	}
	if !existe {
		escribirError(w, http.StatusNotFound, "servidor no encontrado")
		return
	}

	// La URL, el token o el TLS pueden haber cambiado: el cliente cacheado ya no sirve.
	a.deps.Registry.Invalidate(id)
	a.sondearCapacidad(r, id)
	if actualizada, _, err := a.deps.Servers.Get(id); err == nil {
		vista = actualizada
	}
	escribirJSON(w, http.StatusOK, vista)
}

// opcionalString distingue «el campo no viene» de «el campo viene con null».
type opcionalString struct {
	Presente bool
	Valor    *string
}

func (o *opcionalString) UnmarshalJSON(datos []byte) error {
	o.Presente = true
	if string(datos) == "null" {
		o.Valor = nil
		return nil
	}
	var texto string
	if err := json.Unmarshal(datos, &texto); err != nil {
		return err
	}
	o.Valor = &texto
	return nil
}

func esURLHTTP(raw string) bool {
	recortada := strings.TrimSpace(raw)
	return strings.HasPrefix(recortada, "http://") || strings.HasPrefix(recortada, "https://")
}

func (a *App) errorDeJasoRc(w http.ResponseWriter, err error) {
	var fallo *jasorc.Error
	if errors.As(err, &fallo) {
		cuerpo := map[string]any{
			"error":   fallo.Error(),
			"kind":    string(fallo.Kind),
			"message": fallo.Error(),
		}
		if fallo.Detail != "" {
			cuerpo["detail"] = fallo.Detail
		}
		escribirJSON(w, http.StatusBadGateway, cuerpo)
		return
	}
	a.errorInterno(w, err)
}

func descripcionDe(err error) map[string]any {
	var fallo *jasorc.Error
	if errors.As(err, &fallo) {
		cuerpo := map[string]any{"ok": false, "kind": string(fallo.Kind), "message": fallo.Error()}
		if fallo.Detail != "" {
			cuerpo["detail"] = fallo.Detail
		}
		return cuerpo
	}
	return map[string]any{"ok": false, "kind": "server_error", "message": err.Error()}
}

func (a *App) borrarServidor(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	borrado, err := a.deps.Servers.Delete(id)
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	if !borrado {
		escribirError(w, http.StatusNotFound, "servidor no encontrado")
		return
	}
	// El cliente cacheado sigue hablando con el token viejo si no se invalida.
	a.deps.Registry.Invalidate(id)
	w.WriteHeader(http.StatusNoContent)
}

// --- layouts (administración) ---

func (a *App) listarLayouts(w http.ResponseWriter, _ *http.Request) {
	lista, err := a.deps.Layouts.List()
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	// La lista son metadatos: el documento no se manda hasta que se pide uno concreto.
	metas := make([]map[string]any, 0, len(lista))
	for _, v := range lista {
		metas = append(metas, map[string]any{
			"id": v.ID, "name": v.Name, "createdAt": v.CreatedAt, "updatedAt": v.UpdatedAt,
		})
	}
	escribirJSON(w, http.StatusOK, map[string]any{"layouts": metas})
}

func (a *App) crearLayout(w http.ResponseWriter, r *http.Request) {
	documento, err := leerDocumento(w, r)
	if err != nil {
		escribirError(w, http.StatusBadRequest, err.Error())
		return
	}

	vista, err := a.deps.Layouts.Create(documento, a.ahora())
	if err != nil {
		if esConflictoUnico(err) {
			escribirError(w, http.StatusConflict, "ya existe un layout con ese nombre")
			return
		}
		a.errorInterno(w, err)
		return
	}
	escribirJSON(w, http.StatusCreated, vista)
}

func (a *App) verLayout(w http.ResponseWriter, r *http.Request) {
	vista, existe, err := a.deps.Layouts.Get(r.PathValue("id"))
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	if !existe {
		escribirError(w, http.StatusNotFound, "layout no encontrado")
		return
	}
	escribirJSON(w, http.StatusOK, vista)
}

func (a *App) actualizarLayout(w http.ResponseWriter, r *http.Request) {
	documento, err := leerDocumento(w, r)
	if err != nil {
		escribirError(w, http.StatusBadRequest, err.Error())
		return
	}

	vista, existe, err := a.deps.Layouts.Update(r.PathValue("id"), documento, a.ahora())
	if err != nil {
		if esConflictoUnico(err) {
			escribirError(w, http.StatusConflict, "ya existe un layout con ese nombre")
			return
		}
		a.errorInterno(w, err)
		return
	}
	if !existe {
		escribirError(w, http.StatusNotFound, "layout no encontrado")
		return
	}
	escribirJSON(w, http.StatusOK, vista)
}

func (a *App) borrarLayout(w http.ResponseWriter, r *http.Request) {
	borrado, err := a.deps.Layouts.Delete(r.PathValue("id"))
	if err != nil {
		// La clave foránea es RESTRICT: borrar el layout de una tablet colgada en la pared
		// la dejaría inservible sin que nadie se entere hasta la mañana siguiente.
		if esViolacionDeClaveForanea(err) {
			escribirError(w, http.StatusConflict, "hay paneles usando este layout")
			return
		}
		a.errorInterno(w, err)
		return
	}
	if !borrado {
		escribirError(w, http.StatusNotFound, "layout no encontrado")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) validarLayout(w http.ResponseWriter, r *http.Request) {
	documento, existe, err := a.deps.Layouts.Doc(r.PathValue("id"))
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	if !existe {
		escribirError(w, http.StatusNotFound, "layout no encontrado")
		return
	}

	validacion := layouts.Validar(r.Context(), documento, a.deps.Registry, a.deps.Servers)
	escribirJSON(w, http.StatusOK, validacion)
}

func leerDocumento(w http.ResponseWriter, r *http.Request) (layout.Layout, error) {
	crudo, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
	if err != nil {
		return layout.Layout{}, errors.New("no se pudo leer el cuerpo")
	}
	return layout.Parse(crudo)
}

// --- paneles (administración) ---

func (a *App) listarPaneles(w http.ResponseWriter, _ *http.Request) {
	lista, err := a.deps.Panels.List()
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{"panels": lista})
}

type cuerpoPanel struct {
	Name     string `json:"name"`
	LayoutID string `json:"layoutId"`
}

func (a *App) crearPanel(w http.ResponseWriter, r *http.Request) {
	var cuerpo cuerpoPanel
	if err := leerJSON(r, &cuerpo); err != nil ||
		strings.TrimSpace(cuerpo.Name) == "" || strings.TrimSpace(cuerpo.LayoutID) == "" {
		escribirError(w, http.StatusBadRequest, "nombre y layoutId obligatorios")
		return
	}

	if _, existe, err := a.deps.Layouts.Get(cuerpo.LayoutID); err != nil {
		a.errorInterno(w, err)
		return
	} else if !existe {
		escribirError(w, http.StatusBadRequest, "ese layout no existe")
		return
	}

	vista, err := a.deps.Panels.Create(cuerpo.Name, cuerpo.LayoutID, a.ahora())
	if err != nil {
		if esConflictoUnico(err) {
			escribirError(w, http.StatusConflict, "ya existe un panel con ese nombre")
			return
		}
		a.errorInterno(w, err)
		return
	}
	escribirJSON(w, http.StatusCreated, vista)
}

func (a *App) cambiarLayoutDePanel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	var cuerpo cuerpoPanel
	if err := leerJSON(r, &cuerpo); err != nil || strings.TrimSpace(cuerpo.LayoutID) == "" {
		escribirError(w, http.StatusBadRequest, "layoutId obligatorio")
		return
	}
	if _, existe, err := a.deps.Layouts.Get(cuerpo.LayoutID); err != nil {
		a.errorInterno(w, err)
		return
	} else if !existe {
		escribirError(w, http.StatusBadRequest, "ese layout no existe")
		return
	}

	cambiado, err := a.deps.Panels.SetLayout(id, cuerpo.LayoutID)
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	if !cambiado {
		escribirError(w, http.StatusNotFound, "panel no encontrado")
		return
	}
	vista, _, err := a.deps.Panels.Get(id)
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, vista)
}

func (a *App) borrarPanel(w http.ResponseWriter, r *http.Request) {
	borrado, err := a.deps.Panels.Delete(r.PathValue("id"))
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	if !borrado {
		escribirError(w, http.StatusNotFound, "panel no encontrado")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// El código se muestra UNA SOLA VEZ en el editor, como el token de `jaso-rc -gen-token`.
// Vive diez minutos y solo sirve una vez.
func (a *App) codigoDeEmparejamiento(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	if _, existe, err := a.deps.Panels.Get(id); err != nil {
		a.errorInterno(w, err)
		return
	} else if !existe {
		escribirError(w, http.StatusNotFound, "panel no encontrado")
		return
	}

	if _, err := a.deps.Panels.PurgeExpiredCodes(a.ahora()); err != nil {
		a.errorInterno(w, err)
		return
	}
	codigo, err := a.deps.Panels.CreatePairingCode(id, a.ahora())
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, codigo)
}

// La tablet arrancada de la pared deja de valer, y las demás siguen funcionando.
func (a *App) revocarPanel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	revocado, err := a.deps.Panels.Revoke(id)
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	if !revocado {
		escribirError(w, http.StatusNotFound, "panel no encontrado")
		return
	}
	vista, _, err := a.deps.Panels.Get(id)
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, vista)
}

// --- utilidades ---

func failureDe(err error) jasorc.Failure {
	var fallo *jasorc.Error
	if errors.As(err, &fallo) {
		return fallo.Failure()
	}
	return jasorc.Failure{
		Kind:      jasorc.KindServerError,
		Message:   err.Error(),
		Retryable: false,
	}
}

func esConflictoUnico(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

func esViolacionDeClaveForanea(err error) bool {
	return err != nil && strings.Contains(err.Error(), "FOREIGN KEY constraint failed")
}

// ipDelCliente devuelve la IP real. No se confía en X-Forwarded-For: el freno del login se
// apoya en ella, y con un proxy no confiable cualquiera podría falsearla y esquivar el
// bloqueo (misma decisión que el `trustProxy: false` del original).
func ipDelCliente(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
