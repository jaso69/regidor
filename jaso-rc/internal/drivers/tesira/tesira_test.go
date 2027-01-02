package tesira

import (
	"bufio"
	"context"
	"strings"
	"testing"

	"jaso-rc/internal/drivers"
	"jaso-rc/internal/drivers/pruebas"
)

func TestTesira(t *testing.T) {
	for _, adornos := range []bool{false, true} { // hay versiones que no hacen caso a «verbose false»
		valor := func(s string) string {
			if adornos {
				return `+OK "value":` + s + "\r\n"
			}
			return "+OK " + s + "\r\n"
		}
		negociado := ""
		leer := func(r *bufio.Reader) (string, error) {
			l, err := r.ReadString('\n')
			if i := strings.LastIndex(l, "\xff"); i >= 0 {
				negociado, l = l[:i+3], l[i+3:]
			}
			return l, err
		}
		e := pruebas.TCP(t, Name, "\xff\xfd\x18\xff\xfb\x01\r\nWelcome to the Tesira Text Protocol Server...\r\n\r\n", leer, func(o string) string {
			eco := strings.TrimSpace(o) + "\r\n"
			switch strings.TrimSpace(o) {
			case "SESSION get aliases":
				if adornos {
					return eco + `+OK "list":["DEVICE" "Medidor" "Nivel Sala"]` + "\r\n"
				}
				return eco + `+OK ["DEVICE" "Medidor" "Nivel Sala"]` + "\r\n"
			case `"Nivel Sala" get numChannels`:
				return eco + valor("2")
			case `"Nivel Sala" get label 1`:
				return eco + valor(`"Atril"`)
			case `"Nivel Sala" get label 2`:
				return eco + valor(`""`)
			case `"Nivel Sala" get level 1`:
				return eco + valor("0.000000")
			case `"Nivel Sala" get level 2`:
				return eco + valor("-100.000000")
			case `"Nivel Sala" get minLevel 1`, `"Nivel Sala" get minLevel 2`:
				return eco + valor("-100.000000")
			case `"Nivel Sala" get maxLevel 1`, `"Nivel Sala" get maxLevel 2`:
				return eco + valor("6.000000")
			case `"Nivel Sala" get mute 1`, `"Nivel Sala" get mute 2`:
				return eco + valor("true")
			}
			if strings.Contains(o, " set ") || strings.Contains(o, "recallPreset") || strings.Contains(o, "savePreset") || strings.Contains(o, "get verbose") {
				return eco + "+OK\r\n"
			}
			return eco + "-ERR address not found\r\n"
		})
		ctx := context.Background()
		g, err := Driver{}.Find(ctx, e.Cfg)
		if err != nil {
			t.Fatal(err)
		}
		if negociado != "\xff\xfc\x18\xff\xfe\x01" {
			t.Errorf("negociación = %x", negociado)
		}
		p := g[0].Points
		if len(p) != 2 || p[0].Label != "Atril" || p[0].ID != "nivel_sala_1" || p[1].Label != "Nivel Sala 2" || p[0].Commands["nivel_sala_1_fader"] != `fader "Nivel Sala" 1 -100 6` {
			t.Fatalf("encontrado = %+v", p)
		}
		e.Cfg.Commands = map[string]string{"preset_1001": "preset 1001", "preset_1001_save": "save 1001"}
		for _, x := range p {
			for n, v := range x.Commands {
				e.Cfg.Commands[n] = v
			}
		}
		if len(drivers.Found(Driver{}, e.Cfg.Commands, nil)) != 2 {
			t.Error("los encontrados no se rehacen al editar")
		}
		c, _ := Driver{}.Connect(ctx, e.Cfg)
		e.Pedido()
		for _, o := range []struct {
			c      string
			v      any
			quiero string
		}{{"nivel_sala_1_fader", 0.75, `"Nivel Sala" set level 1 0.00`}, {"nivel_sala_1_fader", 1.0, `set level 1 6.00`}, {"nivel_sala_1_fader", 0, `set level 1 -100.00`},
			{"nivel_sala_2_mute_off", nil, `"Nivel Sala" set mute 2 false`}, {"preset_1001", nil, "DEVICE recallPreset 1001"}, {"preset_1001_save", nil, "DEVICE savePreset 1001"}} {
			_, err := c.Do(ctx, o.c, map[string]any{"value": o.v})
			ped := e.Pedido()
			if err != nil || !strings.Contains(ped[len(ped)-1], o.quiero) {
				t.Errorf("%s = %q (%v)", o.c, ped, err)
			}
		}
		if st, _ := c.Status(ctx); st["nivel_sala_1_fader"] != 0.75 || st["nivel_sala_2_fader"] != 0.0 || st["nivel_sala_1_mute"] != true {
			t.Errorf("estado = %v", st)
		}
	}
}
