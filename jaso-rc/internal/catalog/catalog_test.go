package catalog

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

const sample = `
categories:
  - id: proyector
    label: Proyector
    brands:
      - id: nec
        label: NEC
        models:
          - id: np-pa653u
            label: NP-PA653U
            driver: pjlink
            defaults:
              port: 4352
              commands:
                power_on: "POWR 1"
`

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "catalog.yaml")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadAndLookup(t *testing.T) {
	s, err := Load(writeTemp(t, sample))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := s.Categories(); len(got) != 1 || got[0].ID != "proyector" {
		t.Fatalf("Categories inesperadas: %+v", got)
	}
	if got := s.Brands("proyector"); len(got) != 1 || got[0].ID != "nec" {
		t.Fatalf("Brands inesperadas: %+v", got)
	}
	if got := s.Models("proyector", "nec"); len(got) != 1 {
		t.Fatalf("Models inesperados: %+v", got)
	}
	m, ok := s.Model("proyector", "nec", "np-pa653u")
	if !ok {
		t.Fatal("Model np-pa653u no encontrado")
	}
	if m.Driver != "pjlink" {
		t.Fatalf("driver = %q, quería pjlink", m.Driver)
	}
	// transport no especificado en el YAML → tcp por defecto.
	if net := m.DeviceDefaults(); net.Transport != "tcp" || net.Port != 4352 {
		t.Fatalf("DeviceDefaults = %+v", net)
	}
}

func TestLookupMisses(t *testing.T) {
	s, _ := Load(writeTemp(t, sample))
	if s.Brands("noexiste") != nil {
		t.Error("Brands de categoría inexistente debería ser nil")
	}
	if _, ok := s.Model("proyector", "nec", "otro"); ok {
		t.Error("Model inexistente debería fallar")
	}
}

func TestLoadMissingFileIsEmpty(t *testing.T) {
	s, err := Load(filepath.Join(t.TempDir(), "no-existe.yaml"))
	if err != nil {
		t.Fatalf("un fichero ausente no debería ser error: %v", err)
	}
	if len(s.Categories()) != 0 {
		t.Fatal("catálogo ausente debería quedar vacío")
	}
}

func TestCategoryCRUD(t *testing.T) {
	s, _ := Load(writeTemp(t, sample))
	// Alta.
	if err := s.SaveCategory("", "audio", "Audio"); err != nil {
		t.Fatalf("SaveCategory alta: %v", err)
	}
	if len(s.Categories()) != 2 {
		t.Fatalf("esperaba 2 categorías, hay %d", len(s.Categories()))
	}
	// Edición (renombra id y label).
	if err := s.SaveCategory("audio", "audio-dsp", "Audio / DSP"); err != nil {
		t.Fatalf("SaveCategory edición: %v", err)
	}
	if _, err := reloadCat(t, s, "audio-dsp"); err != nil {
		t.Fatal(err)
	}
	// Baja.
	if err := s.DeleteCategory("audio-dsp"); err != nil {
		t.Fatalf("DeleteCategory: %v", err)
	}
	if len(s.Categories()) != 1 {
		t.Fatalf("esperaba 1 categoría tras borrar, hay %d", len(s.Categories()))
	}
	// El id duplicado se rechaza y no persiste.
	if err := s.SaveCategory("", "proyector", "Otro"); err == nil {
		t.Fatal("un id de categoría duplicado debería rechazarse")
	}
	if len(s.Categories()) != 1 {
		t.Fatal("un alta rechazada no debe modificar el catálogo")
	}
}

func TestBrandAndModelCRUD(t *testing.T) {
	s, _ := Load(writeTemp(t, sample))
	if err := s.SaveBrand("proyector", "", "epson", "Epson"); err != nil {
		t.Fatalf("SaveBrand: %v", err)
	}
	if len(s.Brands("proyector")) != 2 {
		t.Fatalf("esperaba 2 marcas, hay %d", len(s.Brands("proyector")))
	}
	m := Model{ID: "eb-pu2010w", Label: "EB-PU2010W", Driver: "pjlink",
		Defaults: Defaults{Port: 4352, Transport: "tcp", Commands: map[string]string{"power_on": "POWR 1"}}}
	if err := s.SaveModel("proyector", "epson", "", m); err != nil {
		t.Fatalf("SaveModel alta: %v", err)
	}
	got, ok := s.Model("proyector", "epson", "eb-pu2010w")
	if !ok || got.Driver != "pjlink" || got.Defaults.Commands["power_on"] != "POWR 1" {
		t.Fatalf("modelo mal guardado: %+v (ok=%v)", got, ok)
	}
	// Editar el modelo (cambia driver y comandos).
	m.Driver = "generic-tcp"
	m.Defaults.Commands = map[string]string{"on": "PWR ON\r"}
	if err := s.SaveModel("proyector", "epson", "eb-pu2010w", m); err != nil {
		t.Fatalf("SaveModel edición: %v", err)
	}
	if got, _ := s.Model("proyector", "epson", "eb-pu2010w"); got.Driver != "generic-tcp" {
		t.Fatalf("edición no aplicada: %+v", got)
	}
	// Borrar marca (arrastra sus modelos) y comprobar aislamiento del original.
	if err := s.DeleteBrand("proyector", "epson"); err != nil {
		t.Fatalf("DeleteBrand: %v", err)
	}
	if len(s.Brands("proyector")) != 1 {
		t.Fatalf("esperaba 1 marca tras borrar, hay %d", len(s.Brands("proyector")))
	}
	// El modelo original de NEC no se ha tocado.
	if _, ok := s.Model("proyector", "nec", "np-pa653u"); !ok {
		t.Fatal("el modelo original no debería verse afectado")
	}
}

// reloadCat comprueba que la categoría existe en el catálogo en memoria.
func reloadCat(t *testing.T, s *Store, id string) (Category, error) {
	t.Helper()
	for _, c := range s.Categories() {
		if c.ID == id {
			return c, nil
		}
	}
	return Category{}, fmt.Errorf("categoría %q no encontrada", id)
}

func TestValidateRejectsDuplicatesAndMissingDriver(t *testing.T) {
	cases := map[string]string{
		"categoría duplicada": `
categories:
  - {id: a, label: A}
  - {id: a, label: A2}
`,
		"modelo sin driver": `
categories:
  - id: a
    label: A
    brands:
      - id: b
        label: B
        models:
          - {id: m, label: M}
`,
	}
	for name, yml := range cases {
		if _, err := Load(writeTemp(t, yml)); err == nil {
			t.Errorf("%s: se esperaba error de validación", name)
		}
	}
}
