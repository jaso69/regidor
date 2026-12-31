package lgsignage

import (
	"context"
	"testing"

	"jaso-rc/internal/drivers/pruebas"
)

func TestLG(t *testing.T) {
	e := pruebas.TCP(t, Name, "", pruebas.Hasta('\r'), func(o string) string {
		dato := map[string]string{"ka 01 ff\r": "OK01", "kf 01 ff\r": "OK1e", "ke 01 ff\r": "OK00", "xb 01 ff\r": "OK91", "xb 01 c0\r": "NG00"}[o]
		if dato == "" {
			dato = "OK" + o[6:8]
		}
		return o[1:2] + " 01 " + dato + "x"
	})
	e.Cfg.Commands = map[string]string{"volume_set": "kf %v", "power_on": "ka 01", "input_hdmi1": "xb 90", "input_hdmi2": "xb 91", "dp": "xb c0"}
	ctx := context.Background()
	c, err := Driver{}.Connect(ctx, e.Cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Do(ctx, "volume_set", map[string]any{"value": 30}); err != nil {
		t.Error(err)
	}
	if p := e.Pedido(); len(p) != 1 || p[0] != "kf 01 1e\r" {
		t.Errorf("volumen = %q: LG lo quiere en hexadecimal", p)
	}
	if _, err := c.Do(ctx, "dp", nil); err == nil {
		t.Error("NG es un error")
	}
	if st, _ := c.Status(ctx); st["volume_set"] != int64(30) || st["mute"] != true || st["power_on"] != true || st["input_hdmi2"] != true || st["input_hdmi1"] != false {
		t.Errorf("estado = %v", st)
	}
	e.Cfg.Commands = map[string]string{"x": "kf 01 1e"}
	if _, err := (Driver{}).Connect(ctx, e.Cfg); err == nil {
		t.Error("con el número de pantalla dentro no vale")
	}
}
