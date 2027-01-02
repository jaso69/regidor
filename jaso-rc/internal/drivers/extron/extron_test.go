package extron

import (
	"bufio"
	"context"
	"maps"
	"strings"
	"testing"

	"jaso-rc/internal/drivers/pruebas"
)

// una orden SIS acaba en su letra o signo; las de Escape, en CR.
func orden(r *bufio.Reader) (string, error) {
	s := ""
	for {
		b, err := r.ReadByte()
		if err != nil {
			return "", err
		}
		s += string(rune(b))
		if s[0] == 0x1b && b == '\r' || s[0] != 0x1b && strings.ContainsRune("!%$B.,\r", rune(b)) {
			return s, nil
		}
	}
}

func TestMatriz(t *testing.T) {
	e := pruebas.TCP(t, Name, "\r\n(c) Copyright 2024, Extron Electronics, DTP CrossPoint 84\r\nPassword:", orden, func(o string) string {
		switch o {
		case "secreta\r":
			return "\r\nLogin Administrator\r\n"
		case "3*1!":
			return "Out1 In3 All\r\n"
		case "4,":
			return "Spr04\r\n"
		case "1B":
			return "1\r\n"
		case "2B":
			return "0\r\n"
		case "1%":
			return "3\r\n"
		case "\x1b1NI\r":
			return "Atril\r\n"
		case "\x1b1NO\r":
			return "Pantalla\r\n"
		case "\x1b2NI\r":
			return "\r\n"
		}
		return "E12\r\n"
	})
	ctx := context.Background()
	e.Cfg.Commands = map[string]string{"out1_in3": "3*1!", "out1_in2": "2*1!", "mal": "3*9!", "preset_4_save": "4,",
		"blank1_on": "1*1B", "blank1_off": "1*0B", "blank2_on": "2*1B", "blank2_off": "2*0B", "blank3_on": "3*1B"}
	sin, _ := Driver{}.Connect(ctx, e.Cfg)
	if _, err := sin.Do(ctx, "out1_in3", nil); err == nil || !strings.Contains(err.Error(), "contraseña") {
		t.Errorf("sin contraseña: %v", err)
	}
	e.Cfg.Password = "secreta"
	c, _ := Driver{}.Connect(ctx, e.Cfg)
	if r, err := c.Do(ctx, "out1_in3", nil); err != nil || r.Raw != "Out1 In3 All" {
		t.Errorf("%v %v", r, err)
	}
	if r, err := c.Do(ctx, "preset_4_save", nil); err != nil || r.Raw != "Spr04" {
		t.Errorf("grabar: %v %v", r, err)
	}
	if _, err := c.Do(ctx, "mal", nil); err == nil || !strings.Contains(err.Error(), "salida no existe") {
		t.Errorf("error del equipo: %v", err)
	}
	if st, _ := c.Status(ctx); st["out1_in3"] != true || st["out1_in2"] != false {
		t.Errorf("estado = %v", st)
	} else if _, hay := st["blank3_on"]; hay || st["blank1_on"] != true || st["blank1_off"] != false || st["blank2_on"] != false || st["blank2_off"] != true {
		t.Errorf("tapadas = %v", st)
	}
	n, err := Driver{}.PointNames(ctx, e.Cfg)
	if err != nil || !maps.Equal(n, map[string]string{"in1": "Atril", "in2": "", "out1": "Pantalla"}) {
		t.Errorf("nombres = %v %v", n, err)
	}
}
