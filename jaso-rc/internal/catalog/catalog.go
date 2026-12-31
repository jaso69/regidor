// Package catalog gestiona la base de datos de productos: un árbol
// categoría → marca → modelo que asocia cada modelo concreto a un driver y a
// unos valores por defecto (puerto, transporte, comandos). Sirve para que el
// alta de equipos en la UI sea guiada (elige tipo, marca y modelo) en lugar de
// obligar al integrador a conocer el driver y el protocolo.
//
// El catálogo vive en un fichero YAML en disco (configs/catalog.yaml), editable
// en caliente. El Store lo mantiene en memoria protegido con un RWMutex y
// permite guardarlo de forma atómica para la futura administración desde la UI.
package catalog

import (
	"fmt"
	"os"
	"sync"

	"gopkg.in/yaml.v3"

	"jaso-rc/internal/config"
)

// Model es un producto concreto: asocia un modelo comercial a un driver y a
// unos valores por defecto que prerellenan el formulario de alta.
type Model struct {
	ID       string   `yaml:"id"`
	Label    string   `yaml:"label"`
	Driver   string   `yaml:"driver"`
	Defaults Defaults `yaml:"defaults"`
}

// Defaults son los valores que un modelo sugiere al formulario de alta.
type Defaults struct {
	Port      int               `yaml:"port"`
	Transport string            `yaml:"transport"`
	Commands  map[string]string `yaml:"commands"`
	// Persistent marca los productos cuyo protocolo espera una sesión abierta
	// entre comandos en vez de una conexión por comando (p. ej. Biamp Tesira,
	// que saluda con un banner al conectar). Es conocimiento del producto, no
	// del despliegue, así que lo aporta el catálogo y el formulario lo hereda.
	Persistent bool `yaml:"persistent,omitempty"`
}

// Brand es un fabricante dentro de una categoría (NEC, Barco, Novastar…).
type Brand struct {
	ID     string  `yaml:"id"`
	Label  string  `yaml:"label"`
	Models []Model `yaml:"models"`
}

// Category es un tipo de equipo (proyector, monitor, pantalla LED…).
type Category struct {
	ID     string  `yaml:"id"`
	Label  string  `yaml:"label"`
	Brands []Brand `yaml:"brands"`
}

// ModelCount es el total de modelos de la categoría, sumando los de todas sus
// marcas. La UI lo muestra en la cabecera del acordeón para que se vea el peso
// de cada categoría sin desplegarla.
func (c Category) ModelCount() int {
	n := 0
	for _, b := range c.Brands {
		n += len(b.Models)
	}
	return n
}

// file es el envoltorio de nivel superior del YAML.
type file struct {
	Categories []Category `yaml:"categories"`
}

// Store mantiene el catálogo en memoria y sincroniza el acceso concurrente.
type Store struct {
	mu         sync.RWMutex
	saveMu     sync.Mutex
	path       string
	categories []Category
}

// Load lee el catálogo de disco. Si el fichero no existe, arranca con un
// catálogo vacío (el alta seguirá funcionando en modo genérico).
func Load(path string) (*Store, error) {
	s := &Store{path: path}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return nil, fmt.Errorf("leyendo %s: %w", path, err)
	}
	var f file
	if err := yaml.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("parseando %s: %w", path, err)
	}
	if err := validate(f.Categories); err != nil {
		return nil, err
	}
	s.categories = f.Categories
	return s, nil
}

// Categories devuelve una copia de las categorías (con sus marcas y modelos).
func (s *Store) Categories() []Category {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Category, len(s.categories))
	copy(out, s.categories)
	return out
}

// Brands devuelve las marcas de una categoría, o nil si no existe.
func (s *Store) Brands(catID string) []Brand {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if c := findCategory(s.categories, catID); c != nil {
		return c.Brands
	}
	return nil
}

// Models devuelve los modelos de una marca dentro de una categoría.
func (s *Store) Models(catID, brandID string) []Model {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if c := findCategory(s.categories, catID); c != nil {
		if b := findBrand(c.Brands, brandID); b != nil {
			return b.Models
		}
	}
	return nil
}

// Model localiza un modelo concreto por su ruta categoría/marca/modelo.
func (s *Store) Model(catID, brandID, modelID string) (Model, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if c := findCategory(s.categories, catID); c != nil {
		if b := findBrand(c.Brands, brandID); b != nil {
			for _, m := range b.Models {
				if m.ID == modelID {
					return m, true
				}
			}
		}
	}
	return Model{}, false
}

// Save valida y persiste el catálogo de forma atómica, actualizando la copia en
// memoria. Preparado para la administración del catálogo desde la UI.
func (s *Store) Save(cats []Category) error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	return s.save(cats)
}

// save es la implementación de Save; asume que saveMu ya está tomado. Las
// operaciones de mutación (SaveCategory, DeleteBrand…) la reutilizan tras
// preparar el árbol completo, para no soltar el candado entre leer y escribir.
func (s *Store) save(cats []Category) error {
	if err := validate(cats); err != nil {
		return err
	}
	out, err := yaml.Marshal(file{Categories: cats})
	if err != nil {
		return fmt.Errorf("serializando catálogo: %w", err)
	}
	header := []byte("# Base de datos de productos (tipo → marca → modelo → driver).\n" +
		"# Gestionada por jaso-rc.\n")
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, append(header, out...), 0o644); err != nil {
		return fmt.Errorf("escribiendo %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("renombrando a %s: %w", s.path, err)
	}
	s.mu.Lock()
	s.categories = cats
	s.mu.Unlock()
	return nil
}

// --- Mutaciones para la administración del catálogo desde la UI ---
//
// Todas siguen el mismo patrón: toman saveMu, parten de una copia profunda del
// árbol en memoria (snapshot), la modifican y la persisten con save (validación
// + escritura atómica + swap). Así una operación fallida no deja el árbol en
// memoria a medio modificar. origID vacío = alta; origID != "" = edición (que
// además permite renombrar el id).

// SaveCategory da de alta o edita una categoría. Al editar conserva sus marcas.
func (s *Store) SaveCategory(origID, id, label string) error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	cats := s.snapshot()
	if origID == "" {
		cats = append(cats, Category{ID: id, Label: label})
	} else {
		c := findCategory(cats, origID)
		if c == nil {
			return fmt.Errorf("catálogo: categoría %q no encontrada", origID)
		}
		c.ID, c.Label = id, label
	}
	return s.save(cats)
}

// DeleteCategory elimina una categoría con todas sus marcas y modelos.
func (s *Store) DeleteCategory(id string) error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	cats := s.snapshot()
	out := cats[:0]
	found := false
	for _, c := range cats {
		if c.ID == id {
			found = true
			continue
		}
		out = append(out, c)
	}
	if !found {
		return fmt.Errorf("catálogo: categoría %q no encontrada", id)
	}
	return s.save(out)
}

// SaveBrand da de alta o edita una marca dentro de una categoría. Al editar
// conserva sus modelos.
func (s *Store) SaveBrand(catID, origID, id, label string) error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	cats := s.snapshot()
	c := findCategory(cats, catID)
	if c == nil {
		return fmt.Errorf("catálogo: categoría %q no encontrada", catID)
	}
	if origID == "" {
		c.Brands = append(c.Brands, Brand{ID: id, Label: label})
	} else {
		b := findBrand(c.Brands, origID)
		if b == nil {
			return fmt.Errorf("catálogo: marca %q no encontrada", origID)
		}
		b.ID, b.Label = id, label
	}
	return s.save(cats)
}

// DeleteBrand elimina una marca con todos sus modelos.
func (s *Store) DeleteBrand(catID, id string) error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	cats := s.snapshot()
	c := findCategory(cats, catID)
	if c == nil {
		return fmt.Errorf("catálogo: categoría %q no encontrada", catID)
	}
	out := c.Brands[:0]
	found := false
	for _, b := range c.Brands {
		if b.ID == id {
			found = true
			continue
		}
		out = append(out, b)
	}
	if !found {
		return fmt.Errorf("catálogo: marca %q no encontrada", id)
	}
	c.Brands = out
	return s.save(cats)
}

// SaveModel da de alta o edita un modelo dentro de una marca.
func (s *Store) SaveModel(catID, brandID, origID string, m Model) error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	cats := s.snapshot()
	c := findCategory(cats, catID)
	if c == nil {
		return fmt.Errorf("catálogo: categoría %q no encontrada", catID)
	}
	b := findBrand(c.Brands, brandID)
	if b == nil {
		return fmt.Errorf("catálogo: marca %q no encontrada", brandID)
	}
	if origID == "" {
		b.Models = append(b.Models, m)
	} else {
		found := false
		for i := range b.Models {
			if b.Models[i].ID == origID {
				b.Models[i] = m
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("catálogo: modelo %q no encontrado", origID)
		}
	}
	return s.save(cats)
}

// DeleteModel elimina un modelo concreto.
func (s *Store) DeleteModel(catID, brandID, id string) error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	cats := s.snapshot()
	c := findCategory(cats, catID)
	if c == nil {
		return fmt.Errorf("catálogo: categoría %q no encontrada", catID)
	}
	b := findBrand(c.Brands, brandID)
	if b == nil {
		return fmt.Errorf("catálogo: marca %q no encontrada", brandID)
	}
	out := b.Models[:0]
	found := false
	for _, m := range b.Models {
		if m.ID == id {
			found = true
			continue
		}
		out = append(out, m)
	}
	if !found {
		return fmt.Errorf("catálogo: modelo %q no encontrado", id)
	}
	b.Models = out
	return s.save(cats)
}

// snapshot devuelve una copia profunda del árbol en memoria, segura para
// modificar sin tocar el estado compartido antes de persistir.
func (s *Store) snapshot() []Category {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneCategories(s.categories)
}

func cloneCategories(cats []Category) []Category {
	out := make([]Category, len(cats))
	for i, c := range cats {
		c.Brands = cloneBrands(c.Brands)
		out[i] = c
	}
	return out
}

func cloneBrands(brands []Brand) []Brand {
	out := make([]Brand, len(brands))
	for i, b := range brands {
		b.Models = cloneModels(b.Models)
		out[i] = b
	}
	return out
}

func cloneModels(models []Model) []Model {
	out := make([]Model, len(models))
	for i, m := range models {
		if m.Defaults.Commands != nil {
			cmds := make(map[string]string, len(m.Defaults.Commands))
			for k, v := range m.Defaults.Commands {
				cmds[k] = v
			}
			m.Defaults.Commands = cmds
		}
		out[i] = m
	}
	return out
}

func findCategory(cats []Category, id string) *Category {
	for i := range cats {
		if cats[i].ID == id {
			return &cats[i]
		}
	}
	return nil
}

func findBrand(brands []Brand, id string) *Brand {
	for i := range brands {
		if brands[i].ID == id {
			return &brands[i]
		}
	}
	return nil
}

// Validate comprueba un catálogo que viene de fuera (p. ej. una copia de
// seguridad) antes de adoptarlo.
func Validate(cats []Category) error { return validate(cats) }

// validate comprueba la coherencia estructural del catálogo: ids no vacíos y
// únicos en su ámbito, y que cada modelo referencia un driver. No comprueba que
// el driver esté compilado (eso se avisa en la UI) para no acoplar el catálogo
// al registro de drivers.
func validate(cats []Category) error {
	seenCat := map[string]bool{}
	for _, c := range cats {
		if c.ID == "" {
			return fmt.Errorf("catálogo: categoría sin 'id'")
		}
		if seenCat[c.ID] {
			return fmt.Errorf("catálogo: categoría %q duplicada", c.ID)
		}
		seenCat[c.ID] = true
		seenBrand := map[string]bool{}
		for _, b := range c.Brands {
			if b.ID == "" {
				return fmt.Errorf("catálogo: marca sin 'id' en categoría %q", c.ID)
			}
			if seenBrand[b.ID] {
				return fmt.Errorf("catálogo: marca %q duplicada en categoría %q", b.ID, c.ID)
			}
			seenBrand[b.ID] = true
			seenModel := map[string]bool{}
			for _, m := range b.Models {
				switch {
				case m.ID == "":
					return fmt.Errorf("catálogo: modelo sin 'id' en %q/%q", c.ID, b.ID)
				case seenModel[m.ID]:
					return fmt.Errorf("catálogo: modelo %q duplicado en %q/%q", m.ID, c.ID, b.ID)
				case m.Driver == "":
					return fmt.Errorf("catálogo: modelo %q sin 'driver' en %q/%q", m.ID, c.ID, b.ID)
				}
				seenModel[m.ID] = true
			}
		}
	}
	return nil
}

// DeviceDefaults traduce los valores por defecto de un modelo al modelo de
// configuración de equipo, aplicando el transporte tcp si no se especifica.
func (m Model) DeviceDefaults() config.Network {
	n := config.Network{
		Port:       m.Defaults.Port,
		Transport:  m.Defaults.Transport,
		Persistent: m.Defaults.Persistent,
	}
	if n.Transport == "" {
		n.Transport = "tcp"
	}
	return n
}
