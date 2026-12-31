package backup

import (
	"strings"
	"testing"
	"time"

	"jaso-rc/internal/catalog"
	"jaso-rc/internal/config"
)

func intp(n int) *int { return &n }

// sample es una copia representativa: una pasarela, una carga DALI que la usa,
// un equipo de red y una entrada de catálogo.
func sample() Bundle {
	return Bundle{
		Version:   Version,
		CreatedAt: time.Date(2026, 7, 9, 10, 30, 0, 0, time.UTC),
		Gateways: []config.Gateway{{
			ID: "gw1", Driver: "lunatone-dali2",
			Network: config.Network{Host: "192.168.1.80", Port: 80},
		}},
		Devices: []config.Device{
			{
				ID: "proyector", Driver: "pjlink",
				Network:  config.Network{Host: "192.168.1.50", Port: 4352, Transport: "tcp"},
				Commands: map[string]string{"on": "POWR 1"},
			},
			{
				ID: "luz", Driver: "dali-load", Gateway: "gw1",
				Dali: &config.DaliSpec{Address: intp(5)}, Commands: map[string]string{"on": "max"},
			},
		},
		Catalog: []catalog.Category{{
			ID: "video", Label: "Vídeo",
			Brands: []catalog.Brand{{
				ID: "nec", Label: "NEC",
				Models: []catalog.Model{{ID: "np-1", Label: "NP-1", Driver: "pjlink"}},
			}},
		}},
	}
}

func TestRoundTrip(t *testing.T) {
	raw, err := Marshal(sample())
	if err != nil {
		t.Fatalf("Marshal falló: %v", err)
	}
	got, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse de una copia recién generada falló: %v", err)
	}
	if got.Version != Version || !got.CreatedAt.Equal(sample().CreatedAt) {
		t.Fatalf("cabecera mal conservada: %+v", got)
	}
	if len(got.Devices) != 2 || len(got.Gateways) != 1 || len(got.Catalog) != 1 {
		t.Fatalf("contenido mal conservado: %d equipos, %d pasarelas, %d categorías",
			len(got.Devices), len(got.Gateways), len(got.Catalog))
	}
	// La dirección DALI (puntero) debe sobrevivir al round-trip.
	luz := got.Devices[1]
	if luz.Dali == nil || luz.Dali.Address == nil || *luz.Dali.Address != 5 {
		t.Fatalf("dirección DALI perdida: %+v", luz.Dali)
	}
	if luz.Gateway != "gw1" {
		t.Fatalf("referencia a la pasarela perdida: %q", luz.Gateway)
	}
	if !strings.HasPrefix(string(raw), "# Copia de seguridad de jaso-rc") {
		t.Fatal("falta la cabecera identificativa en el fichero")
	}
}

func TestParseRejectsWrongVersion(t *testing.T) {
	b := sample()
	b.Version = 99
	raw, err := Marshal(b)
	if err != nil {
		t.Fatalf("Marshal falló: %v", err)
	}
	if _, err := Parse(raw); err == nil {
		t.Fatal("una copia de versión desconocida debería rechazarse")
	}
}

func TestParseRejectsNotABackup(t *testing.T) {
	// Un YAML válido pero que no es una copia (sin 'version') debe rechazarse,
	// igual que un fichero que ni siquiera es YAML.
	for _, raw := range []string{"devices: []\n", "\x00\x01binario", "esto no es yaml: [a: b"} {
		if _, err := Parse([]byte(raw)); err == nil {
			t.Fatalf("debería rechazarse: %q", raw)
		}
	}
}

func TestParseRejectsOrphanLoad(t *testing.T) {
	// Una carga que referencia una pasarela ausente: la copia es incoherente y
	// debe rechazarse antes de aplicarse.
	b := sample()
	b.Gateways = nil
	raw, err := Marshal(b)
	if err != nil {
		t.Fatalf("Marshal falló: %v", err)
	}
	if _, err := Parse(raw); err == nil {
		t.Fatal("una copia con una carga DALI huérfana debería rechazarse")
	}
}

func TestParseRejectsInvalidCatalog(t *testing.T) {
	b := sample()
	b.Catalog[0].Brands[0].Models[0].Driver = "" // modelo sin driver
	raw, err := Marshal(b)
	if err != nil {
		t.Fatalf("Marshal falló: %v", err)
	}
	if _, err := Parse(raw); err == nil {
		t.Fatal("una copia con un catálogo inválido debería rechazarse")
	}
}

func TestParseAcceptsEmptySystem(t *testing.T) {
	// El reset deja el sistema vacío; su copia debe seguir siendo válida.
	raw, err := Marshal(Bundle{Version: Version, CreatedAt: time.Now().UTC()})
	if err != nil {
		t.Fatalf("Marshal falló: %v", err)
	}
	got, err := Parse(raw)
	if err != nil {
		t.Fatalf("una copia de un sistema vacío debería ser válida: %v", err)
	}
	if len(got.Devices) != 0 || len(got.Gateways) != 0 {
		t.Fatalf("esperaba una copia vacía: %+v", got)
	}
}

func TestFilename(t *testing.T) {
	got := Filename(time.Date(2026, 7, 9, 15, 4, 5, 0, time.UTC))
	if want := "jaso-rc-backup-20260709-150405.yaml"; got != want {
		t.Fatalf("Filename = %q, esperaba %q", got, want)
	}
}
