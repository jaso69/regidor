package casambi

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"jaso-rc/internal/drivers"
)

// La pasarela contesta al puerto configurado, no al que le habla: por eso está en otra dirección.
func pasarela(t *testing.T, evolution bool) (drivers.DeviceConfig, chan string) {
	t.Helper()
	pc, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 2)})
	if err != nil {
		t.Skip("sin 127.0.0.2: ", err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	escucha = net.IPv4(127, 0, 0, 1)
	port := pc.LocalAddr().(*net.UDPAddr).Port
	pedido := make(chan string, 100)
	go func() {
		b := make([]byte, 500)
		for {
			n, de, err := pc.ReadFromUDP(b)
			if err != nil {
				return
			}
			o := string(b[:n])
			r := map[string]string{"ff.72.1.28\r\n": "1.70.8.28.7.e4.3.5.e.13.1d\r\n"}
			if evolution {
				r["ff.72.2.45.2\r\n"] = "1.70.2.45.2.ACK\r\n1.70.4.45.2.1.ff\r\n"
				r["ff.72.3.46.3.2\r\n"] = "1.70.6.46.3.80.ff.0.2\r\n"
			}
			if r[o] == "" {
				pedido <- o
				continue
			}
			_, _ = pc.WriteToUDP([]byte(r[o]), &net.UDPAddr{IP: de.IP, Port: port})
		}
	}()
	return drivers.DeviceConfig{ID: "luces", Driver: Name, Host: "127.0.0.2", Port: port, TimeoutMS: 1500, Commands: map[string]string{
		"group3_fader": "group 3 level", "group3_on": "group 3 on", "group3_off": "group 3 off", "scene_2": "scene 2 on", "all_off": "all off"}}, pedido
}

func TestOrdenes(t *testing.T) {
	cfg, pedido := pasarela(t, true)
	ctx := context.Background()
	c, err := Driver{}.Connect(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, o := range []struct {
		c, quiero string
		v         any
	}{{"group3_fader", "ff.72.4.20.80.2.3\r\n", 128}, {"group3_on", "ff.72.4.20.ff.2.3\r\n", nil}, {"all_off", "ff.72.4.20.0.0.0\r\n", nil}, {"scene_2", "ff.72.3.1e.2.ff\r\n", nil}} {
		if _, err := c.Do(ctx, o.c, map[string]any{"value": o.v}); err != nil {
			t.Fatal(err)
		}
		if p := <-pedido; p != o.quiero {
			t.Errorf("%s = %q, quería %q", o.c, p, o.quiero)
		}
	}
	// Al guardar la configuración, el equipo nuevo se abre antes de cerrar el viejo.
	otro, err := Driver{}.Connect(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer otro.Close()
	_ = c.Close()
	_ = c.Close()
	st, _ := otro.Status(ctx)
	if st["reachable"] != true || st["scene_2"] != true || st["group3_fader"] != 128 || st["group3_off"] != false {
		t.Errorf("estado = %v", st)
	}
}

func TestRedAntigua(t *testing.T) {
	cfg, _ := pasarela(t, false)
	c, _ := Driver{}.Connect(context.Background(), cfg)
	defer c.Close()
	antes := time.Now()
	st, _ := c.Status(context.Background())
	if _, dice := st["group3_fader"]; st["reachable"] != true || dice || time.Since(antes) > 1200*time.Millisecond {
		t.Errorf("no dice el estado, pero está: %v en %v", st, time.Since(antes))
	}
}

func TestSinPasarela(t *testing.T) {
	c, _ := Driver{}.Connect(context.Background(), drivers.DeviceConfig{Host: "127.0.0.3", Port: 10999, TimeoutMS: 200})
	defer c.Close()
	if st, _ := c.Status(context.Background()); st["reachable"] != false || !strings.Contains(st["error"].(string), "no contesta") {
		t.Errorf("%v", st)
	}
}
