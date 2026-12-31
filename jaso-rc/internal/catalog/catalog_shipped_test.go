package catalog

import (
	"strings"
	"testing"

	"jaso-rc/internal/drivers"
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

// TestAudioQSysYBiampLleganAlCable comprueba lo que de verdad importa de las
// entradas de audio: que las cadenas del catálogo, tras pasar por RenderPayload
// (que es lo que hace el driver genérico al enviar), acaban con el terminador que
// espera cada protocolo. Un error de comillas en el YAML se ve aquí.
func TestAudioQSysYBiampLleganAlCable(t *testing.T) {
	s, err := Load(shippedPath)
	if err != nil {
		t.Fatalf("cargando %s: %v", shippedPath, err)
	}

	t.Run("Q-SYS termina en byte nulo", func(t *testing.T) {
		m, ok := s.Model("audio", "qsc", "core110f")
		if !ok {
			t.Fatal("falta el modelo audio/qsc/core110f")
		}
		if len(m.Defaults.Commands) == 0 {
			t.Fatal("el Core Q-SYS no tiene comandos en el catálogo")
		}
		for name, raw := range m.Defaults.Commands {
			// value solo lo usa gain_set (%v); el resto lo ignora.
			got, err := drivers.RenderPayload(raw, map[string]any{"value": -12})
			if err != nil {
				t.Fatalf("%s: RenderPayload: %v", name, err)
			}
			if !strings.HasSuffix(got, "\x00") {
				t.Fatalf("%s = %q: QRC exige terminador NULL", name, got)
			}
			// El NUL debe ser un byte 0 real, no los caracteres "\x00" del YAML.
			if strings.Contains(got, `\x00`) {
				t.Fatalf("%s = %q: el \\x00 llegó sin traducir (¿comillas dobles en el YAML?)", name, got)
			}
		}
	})

	t.Run("Biamp termina en CR y usa sesión persistente", func(t *testing.T) {
		m, ok := s.Model("audio", "biamp", "tesira")
		if !ok {
			t.Fatal("falta el modelo audio/biamp/tesira")
		}
		if len(m.Defaults.Commands) == 0 {
			t.Fatal("el Tesira no tiene comandos en el catálogo")
		}
		// Sin sesión persistente, el banner de bienvenida contaminaría la
		// respuesta de cada comando (ver drainGreeting en drivers/netconn.go).
		if !m.DeviceDefaults().Persistent {
			t.Fatal("Tesira debe heredar persistent: true del catálogo")
		}
		for name, raw := range m.Defaults.Commands {
			got, err := drivers.RenderPayload(raw, map[string]any{"value": -12})
			if err != nil {
				t.Fatalf("%s: RenderPayload: %v", name, err)
			}
			if !strings.HasSuffix(got, "\r") {
				t.Fatalf("%s = %q: TTP exige terminador CR", name, got)
			}
		}
	})
}
