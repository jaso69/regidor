package web

import (
	"net/http"
	"sort"

	"jaso-rc/internal/catalog"
	"jaso-rc/internal/controls"
	"jaso-rc/internal/drivers"
)

// genericCategory es el valor especial de la lista de tipos que salta el
// catálogo guiado y deja elegir el driver a mano (modo genérico).
const genericCategory = "__generico__"

// catalogBrands responde al cambio de "Tipo de equipo". Devuelve el selector de
// marca para la categoría elegida (o, en modo genérico, restablece el selector
// de driver manual) y, vía swaps out-of-band, limpia los pasos posteriores.
func (s *Server) catalogBrands(w http.ResponseWriter, r *http.Request) {
	cat := r.URL.Query().Get("category")
	if cat == "" || cat == genericCategory {
		// Modo genérico: el driver se elige a mano en el selector principal, que
		// siempre está presente y editable; aquí solo limpiamos marca/modelo.
		s.partial(w, "cat-brands", map[string]any{"Generic": true})
		return
	}
	s.partial(w, "cat-brands", map[string]any{
		"Generic": false,
		"Brands":  s.cat.Brands(cat),
	})
}

// catalogModels responde al cambio de "Marca": devuelve el selector de modelos
// de esa marca y restablece el paso de driver a la espera de un modelo.
func (s *Server) catalogModels(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	s.partial(w, "cat-models", map[string]any{
		"Models": s.cat.Models(q.Get("category"), q.Get("brand")),
	})
}

// catalogApply responde al cambio de "Modelo": fija el driver deducido y
// prerellena, vía swaps out-of-band, puerto, transporte, comandos y el catálogo
// de comandos del driver.
func (s *Server) catalogApply(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	m, ok := s.cat.Model(q.Get("category"), q.Get("brand"), q.Get("model"))
	if !ok {
		// Modelo sin elegir (opción vacía): vuelve al estado "elige un modelo".
		s.partial(w, "cat-model-cleared", nil)
		return
	}
	net := m.DeviceDefaults()
	propios := map[string]string{}
	for n, v := range m.Defaults.Commands {
		if !controls.Internal(n) {
			propios[n] = v
		}
	}
	// Los de los elementos no: se eligen en la cuadrícula.
	elegidos, propios := separarElementos(m.Driver, propios, nil)
	if len(elegidos.marcados) == 0 {
		elegidos = deInicio(m.Driver)
	}
	// Los comandos del producto entran ya puestos, menos las consultas y los restablecer.
	// Con los chips se añaden otros (también los que publique el driver). El driver deducido se fija en el selector principal
	// (driver-select) vía swap out-of-band, para que sus campos (red/serie/DALI) se
	// ajusten como si el usuario lo hubiera elegido a mano.
	s.partial(w, "cat-apply", map[string]any{
		"Driver":         m.Driver,
		"ModelLabel":     m.Label,
		"DriverOptions":  driverOptions(len(s.reg.Gateways()) > 0),
		"DriverSelected": m.Driver,
		"DriverOOB":      true,
		"Port":           net.Port,
		"Transport":      net.Transport,
		"Persistent":     net.Persistent,
		"CommandsText":   commandsToText(propios),
		"CatalogData":    catalogData(m.Driver, modelChips(m), elegidos),
	})
}

// modelChips reúne los comandos seleccionables (chips) para un modelo: primero
// los específicos del producto (definidos en el catálogo), y luego los del
// catálogo genérico del driver que no estén ya presentes. Los valores se escapan
// igual que en el textarea para que \r \n \t sobrevivan al viaje ida y vuelta.
func modelChips(m catalog.Model) []drivers.CommandSpec {
	seen := make(map[string]bool, len(m.Defaults.Commands))
	names := make([]string, 0, len(m.Defaults.Commands))
	for n := range m.Defaults.Commands {
		names = append(names, n)
	}
	sort.Strings(names)

	specs := make([]drivers.CommandSpec, 0, len(names))
	for _, n := range names {
		specs = append(specs, drivers.CommandSpec{Name: n, Value: escape(m.Defaults.Commands[n])})
		seen[n] = true
	}
	for _, sp := range drivers.Catalog(m.Driver) {
		if !seen[sp.Name] {
			sp.Value = escape(sp.Value)
			specs = append(specs, sp)
			seen[sp.Name] = true
		}
	}
	return specs
}
