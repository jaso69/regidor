package daliluces

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"jaso-rc/internal/drivers"
	"jaso-rc/internal/drivers/lunatone"
)

func TestBusEntero(t *testing.T) {
	pedido := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"devices":[{"id":31,"name":"Pizarra","address":4,"groups":[0],"features":{"dimmable":{"status":100}}}]}`)
			return
		}
		b, _ := io.ReadAll(r.Body)
		pedido = r.URL.Path + " " + string(b)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	d := Driver{Gateway: lunatone.Name}
	cfg := drivers.DeviceConfig{ID: "luz", Driver: Name, Host: u.Hostname(), Port: port, Commands: map[string]string{
		"group0_fader": "group 0 level", "group0_off": "group 0 off", "light4_fader": "light 4 level", "scene_3": "all scene 3", "scene_3_save": "all save 3", "group9_fader": "group 9 level"}}
	ctx := context.Background()
	n, err := d.PointNames(ctx, cfg)
	if _, hay := n["group0"]; err != nil || n["light4"] != "Pizarra" || !hay || len(n) != 2 {
		t.Errorf("nombres = %v %v", n, err)
	}
	c, err := d.Connect(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for o, quiero := range map[string]string{"light4_fader": `/device/31/control {"dimmable":50}`, "group0_off": `/group/0/control {"dimmable":0}`, "scene_3": `/broadcast/control {"scene":3}`, "scene_3_save": `/broadcast/control {"saveToScene":3}`} {
		if _, err := c.Do(ctx, o, map[string]any{"value": 127}); err != nil || pedido != quiero {
			t.Errorf("%s = %s (%v), quería %s", o, pedido, err, quiero)
		}
	}
	st, _ := c.Status(ctx)
	if _, hay := st["group9_fader"]; st["group0_fader"] != 254 || st["group0_off"] != false || hay {
		t.Errorf("estado = %v", st)
	}
	cfg.Commands = map[string]string{"x": "group 16 off"}
	if _, err := d.Connect(ctx, cfg); err == nil {
		t.Error("no hay grupo 16")
	}
}
