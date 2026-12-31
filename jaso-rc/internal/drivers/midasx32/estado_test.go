package midasx32

import (
	"context"
	"net"
	"testing"

	"jaso-rc/internal/drivers"
)

// mesaConEstado contesta a las consultas con lo que tiene, y a lo demás calla, como la de verdad.
func mesaConEstado(t *testing.T, estado map[string]oscArg) drivers.DeviceConfig {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	go func() {
		buf := make([]byte, 1024)
		perdida := false
		for {
			n, quien, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			dir, args, _ := parseMessage(buf[:n])
			if !perdida && dir == "/ch/01/config/name" {
				perdida = true // un paquete que se pierde
				continue
			}
			if v, ok := estado[dir]; ok && len(args) == 0 {
				b, _ := oscCommand{address: dir, args: []oscArg{v}}.encode(nil)
				_, _ = pc.WriteTo(b, quien)
			}
		}
	}()
	d := pc.LocalAddr().(*net.UDPAddr)
	return drivers.DeviceConfig{ID: "m", Driver: Name, Host: "127.0.0.1", Port: d.Port, Transport: "udp", TimeoutMS: 200}
}

func TestEstadoDeLosCanales(t *testing.T) {
	cfg := mesaConEstado(t, map[string]oscArg{
		"/info":             {typ: 's', sval: "V2"},
		"/ch/05/mix/fader":  {typ: 'f', fval: 0.75},
		"/ch/05/mix/on":     {typ: 'i', ival: 0},
		"/ch/06/mix/on":     {typ: 'i', ival: 1},
		"/config/mute/2":    {typ: 'i', ival: 1},
		"/main/st/mix/on":   {typ: 'i', ival: 1},
		"/ch/06/mix/fader2": {typ: 'f', fval: 1},
	})
	cfg.Commands = map[string]string{}
	for _, g := range (Driver{}).Points() {
		for _, p := range g.List() {
			if p.ID == "ch5" || p.ID == "ch6" || p.ID == "mute_group2" || p.ID == "scene_1" {
				for n, v := range p.Commands {
					cfg.Commands[n] = v
				}
			}
		}
	}
	c, err := Driver{}.Connect(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	st, _ := c.Status(context.Background())
	for k, v := range map[string]any{"reachable": true, "ch5_fader": 0.75, "ch5_mute": true, "ch6_mute": false, "mute_group2": true} {
		if st[k] != v {
			t.Errorf("%s = %v, quiero %v", k, st[k], v)
		}
	}
	if v, hay := st["ch6_fader"]; hay {
		t.Errorf("lo que la mesa no ha dicho no se inventa: %v", v)
	}
}

func TestNombresDeLaMesa(t *testing.T) {
	cfg := mesaConEstado(t, map[string]oscArg{
		"/info":                          {typ: 's', sval: "V2"},
		"/ch/01/config/name":             {typ: 's', sval: "Atril"},
		"/ch/02/config/name":             {typ: 's', sval: " "},
		"/dca/3/config/name":             {typ: 's', sval: "Voces"},
		"/-show/showfile/scene/004/name": {typ: 's', sval: "Pleno"},
	})
	n, err := Driver{}.PointNames(context.Background(), cfg)
	if err != nil || len(n) != 3 || n["ch1"] != "Atril" || n["dca3"] != "Voces" || n["scene_4"] != "Pleno" {
		t.Errorf("nombres = %v, %v", n, err)
	}
	cfg = mesaConEstado(t, nil)
	if _, err := (Driver{}).PointNames(context.Background(), cfg); err == nil {
		t.Error("una mesa que no contesta tiene que dar error")
	}
}
