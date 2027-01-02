package qsys

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"jaso-rc/internal/drivers"
	"jaso-rc/internal/drivers/pruebas"
)

func TestQSys(t *testing.T) {
	aviso := `{"jsonrpc":"2.0","method":"EngineStatus","params":{"State":"Active"}}` + "\x00"
	e := pruebas.TCP(t, Name, aviso, pruebas.Hasta(0), func(o string) string {
		var p struct {
			ID     int
			Method string
			Params json.RawMessage
		}
		_ = json.Unmarshal([]byte(strings.TrimRight(o, "\x00")), &p)
		r := "true"
		switch p.Method {
		case "StatusGet":
			r = `{"State":"Active","DesignName":"Sala"}`
		case "Component.GetComponents":
			r = `[{"ID":"a","Name":"Micro Atril","Type":"gain"},{"ID":"b","Name":"Escenas","Type":"snapshot_controller"},{"ID":"c","Name":"Otro","Type":"x"}]`
		case "Component.GetControls":
			r = `{"Controls":[{"Name":"bypass","Value":false}]}`
			if strings.Contains(string(p.Params), "Micro") {
				r = `{"Controls":[{"Name":"gain","Type":"Float","Value":-10.0,"ValueMin":-100.0,"ValueMax":10.0},{"Name":"mute","Type":"Boolean","Value":true}]}`
			} else if strings.Contains(string(p.Params), "Escenas") {
				r = `{"Controls":[{"Name":"load.1","Type":"Trigger"},{"Name":"save.1","Type":"Trigger"}]}`
			}
		case "Component.Get":
			r = `{"Name":"Micro Atril","Controls":[{"Name":"gain","Value":-10.0,"Position":0.8},{"Name":"mute","Value":true}]}`
		case "Component.Set":
			if strings.Contains(o, "Falta") {
				return fmt.Sprintf(`%s{"jsonrpc":"2.0","id":%d,"error":{"code":8,"message":"Unknown component"}}`+"\x00", aviso, p.ID)
			}
		}
		return fmt.Sprintf(`%s{"jsonrpc":"2.0","id":%d,"result":%s}`+"\x00", aviso, p.ID, r)
	})
	ctx := context.Background()
	g, err := Driver{}.Find(ctx, e.Cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(g[0].Points) != 1 || len(g[1].Points) != 1 || g[1].Points[0].Commands["escenas_1"] != `set "Escenas" "load.1" true` {
		t.Fatalf("encontrado = %+v", g)
	}
	if g[1].Points[0].Commands["escenas_1_save"] != `set "Escenas" "save.1" true` {
		t.Errorf("grabar = %+v", g[1].Points[0])
	}
	if p := drivers.Found(Driver{}, g[1].Points[0].Commands, nil); len(p) != 1 || p[0].ID != "escenas_1" || len(p[0].Commands) != 2 {
		t.Errorf("la escena se rehace entera: %+v", p)
	}
	e.Cfg.Commands = g[0].Points[0].Commands
	e.Cfg.Commands["escenas_1"] = `set "Escenas" "load.1" true`
	e.Cfg.Commands["falta"] = `mute "Falta" "mute" on`
	c, _ := Driver{}.Connect(ctx, e.Cfg)
	e.Pedido()
	for _, o := range []struct {
		c      string
		v      any
		quiero string
	}{{"micro_atril_fader", 0.5, `{"Name":"gain","Value":-10}`}, {"micro_atril_fader", 0, `"Value":-100}`}, {"micro_atril_mute_on", nil, `{"Name":"mute","Value":true}`}, {"escenas_1", nil, `{"Name":"load.1","Value":true}`}} {
		_, err := c.Do(ctx, o.c, map[string]any{"value": o.v})
		if p := e.Pedido(); err != nil || len(p) != 1 || !strings.Contains(p[0], o.quiero) {
			t.Errorf("%s = %q (%v)", o.c, p, err)
		}
	}
	if _, err := c.Do(ctx, "falta", nil); err == nil || !strings.Contains(err.Error(), "Unknown component") || len(e.Pedido()) != 1 {
		t.Errorf("un rechazo no se repite: %v", err)
	}
	if st, _ := c.Status(ctx); st["micro_atril_fader"] != 0.5 || st["micro_atril_mute"] != true || st["design"] != "Sala" {
		t.Errorf("estado = %v", st)
	}
}
