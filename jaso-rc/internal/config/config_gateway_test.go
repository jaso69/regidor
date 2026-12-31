package config

import "testing"

func intp(n int) *int { return &n }

func TestDaliSpecValidate(t *testing.T) {
	cases := []struct {
		name string
		spec DaliSpec
		ok   bool
	}{
		{"corta ok", DaliSpec{Address: intp(5)}, true},
		{"corta cero ok", DaliSpec{Address: intp(0)}, true},
		{"corta alta", DaliSpec{Address: intp(64)}, false},
		{"grupo ok", DaliSpec{Group: intp(15)}, true},
		{"grupo alto", DaliSpec{Group: intp(16)}, false},
		{"broadcast ok", DaliSpec{Broadcast: true}, true},
		{"vacío", DaliSpec{}, false},
		{"dos a la vez", DaliSpec{Address: intp(1), Broadcast: true}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.spec.validate()
			if c.ok && err != nil {
				t.Fatalf("esperaba válido, error: %v", err)
			}
			if !c.ok && err == nil {
				t.Fatal("esperaba error, fue válido")
			}
		})
	}
}

func TestValidateDevicesGatewayAware(t *testing.T) {
	// Carga DALI: sin red pero con gateway + dali → válida.
	load := Device{
		ID: "luz1", Driver: "dali-load", Gateway: "gw1",
		Dali: &DaliSpec{Address: intp(3)}, Commands: map[string]string{"on": ""},
	}
	if err := ValidateDevices([]Device{load}); err != nil {
		t.Fatalf("carga DALI válida rechazada: %v", err)
	}

	// Carga sin dali → error.
	bad := load
	bad.Dali = nil
	if err := ValidateDevices([]Device{bad}); err == nil {
		t.Fatal("carga con gateway y sin dali debería fallar")
	}

	// Equipo de red con dali → error (dali solo para cargas).
	netDev := Device{
		ID: "proy", Driver: "pjlink",
		Network:  Network{Host: "1.2.3.4", Port: 4352},
		Dali:     &DaliSpec{Broadcast: true},
		Commands: map[string]string{"on": "POWR 1"},
	}
	if err := ValidateDevices([]Device{netDev}); err == nil {
		t.Fatal("equipo de red con 'dali' debería fallar")
	}

	// Equipo de red normal (sin host) → error como antes.
	noHost := Device{ID: "x", Driver: "generic-tcp", Commands: map[string]string{"a": "b"}}
	if err := ValidateDevices([]Device{noHost}); err == nil {
		t.Fatal("equipo de red sin host debería fallar")
	}

	// Dos equipos de red con la misma IP:puerto → error.
	dupA := Device{ID: "a", Driver: "pjlink", Network: Network{Host: "10.0.0.5", Port: 4352}, Commands: map[string]string{"on": "x"}}
	dupB := Device{ID: "b", Driver: "pjlink", Network: Network{Host: "10.0.0.5", Port: 4352}, Commands: map[string]string{"on": "x"}}
	if err := ValidateDevices([]Device{dupA, dupB}); err == nil {
		t.Fatal("dos equipos de red con la misma ip:puerto deberían fallar")
	}

	// Mismo host pero distinto puerto → válido.
	diffPort := dupB
	diffPort.Network.Port = 4353
	if err := ValidateDevices([]Device{dupA, diffPort}); err != nil {
		t.Fatalf("mismo host con puerto distinto debería ser válido: %v", err)
	}

	// Varias cargas DALI en la misma pasarela (sin red) → válido pese a "compartir" endpoint.
	load2 := load
	load2.ID = "luz2"
	load2.Dali = &DaliSpec{Address: intp(4)}
	if err := ValidateDevices([]Device{load, load2}); err != nil {
		t.Fatalf("varias cargas DALI en la misma pasarela deberían ser válidas: %v", err)
	}
}

func TestValidateBundleCrossRef(t *testing.T) {
	gws := []Gateway{{ID: "gw1", Driver: "lunatone-dali2", Network: Network{Host: "1.2.3.4", Port: 80}}}
	devs := []Device{{
		ID: "luz1", Driver: "dali-load", Gateway: "gw1",
		Dali: &DaliSpec{Group: intp(2)}, Commands: map[string]string{"on": ""},
	}}
	if err := ValidateBundle(gws, devs); err != nil {
		t.Fatalf("bundle válido rechazado: %v", err)
	}

	// Referencia a pasarela inexistente → error.
	devs[0].Gateway = "fantasma"
	if err := ValidateBundle(gws, devs); err == nil {
		t.Fatal("referencia a pasarela inexistente debería fallar")
	}
}

func TestValidateGateways(t *testing.T) {
	if err := ValidateGateways([]Gateway{{ID: "gw1", Driver: "x", Network: Network{Host: "h", Port: 80}}}); err != nil {
		t.Fatalf("pasarela válida rechazada: %v", err)
	}
	if err := ValidateGateways([]Gateway{{ID: "gw1", Driver: "x", Network: Network{Host: "h"}}}); err == nil {
		t.Fatal("pasarela sin puerto debería fallar")
	}
	dup := []Gateway{
		{ID: "gw1", Driver: "x", Network: Network{Host: "h", Port: 80}},
		{ID: "gw1", Driver: "y", Network: Network{Host: "h", Port: 81}},
	}
	if err := ValidateGateways(dup); err == nil {
		t.Fatal("id de pasarela duplicado debería fallar")
	}
}
