package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"jaso-rc/internal/catalog"
)

// Administración del catálogo de productos desde la UI (§7, Fase 2): pantalla
// de gestión del árbol tipo → marca → modelo, con altas/bajas/ediciones que
// persisten en configs/catalog.yaml vía catalog.Store (escritura atómica).
//
// Las mutaciones son formularios POST clásicos que redirigen de vuelta a la
// pantalla (patrón POST-redirect-GET), igual que el CRUD de equipos.

// catalogPage muestra el árbol completo del catálogo con acciones de gestión.
func (s *Server) catalogPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, "catalog.html", map[string]any{
		"Title": "Catálogo", "Nav": "catalog",
		"Categories": s.cat.Categories(),
		"Error":      r.URL.Query().Get("error"),
	})
}

// --- Categorías ---

func (s *Server) newCategoryPage(w http.ResponseWriter, _ *http.Request) {
	s.renderCatalogForm(w, catalogFormData{Kind: "category", Action: "/ui/catalog/category"})
}

func (s *Server) editCategoryPage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("cat")
	c := findCat(s.cat.Categories(), id)
	if c == nil {
		http.NotFound(w, r)
		return
	}
	s.renderCatalogForm(w, catalogFormData{
		Kind: "category", Action: "/ui/catalog/category/" + id,
		OrigID: id, ID: c.ID, Label: c.Label,
	})
}

func (s *Server) saveCategory(w http.ResponseWriter, r *http.Request) {
	id, label := formIDLabel(r)
	origID := r.PathValue("cat") // vacío en alta
	if err := s.cat.SaveCategory(origID, id, label); err != nil {
		s.renderCatalogForm(w, catalogFormData{
			Kind: "category", Action: catActionCategory(origID),
			OrigID: origID, ID: id, Label: label, Error: err.Error(),
		})
		return
	}
	http.Redirect(w, r, "/ui/catalog", http.StatusSeeOther)
}

func (s *Server) deleteCategory(w http.ResponseWriter, r *http.Request) {
	s.redirectCatalog(w, r, s.cat.DeleteCategory(r.PathValue("cat")))
}

// --- Marcas ---

func (s *Server) newBrandPage(w http.ResponseWriter, r *http.Request) {
	cat := r.PathValue("cat")
	s.renderCatalogForm(w, catalogFormData{
		Kind: "brand", Action: "/ui/catalog/category/" + cat + "/brand",
		CatID: cat,
	})
}

func (s *Server) editBrandPage(w http.ResponseWriter, r *http.Request) {
	cat, id := r.PathValue("cat"), r.PathValue("brand")
	b := findBr(s.cat.Brands(cat), id)
	if b == nil {
		http.NotFound(w, r)
		return
	}
	s.renderCatalogForm(w, catalogFormData{
		Kind: "brand", Action: "/ui/catalog/category/" + cat + "/brand/" + id,
		CatID: cat, OrigID: id, ID: b.ID, Label: b.Label,
	})
}

func (s *Server) saveBrand(w http.ResponseWriter, r *http.Request) {
	cat := r.PathValue("cat")
	id, label := formIDLabel(r)
	origID := r.PathValue("brand")
	if err := s.cat.SaveBrand(cat, origID, id, label); err != nil {
		s.renderCatalogForm(w, catalogFormData{
			Kind: "brand", Action: catActionBrand(cat, origID),
			CatID: cat, OrigID: origID, ID: id, Label: label, Error: err.Error(),
		})
		return
	}
	http.Redirect(w, r, "/ui/catalog", http.StatusSeeOther)
}

func (s *Server) deleteBrand(w http.ResponseWriter, r *http.Request) {
	s.redirectCatalog(w, r, s.cat.DeleteBrand(r.PathValue("cat"), r.PathValue("brand")))
}

// --- Modelos ---

func (s *Server) newModelPage(w http.ResponseWriter, r *http.Request) {
	cat, brand := r.PathValue("cat"), r.PathValue("brand")
	s.renderCatalogForm(w, catalogFormData{
		Kind: "model", Action: "/ui/catalog/category/" + cat + "/brand/" + brand + "/model",
		CatID: cat, BrandID: brand, Transport: "tcp",
	})
}

func (s *Server) editModelPage(w http.ResponseWriter, r *http.Request) {
	cat, brand, id := r.PathValue("cat"), r.PathValue("brand"), r.PathValue("model")
	m, ok := s.cat.Model(cat, brand, id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	net := m.DeviceDefaults()
	s.renderCatalogForm(w, catalogFormData{
		Kind: "model", Action: "/ui/catalog/category/" + cat + "/brand/" + brand + "/model/" + id,
		CatID: cat, BrandID: brand, OrigID: id, ID: m.ID, Label: m.Label,
		Driver: m.Driver, Port: net.Port, Transport: net.Transport,
		CommandsText: commandsToText(m.Defaults.Commands),
	})
}

func (s *Server) saveModel(w http.ResponseWriter, r *http.Request) {
	cat, brand := r.PathValue("cat"), r.PathValue("brand")
	origID := r.PathValue("model")
	m, cmdsText, err := parseModelForm(r)
	if err == nil {
		err = s.cat.SaveModel(cat, brand, origID, m)
	}
	if err != nil {
		net := m.DeviceDefaults()
		s.renderCatalogForm(w, catalogFormData{
			Kind: "model", Action: catActionModel(cat, brand, origID),
			CatID: cat, BrandID: brand, OrigID: origID, ID: m.ID, Label: m.Label,
			Driver: m.Driver, Port: net.Port, Transport: net.Transport,
			CommandsText: cmdsText, Error: err.Error(),
		})
		return
	}
	http.Redirect(w, r, "/ui/catalog", http.StatusSeeOther)
}

func (s *Server) deleteModel(w http.ResponseWriter, r *http.Request) {
	err := s.cat.DeleteModel(r.PathValue("cat"), r.PathValue("brand"), r.PathValue("model"))
	s.redirectCatalog(w, r, err)
}

// --- Apoyo ---

// catalogFormData alimenta la plantilla genérica de alta/edición del catálogo.
// Los campos de modelo (Driver, Port…) se ignoran para categoría y marca.
type catalogFormData struct {
	Kind         string // "category" | "brand" | "model"
	Action       string
	CatID        string // contexto para marca/modelo
	BrandID      string // contexto para modelo
	OrigID       string // vacío = alta
	ID           string
	Label        string
	Driver       string
	Port         int
	Transport    string
	CommandsText string
	Error        string
}

func (s *Server) renderCatalogForm(w http.ResponseWriter, d catalogFormData) {
	title := map[string]string{"category": "Categoría", "brand": "Marca", "model": "Modelo"}[d.Kind]
	s.render(w, "catalog_form.html", map[string]any{
		"Title": title, "Nav": "catalog", "Form": d,
		"IsNew": d.OrigID == "", "Drivers": sortedDrivers(),
	})
}

// parseModelForm construye un catalog.Model a partir del formulario de modelo.
func parseModelForm(r *http.Request) (catalog.Model, string, error) {
	if err := r.ParseForm(); err != nil {
		return catalog.Model{}, "", err
	}
	cmdsText := r.FormValue("commands")
	m := catalog.Model{
		ID:     strings.TrimSpace(r.FormValue("id")),
		Label:  strings.TrimSpace(r.FormValue("label")),
		Driver: strings.TrimSpace(r.FormValue("driver")),
		Defaults: catalog.Defaults{
			Transport: strings.TrimSpace(r.FormValue("transport")),
			Commands:  parseCommands(cmdsText),
		},
	}
	if p := strings.TrimSpace(r.FormValue("port")); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil {
			return m, cmdsText, err
		}
		m.Defaults.Port = n
	}
	return m, cmdsText, nil
}

func formIDLabel(r *http.Request) (string, string) {
	return strings.TrimSpace(r.FormValue("id")), strings.TrimSpace(r.FormValue("label"))
}

// redirectCatalog vuelve a la pantalla del catálogo, propagando el error (si lo
// hay) en la query para que se muestre como banner.
func (s *Server) redirectCatalog(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		s.log.Warn("catálogo: operación fallida", "error", err)
		http.Redirect(w, r, "/ui/catalog?error="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/ui/catalog", http.StatusSeeOther)
}

// catAction* reconstruyen el action del formulario tras un error de validación,
// distinguiendo alta (origID vacío) de edición.
func catActionCategory(origID string) string {
	if origID == "" {
		return "/ui/catalog/category"
	}
	return "/ui/catalog/category/" + origID
}

func catActionBrand(cat, origID string) string {
	base := "/ui/catalog/category/" + cat + "/brand"
	if origID == "" {
		return base
	}
	return base + "/" + origID
}

func catActionModel(cat, brand, origID string) string {
	base := "/ui/catalog/category/" + cat + "/brand/" + brand + "/model"
	if origID == "" {
		return base
	}
	return base + "/" + origID
}

func findCat(cats []catalog.Category, id string) *catalog.Category {
	for i := range cats {
		if cats[i].ID == id {
			return &cats[i]
		}
	}
	return nil
}

func findBr(brands []catalog.Brand, id string) *catalog.Brand {
	for i := range brands {
		if brands[i].ID == id {
			return &brands[i]
		}
	}
	return nil
}
