package jasorc

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMacrosDeLaSala(t *testing.T) {
	esperaMacro, pasoMacro = 60*time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() { esperaMacro, pasoMacro = 8*time.Second, 200*time.Millisecond })
	consultas := map[string]int{}
	conMacros := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		responder := func(codigo int, cuerpo string) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(codigo)
			_, _ = fmt.Fprint(w, cuerpo)
		}
		consultas[r.URL.Path]++
		switch r.Method + " " + r.URL.Path {
		case "GET /health":
			responder(200, `{"status":"ok"}`)
		case "GET /api/devices":
			responder(200, `{"devices":[{"id":"tele","driver":"x","commands":["on"]}]}`)
		case "GET /api/macros":
			if !conMacros {
				responder(404, `{"error":"no"}`)
				return
			}
			responder(200, `{"macros":[{"id":"encender-sala","name":"Encender sala","steps":[{"device":"tele","command":"on"},{"wait_ms":500},{"device":"luz","command":"on"}]},{"id":"larga","name":""}]}`)
		case "POST /api/macros/encender-sala/run", "POST /api/macros/coja/run", "POST /api/macros/larga/run":
			responder(202, `{"run":{"id":"r1","status":"running"}}`)
		case "POST /api/macros/ocupada/run":
			responder(409, `{"error":"la macro ya se está ejecutando"}`)
		case "GET /api/macros/encender-sala/status":
			if consultas[r.URL.Path] < 3 {
				responder(200, `{"run":{"id":"r1","status":"running"}}`)
				return
			}
			responder(200, `{"run":{"id":"r1","status":"ok"}}`)
		case "GET /api/macros/larga/status":
			responder(200, `{"run":{"id":"r1","status":"running"}}`)
		case "GET /api/macros/coja/status":
			responder(200, `{"run":{"id":"r1","status":"error","steps":[{"device":"tele","status":"error"},{"status":"ok"},{"device":"luz","status":"ok"},{"device":"tele","status":"error"}]}}`)
		default:
			responder(404, `{"error":"macro no encontrada"}`)
		}
	}))
	defer srv.Close()
	c, err := New(Options{BaseURL: srv.URL, Token: "t"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	equipos, err := c.ListDevices(ctx)
	if err != nil || len(equipos) != 2 {
		t.Fatalf("equipos = %v, %v", equipos, err)
	}
	m := equipos[1]
	if m.ID != MacrosID || strings.Join(m.Commands, " ") != "encender-sala larga" || m.Controls[0].Label != "Encender sala" || m.Controls[1].Label != "larga" {
		t.Fatalf("macros = %+v", m)
	}
	if p := m.Controls[0].Steps; len(p) != 2 || p[1] != (ControlStep{Device: "luz", Command: "on"}) {
		t.Fatalf("pasos = %+v", p)
	}
	if s, err := c.GetStatus(ctx, MacrosID); err != nil || s["reachable"] != true {
		t.Fatalf("estado = %v, %v", s, err)
	}

	if _, err := c.RunCommand(ctx, MacrosID, "encender-sala", nil); err != nil || consultas["/api/macros/encender-sala/status"] != 3 {
		t.Fatalf("no espera a que acabe: %v, %v", err, consultas)
	}
	if _, err := c.RunCommand(ctx, MacrosID, "larga", nil); err != nil {
		t.Fatalf("una macro larga sigue sola, no falla: %v", err)
	}
	for id, dice := range map[string]string{"coja": "Ha fallado: tele", "ocupada": "Ya se está haciendo.", "borrada": "Esa macro ya no existe."} {
		if _, err := c.RunCommand(ctx, MacrosID, id, nil); err == nil || err.Error() != dice {
			t.Errorf("%s: %v, se esperaba %q", id, err, dice)
		}
	}

	conMacros = false
	if equipos, err := c.ListDevices(ctx); err != nil || len(equipos) != 1 {
		t.Fatalf("un jaso-rc sin macros: %v, %v", equipos, err)
	}
}
