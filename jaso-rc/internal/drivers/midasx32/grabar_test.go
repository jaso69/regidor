package midasx32

import (
	"context"
	"net"
	"strings"
	"testing"

	"jaso-rc/internal/drivers"
)

// Grabar una escena no le cambia el nombre ni la nota, y si no se pueden leer no se graba.
func TestGrabarEscena(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	nombres := map[string]string{"/-show/showfile/scene/007/name": "Misa mayor", "/-show/showfile/scene/007/notes": "con coro",
		"/-show/showfile/scene/008/name": "", "/-show/showfile/scene/008/notes": "", "/-show/showfile/scene/009/name": "Llena", "/-show/showfile/scene/009/notes": ""}
	grabado := make(chan string, 9)
	go func() {
		buf := make([]byte, 1024)
		for {
			n, quien, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			dir, args, _ := parseMessage(buf[:n])
			r := oscCommand{address: dir}
			if v, ok := nombres[dir]; ok {
				r.args = []oscArg{{typ: 's', sval: v}}
			} else if dir == "/info" {
				r.args = []oscArg{{typ: 's', sval: "V2.05"}}
			} else if dir == "/save" {
				grabado <- formatArgs(args)
				bien := int32(1)
				if args[1] == int32(9) {
					bien = 0
				}
				r.args = []oscArg{{typ: 's', sval: "scene"}, {typ: 'i', ival: bien}}
			} else {
				continue
			}
			b, _ := r.encode(nil)
			_, _ = pc.WriteTo(b, quien)
		}
	}()
	c, err := Driver{}.Connect(context.Background(), drivers.DeviceConfig{ID: "m", Host: "127.0.0.1", Port: pc.LocalAddr().(*net.UDPAddr).Port, TimeoutMS: 200,
		Commands: map[string]string{"siete": "/save s:scene i:7", "ocho": "/save s:scene i:8", "nueve": "/save s:scene i:9", "diez": "/save s:scene i:10"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range []struct{ c, quiero, fallo string }{
		{"siete", formatArgs([]any{"scene", int32(7), "Misa mayor", "con coro"}), ""},
		{"ocho", formatArgs([]any{"scene", int32(8), "Escena 8", ""}), ""},
		{"nueve", formatArgs([]any{"scene", int32(9), "Llena", ""}), "no ha podido"},
		{"diez", "", "no se ha grabado"},
	} {
		_, err := c.Do(context.Background(), o.c, nil)
		if (err == nil) != (o.fallo == "") || err != nil && !strings.Contains(err.Error(), o.fallo) {
			t.Errorf("%s: %v", o.c, err)
		}
		mandado := ""
		select {
		case mandado = <-grabado:
		default:
		}
		if mandado != o.quiero {
			t.Errorf("%s: se mandó %q y no %q", o.c, mandado, o.quiero)
		}
	}
}
