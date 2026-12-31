package catalog

import (
	"testing"

	"jaso-rc/internal/drivers"
	_ "jaso-rc/internal/drivers/camaras"
	_ "jaso-rc/internal/drivers/casambi"
	_ "jaso-rc/internal/drivers/daliluces"
	_ "jaso-rc/internal/drivers/extron"
	_ "jaso-rc/internal/drivers/genericserial"
	_ "jaso-rc/internal/drivers/generictcp"
	_ "jaso-rc/internal/drivers/kramer"
	_ "jaso-rc/internal/drivers/lgsignage"
	_ "jaso-rc/internal/drivers/midasx32"
	_ "jaso-rc/internal/drivers/novastar"
	_ "jaso-rc/internal/drivers/philipssicp"
	_ "jaso-rc/internal/drivers/pjlink"
	_ "jaso-rc/internal/drivers/qsys"
	_ "jaso-rc/internal/drivers/samsungmdc"
	_ "jaso-rc/internal/drivers/tesira"
)

// shippedPath es el catálogo que se distribuye con el programa.
const shippedPath = "../../configs/catalog.yaml"

// TestCatalogoDistribuidoParsea comprueba que el catálogo real sigue siendo YAML
// válido y pasa la validación. Es la red de seguridad al editarlo a mano: un
// modelo sin driver o un id duplicado se detectan aquí y no al arrancar.
func TestCatalogoDistribuidoParsea(t *testing.T) {
	s, err := Load(shippedPath)
	if err != nil {
		t.Fatalf("cargando %s: %v", shippedPath, err)
	}
	if len(s.Categories()) == 0 {
		t.Fatal("el catálogo distribuido no tiene categorías")
	}
}

// TestCadaModeloEsDeSuDriver comprueba lo que de verdad importa: que cada comando que se entrega es uno
// de los que el driver publica (o, en los genéricos, que se puede enviar).
func TestCadaModeloEsDeSuDriver(t *testing.T) {
	s, err := Load(shippedPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range s.Categories() {
		for _, b := range c.Brands {
			for _, m := range b.Models {
				if _, err := drivers.Get(m.Driver); err != nil {
					t.Errorf("%s: %v", m.ID, err)
				}
				conocidos := map[string]string{}
				for _, g := range drivers.Points(m.Driver) {
					for _, p := range g.List() {
						for n, v := range p.Commands {
							conocidos[n] = v
						}
					}
				}
				for n, v := range m.Defaults.Commands {
					if _, err := drivers.RenderPayload(v, map[string]any{"value": 50}); err != nil {
						t.Errorf("%s %s: %v", m.ID, n, err)
					}
					if len(conocidos) > 0 && conocidos[n] != v {
						t.Errorf("%s %s = %q, y el driver tiene %q", m.ID, n, v, conocidos[n])
					}
				}
			}
		}
	}
}
