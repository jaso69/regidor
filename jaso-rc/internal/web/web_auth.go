package web

import (
	"net/http"
	"strconv"
	"time"

	"jaso-rc/internal/httpsec"
)

// loginPage muestra el formulario. Si ya hay sesión (o la UI no pide contraseña),
// no tiene sentido enseñarlo: se va directo al destino.
func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	next := httpsec.SafeNext(r.URL.Query().Get("next"))
	if s.auth.LoggedIn(r) {
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	s.renderLogin(w, next, "")
}

// login comprueba la contraseña. Los mensajes de error no distinguen entre
// contraseña incorrecta y cuenta frenada más de lo imprescindible: se dice cuánto
// hay que esperar (el atacante ya lo nota) pero nunca si la contraseña iba bien.
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.renderLogin(w, "/ui/devices", "Formulario no válido.")
		return
	}
	next := httpsec.SafeNext(r.FormValue("next"))

	ok, retryAfter := s.auth.Login(w, r, r.FormValue("password"))
	if ok {
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	msg := "Contraseña incorrecta."
	if retryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds())+1))
		msg = "Demasiados intentos. Prueba de nuevo en " + humanDuration(retryAfter) + "."
	}
	w.WriteHeader(http.StatusUnauthorized)
	s.renderLogin(w, next, msg)
}

// logout cierra la sesión y devuelve al formulario.
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	s.auth.Logout(w, r)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// renderLogin pinta la página de entrada. No usa el layout: no hay navegación que
// mostrar a quien todavía no ha entrado.
func (s *Server) renderLogin(w http.ResponseWriter, next, errMsg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	data := map[string]any{"Next": next, "Error": errMsg}
	if err := s.de(w).loginTpl.ExecuteTemplate(w, "login", data); err != nil {
		s.log.Error("render login", "error", err)
	}
}

// humanDuration redondea una espera a segundos o minutos, para el mensaje de error.
func humanDuration(d time.Duration) string {
	if d < time.Minute {
		return strconv.Itoa(int(d.Seconds())+1) + " s"
	}
	return strconv.Itoa(int(d.Minutes())+1) + " min"
}
