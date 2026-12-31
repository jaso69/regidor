package web

import (
	"testing"

	"jaso-rc/internal/drivers"
)

// TestComandosRoundTrip fija el camino completo que recorre la cadena cruda de un
// comando desde el catálogo hasta el equipo:
//
//	catálogo --escape--> chip/textarea --parseCommands--> devices.yaml --RenderPayload--> cable
//
// Hay dos des-escapados en ese camino (el de la UI, que solo entiende \r \n \t, y
// el de drivers.Unescape, que además entiende \xHH), así que conviene comprobar
// que se componen bien: lo que sale al cable debe ser exactamente lo que el
// catálogo quería enviar, ni más ni menos.
func TestComandosRoundTrip(t *testing.T) {
	cases := []struct {
		name string
		// catálogo es el valor ya decodificado por el YAML (lo que ve Go).
		catalogo string
		// cable son los bytes que debe recibir el equipo.
		cable string
	}{
		{
			// Biamp: el YAML lo lleva entre comillas dobles, así que llega aquí con
			// un CR real. La UI lo re-escapa a "\r" para poder mostrarlo.
			name:     "Biamp TTP con CR real",
			catalogo: "Mute1 set mute 1 true\r",
			cable:    "Mute1 set mute 1 true\r",
		},
		{
			// Q-SYS: el YAML lo lleva entre comillas simples, así que llega aquí con
			// los cuatro caracteres \x00 sin traducir. La UI no los toca y es
			// drivers.Unescape quien los convierte en el byte 0 al enviar.
			name:     `Q-SYS QRC con \x00 literal`,
			catalogo: `{"jsonrpc":"2.0","method":"NoOp","params":{},"id":1}\x00`,
			cable:    `{"jsonrpc":"2.0","method":"NoOp","params":{},"id":1}` + "\x00",
		},
		{
			name:     "cadena sin escapes",
			catalogo: "POWR 1",
			cable:    "POWR 1",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// 1) El catálogo pinta el chip (web_catalog.go: modelChips).
			chip := escape(c.catalogo)

			// 2) El chip cae en la textarea y se guarda: la UI parsea "nombre: valor".
			cmds := parseCommands("mi_comando: " + chip)
			guardado, ok := cmds["mi_comando"]
			if !ok {
				t.Fatalf("parseCommands perdió el comando (chip %q)", chip)
			}

			// 3) El driver genérico envía lo guardado en devices.yaml.
			got, err := drivers.RenderPayload(guardado, nil)
			if err != nil {
				t.Fatalf("RenderPayload(%q): %v", guardado, err)
			}
			if got != c.cable {
				t.Fatalf("al cable llegó % X, se esperaba % X\n  chip=%q guardado=%q",
					got, c.cable, chip, guardado)
			}
		})
	}
}

// TestComandoConValorRoundTrip comprueba el mismo camino para un comando
// parametrizado (%v), que es como el catálogo expresa gain/level.
func TestComandoConValorRoundTrip(t *testing.T) {
	chip := escape(`{"jsonrpc":"2.0","method":"Control.Set","params":{"Name":"MainGain","Value":%v},"id":1}\x00`)
	cmds := parseCommands("gain_set: " + chip)

	got, err := drivers.RenderPayload(cmds["gain_set"], map[string]any{"value": -12})
	if err != nil {
		t.Fatalf("RenderPayload: %v", err)
	}
	want := `{"jsonrpc":"2.0","method":"Control.Set","params":{"Name":"MainGain","Value":-12},"id":1}` + "\x00"
	if got != want {
		t.Fatalf("al cable llegó %q, se esperaba %q", got, want)
	}
}
