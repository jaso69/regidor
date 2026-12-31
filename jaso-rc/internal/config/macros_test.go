package config

import (
	"path/filepath"
	"strings"
	"testing"
)

func macroDevice(id string, cmds ...string) Device {
	m := make(map[string]string, len(cmds))
	for _, c := range cmds {
		m[c] = "X"
	}
	return Device{
		ID: id, Driver: "generic-tcp",
		Network:  Network{Host: "127.0.0.1", Port: 9000, Transport: "tcp"},
		Commands: m,
	}
}

func TestValidateMacrosStepShape(t *testing.T) {
	cases := []struct {
		name string
		step MacroStep
		bad  string // fragmento esperado del error; vacío = debe ser válida
	}{
		{"comando", MacroStep{Device: "proy", Command: "power_on"}, ""},
		{"espera", MacroStep{WaitMS: 3000}, ""},
		{"vacío", MacroStep{}, "no tiene ninguno"},
		{"mezcla", MacroStep{Device: "proy", Command: "power_on", WaitMS: 10}, "no las dos cosas"},
		{"sin comando", MacroStep{Device: "proy"}, "no lleva 'command'"},
		{"espera con params", MacroStep{WaitMS: 10, Params: map[string]string{"a": "b"}}, "no admite 'params'"},
		{"espera enorme", MacroStep{WaitMS: maxWaitMS + 1}, "demasiado grande"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := ValidateMacros([]Macro{{ID: "m", Steps: []MacroStep{c.step}}})
			switch {
			case c.bad == "" && err != nil:
				t.Fatalf("debería ser válida, y falló: %v", err)
			case c.bad != "" && err == nil:
				t.Fatal("debería fallar y no falló")
			case c.bad != "" && !strings.Contains(err.Error(), c.bad):
				t.Fatalf("error inesperado: %v (esperaba %q)", err, c.bad)
			}
		})
	}
}

func TestValidateMacrosRejectsBadMacro(t *testing.T) {
	cases := map[string][]Macro{
		"sin id":       {{Steps: []MacroStep{{WaitMS: 1}}}},
		"sin pasos":    {{ID: "m"}},
		"id duplicado": {{ID: "m", Steps: []MacroStep{{WaitMS: 1}}}, {ID: "m", Steps: []MacroStep{{WaitMS: 1}}}},
		"on_error":     {{ID: "m", OnError: "explotar", Steps: []MacroStep{{WaitMS: 1}}}},
	}
	for name, macros := range cases {
		if err := ValidateMacros(macros); err == nil {
			t.Errorf("%s: debería fallar y no falló", name)
		}
	}
}

// Una macro que apunta a un equipo o comando que no existe es un botón roto en la
// sala: debe rechazarse al guardar, no descubrirse al pulsarlo.
func TestValidateMacrosAgainstDevices(t *testing.T) {
	devs := []Device{macroDevice("proy", "power_on"), macroDevice("audio", "mute_off")}

	ok := []Macro{{ID: "encender", Steps: []MacroStep{
		{Device: "proy", Command: "power_on"},
		{WaitMS: 500},
		{Device: "audio", Command: "mute_off"},
	}}}
	if err := ValidateMacrosAgainst(ok, devs); err != nil {
		t.Fatalf("macro válida rechazada: %v", err)
	}

	noDevice := []Macro{{ID: "m", Steps: []MacroStep{{Device: "pantalla", Command: "down"}}}}
	if err := ValidateMacrosAgainst(noDevice, devs); err == nil || !strings.Contains(err.Error(), "no existe") {
		t.Fatalf("equipo inexistente debería fallar, dio: %v", err)
	}

	noCmd := []Macro{{ID: "m", Steps: []MacroStep{{Device: "proy", Command: "despegar"}}}}
	if err := ValidateMacrosAgainst(noCmd, devs); err == nil || !strings.Contains(err.Error(), "no tiene el comando") {
		t.Fatalf("comando inexistente debería fallar, dio: %v", err)
	}
}

func TestSaveAndLoadMacrosRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "macros.yaml")
	want := []Macro{{
		ID: "encender-sala", Name: "Encender sala", OnError: OnErrorAbort,
		Steps: []MacroStep{
			{Device: "proy", Command: "power_on"},
			{WaitMS: 3000},
			{Device: "luz", Command: "dim", Params: map[string]string{"value": "128"}},
		},
	}}
	if err := SaveMacros(path, want); err != nil {
		t.Fatalf("SaveMacros falló: %v", err)
	}
	got, err := LoadMacros(path)
	if err != nil {
		t.Fatalf("LoadMacros falló: %v", err)
	}
	if len(got) != 1 || got[0].ID != want[0].ID || len(got[0].Steps) != 3 {
		t.Fatalf("ida y vuelta no conserva la macro: %+v", got)
	}
	if !got[0].AbortOnError() {
		t.Error("on_error: abort no sobrevivió a la ida y vuelta")
	}
	if got[0].Steps[2].Params["value"] != "128" {
		t.Errorf("los parámetros del paso no sobrevivieron: %+v", got[0].Steps[2])
	}
}

// macros.yaml es opcional: una instalación sin macros arranca igual.
func TestLoadMacrosMissingFile(t *testing.T) {
	got, err := LoadMacros(filepath.Join(t.TempDir(), "no-existe.yaml"))
	if err != nil {
		t.Fatalf("un macros.yaml ausente no debería ser error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("esperaba ninguna macro, hay %d", len(got))
	}
}
