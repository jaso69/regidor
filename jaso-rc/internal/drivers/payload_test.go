package drivers

import "testing"

func TestUnescape(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"sin escapes se envía igual", "POWR 1", "POWR 1"},
		{"cadena vacía", "", ""},
		{"retorno de carro", `ka 01 01\r`, "ka 01 01\r"},
		{"salto de línea", `UP\n`, "UP\n"},
		{"tabulador", `A\tB`, "A\tB"},
		{"CR LF juntos", `#POWER 1\r\n`, "#POWER 1\r\n"},
		{"barra literal", `C\\D`, `C\D`},
		{"hex arbitrario", `\xAA`, "\xaa"},
		{"hex en minúsculas", `\xaa`, "\xaa"},
		{"trama binaria completa", `\xAA\x11\xFE\x01\x01\x11`, "\xaa\x11\xfe\x01\x01\x11"},
		{"hex mezclado con texto", `A\x0DB`, "A\rB"},
		{"barra escapada antes de r", `\\r`, `\r`},
		// El byte nulo es el terminador de QRC (Q-SYS): no es un caso más de \xHH,
		// es el que decide si el Core llega a ver la petición.
		{"byte nulo", `\x00`, "\x00"},
		{"petición QRC terminada en nulo",
			`{"jsonrpc":"2.0","method":"NoOp","params":{},"id":1}\x00`,
			`{"jsonrpc":"2.0","method":"NoOp","params":{},"id":1}` + "\x00"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Unescape(c.in)
			if err != nil {
				t.Fatalf("Unescape(%q): %v", c.in, err)
			}
			if got != c.want {
				t.Fatalf("Unescape(%q) = % X, se esperaba % X", c.in, got, c.want)
			}
		})
	}
}

// TestUnescapeHexEsUnByte fija la razón de ser de la función: \xAA debe producir
// un único byte 0xAA, no los dos bytes UTF-8 (C2 AA) que daría el escape Unicode
// de YAML.
func TestUnescapeHexEsUnByte(t *testing.T) {
	got, err := Unescape(`\xAA`)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != 0xAA {
		t.Fatalf("\\xAA = % X (len %d), se esperaba AA (len 1)", got, len(got))
	}
}

func TestUnescapeMalFormado(t *testing.T) {
	cases := []struct {
		name string
		in   string
	}{
		{"escape desconocido", `POWR\q`},
		{"barra suelta al final", `POWR 1\`},
		{"hex incompleto", `\xA`},
		{"hex sin dígitos", `\x`},
		{"hex inválido", `\xZZ`},
		{"hex con un dígito malo", `\xAZ`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got, err := Unescape(c.in); err == nil {
				t.Fatalf("Unescape(%q) = %q, se esperaba error", c.in, got)
			}
		})
	}
}

func TestRenderPayload(t *testing.T) {
	// Sin hueco: los parámetros sobrantes se ignoran.
	got, err := RenderPayload(`#POWER 1\r`, map[string]any{"value": "x"})
	if err != nil {
		t.Fatal(err)
	}
	if got != "#POWER 1\r" {
		t.Fatalf("got %q", got)
	}

	// Hueco resuelto con 'value' (tie de Extron: in*out + símbolo de plano).
	got, err = RenderPayload("%v!", map[string]any{"value": "1*2"})
	if err != nil {
		t.Fatal(err)
	}
	if got != "1*2!" {
		t.Fatalf("tie: got %q, se esperaba %q", got, "1*2!")
	}

	// Hueco junto a un '%' literal (tie solo vídeo de Extron).
	got, err = RenderPayload("%v%", map[string]any{"value": "1*2"})
	if err != nil {
		t.Fatal(err)
	}
	if got != "1*2%" {
		t.Fatalf("tie vídeo: got %q, se esperaba %q", got, "1*2%")
	}

	// Hueco y escape a la vez (route de Kramer).
	got, err = RenderPayload(`#ROUTE 1,%v\r`, map[string]any{"value": "1,2"})
	if err != nil {
		t.Fatal(err)
	}
	if got != "#ROUTE 1,1,2\r" {
		t.Fatalf("route: got %q", got)
	}

	// 'value' no textual.
	got, err = RenderPayload("%v!", map[string]any{"value": 12})
	if err != nil {
		t.Fatal(err)
	}
	if got != "12!" {
		t.Fatalf("value numérico: got %q", got)
	}

	// Un 'value' que contiene "%v" no se re-expande.
	got, err = RenderPayload("%v!", map[string]any{"value": "%v"})
	if err != nil {
		t.Fatal(err)
	}
	if got != "%v!" {
		t.Fatalf("value con %%v: got %q", got)
	}
}

func TestRenderPayloadSinValue(t *testing.T) {
	if _, err := RenderPayload("%v!", nil); err == nil {
		t.Fatal("un comando con hueco y sin 'value' debería fallar")
	}
	if _, err := RenderPayload("%v!", map[string]any{"otro": "1"}); err == nil {
		t.Fatal("'value' ausente debería fallar")
	}
}

func TestRenderPayloadEscapeMalFormado(t *testing.T) {
	if _, err := RenderPayload(`POWR\q`, nil); err == nil {
		t.Fatal("un escape mal formado debería propagarse como error")
	}
}
