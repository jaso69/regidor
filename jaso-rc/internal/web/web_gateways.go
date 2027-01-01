package web

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"jaso-rc/internal/config"
	"jaso-rc/internal/drivers/dali"

	"regidor-idioma"
)

// gatewayView es la representación de una pasarela para las plantillas.
type gatewayView struct {
	ID     string
	Driver string
	Host   string
	Port   int
}

func toGatewayView(g config.Gateway) gatewayView {
	return gatewayView{ID: g.ID, Driver: g.Driver, Host: g.Network.Host, Port: g.Network.Port}
}

// gatewaysPage lista las pasarelas configuradas.
func (s *Server) gatewaysPage(w http.ResponseWriter, _ *http.Request) {
	gws := s.reg.Gateways()
	views := make([]gatewayView, 0, len(gws))
	for _, g := range gws {
		views = append(views, toGatewayView(g))
	}
	s.render(w, "gateways.html", map[string]any{
		"Title": "Pasarelas", "Nav": "gateways", "Gateways": views,
	})
}

// newGatewayPage muestra el formulario de alta vacío.
func (s *Server) newGatewayPage(w http.ResponseWriter, _ *http.Request) {
	form := config.Gateway{Network: config.Network{TimeoutMS: 2000}}
	s.renderGatewayForm(w, form, true, "")
}

// editGatewayPage muestra el formulario relleno con una pasarela existente.
func (s *Server) editGatewayPage(w http.ResponseWriter, r *http.Request) {
	g, ok := s.findGateway(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	s.renderGatewayForm(w, g, false, "")
}

// createGateway procesa el alta de una pasarela nueva.
func (s *Server) createGateway(w http.ResponseWriter, r *http.Request) {
	form, err := parseGatewayForm(r)
	if err != nil {
		s.renderGatewayForm(w, form, true, err.Error())
		return
	}
	if _, exists := s.findGateway(form.ID); exists {
		s.renderGatewayForm(w, form, true, "ya existe una pasarela con id "+form.ID)
		return
	}
	next := append(s.reg.Gateways(), form)
	if err := s.applyGateways(r, next); err != nil {
		s.renderGatewayForm(w, form, true, err.Error())
		return
	}
	http.Redirect(w, r, "/ui/gateways", http.StatusSeeOther)
}

// updateGateway procesa la edición de una pasarela existente (el id no cambia).
func (s *Server) updateGateway(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	form, err := parseGatewayForm(r)
	if err != nil {
		s.renderGatewayForm(w, form, false, err.Error())
		return
	}
	form.ID = id
	next := s.reg.Gateways()
	found := false
	for i := range next {
		if next[i].ID == id {
			next[i] = form
			found = true
			break
		}
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	if err := s.applyGateways(r, next); err != nil {
		s.renderGatewayForm(w, form, false, err.Error())
		return
	}
	http.Redirect(w, r, "/ui/gateways", http.StatusSeeOther)
}

// deleteGateway elimina una pasarela (falla si alguna carga la usa) y recarga.
func (s *Server) deleteGateway(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	current := s.reg.Gateways()
	next := make([]config.Gateway, 0, len(current))
	for _, g := range current {
		if g.ID != id {
			next = append(next, g)
		}
	}
	if len(next) == len(current) {
		http.NotFound(w, r)
		return
	}
	if err := s.applyGateways(r, next); err != nil {
		// Típicamente: una carga DALI aún referencia esta pasarela.
		http.Error(w, idioma.Para(w, err.Error()), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/ui/gateways", http.StatusSeeOther)
}

// applyGateways persiste y recarga con un timeout acotado.
func (s *Server) applyGateways(r *http.Request, gws []config.Gateway) error {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := s.reg.ApplyGateways(ctx, gws); err != nil {
		s.log.Warn("guardado de pasarelas fallido", "error", err)
		return err
	}
	s.log.Info("pasarelas actualizadas", "pasarelas", len(gws))
	return nil
}

func (s *Server) renderGatewayForm(w http.ResponseWriter, form config.Gateway, isNew bool, errMsg string) {
	action := "/ui/gateways"
	if !isNew {
		action = "/ui/gateways/" + form.ID
	}
	s.render(w, "gateway_form.html", map[string]any{
		"Title": "Pasarela", "Nav": "gateways",
		"Form": form, "IsNew": isNew, "Action": action, "Error": errMsg,
		"Drivers": sortedGatewayDrivers(),
	})
}

func (s *Server) findGateway(id string) (config.Gateway, bool) {
	for _, g := range s.reg.Gateways() {
		if g.ID == id {
			return g, true
		}
	}
	return config.Gateway{}, false
}

// parseGatewayForm construye un config.Gateway a partir del formulario enviado.
func parseGatewayForm(r *http.Request) (config.Gateway, error) {
	if err := r.ParseForm(); err != nil {
		return config.Gateway{}, err
	}
	g := config.Gateway{
		ID:     strings.TrimSpace(r.FormValue("id")),
		Driver: strings.TrimSpace(r.FormValue("driver")),
		Network: config.Network{
			Host: strings.TrimSpace(r.FormValue("host")),
		},
	}
	if p := strings.TrimSpace(r.FormValue("port")); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil {
			return g, err
		}
		g.Network.Port = n
	}
	if t := strings.TrimSpace(r.FormValue("timeout_ms")); t != "" {
		n, err := strconv.Atoi(t)
		if err != nil {
			return g, err
		}
		g.Network.TimeoutMS = n
	}
	return g, nil
}

// sortedGatewayDrivers lista los drivers de pasarela registrados (p. ej. DALI).
func sortedGatewayDrivers() []string {
	names := dali.Names()
	sort.Strings(names)
	return names
}
