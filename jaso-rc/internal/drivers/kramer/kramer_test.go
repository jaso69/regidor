package kramer

import (
	"bufio"
	"context"
	"io"
	"slices"
	"strings"
	"testing"

	"jaso-rc/internal/drivers/pruebas"
)

func TestLosTresIdiomas(t *testing.T) {
	p2000 := func(r *bufio.Reader) (string, error) {
		b := make([]byte, 4)
		for {
			x, err := r.ReadByte()
			if err != nil {
				return "", err
			}
			// Un equipo del Protocolo 2000 no entiende el texto: se lo salta.
			if x == 1 || x == 3 || x == 4 || x == 5 {
				b[0] = x
				_, err := io.ReadFull(r, b[1:])
				return string(b), err
			}
		}
	}
	for _, c := range []struct {
		nombre    string
		leer      func(*bufio.Reader) (string, error)
		contestar func(string) string
		quiero    string
		graba     string
	}{
		{"route", pruebas.Hasta('\r'), func(o string) string {
			switch o {
			case "#ROUTE? 1,1\r":
				return "~01@VID 4>4\r\n~01@ROUTE 1,1,2\r\n" // con un aviso por medio
			case "#ROUTE 1,1,2\r":
				return "~01@ROUTE 1,1,2 OK\r\n"
			case "#PRST-STO 5\r":
				return "~01@PRST-STO 5 OK\r\n"
			}
			return "~01@ERR 002\r\n"
		}, "#ROUTE 1,1,2\r", "#PRST-STO 5\r"},
		{"vid", pruebas.Hasta('\r'), func(o string) string {
			switch o {
			case "#VID? 1\r", "#VID 2>1\r":
				return "~01@VID 2>1\r\n"
			case "#PRST-STO 5\r":
				return "~01@PRST-STO 5 OK\r\n"
			}
			return "~01@ERR 002\r\n"
		}, "#VID 2>1\r", "#PRST-STO 5\r"},
		{"p2000", p2000, func(o string) string {
			if o[0] == 5 {
				return "\x45\x80\x82\x81"
			}
			return string([]byte{0x40 | o[0], o[1], o[2], o[3]})
		}, "\x01\x82\x81\x81", "\x03\x85\x80\x81"},
	} {
		t.Run(c.nombre, func(t *testing.T) {
			e := pruebas.TCP(t, Name, "", c.leer, c.contestar)
			e.Cfg.Commands = map[string]string{"out1_in2": Driver{}.Cross(2, 1), "out1_in3": Driver{}.Cross(3, 1), "preset_5_save": "save 5"}
			ctx := context.Background()
			con, _ := Driver{}.Connect(ctx, e.Cfg)
			if _, err := con.Do(ctx, "out1_in2", nil); err != nil {
				t.Fatal(err)
			}
			if p := e.Pedido(); !slices.Contains(p, c.quiero) {
				t.Errorf("pedido = %q", p)
			}
			if _, err := con.Do(ctx, "preset_5_save", nil); err != nil {
				t.Fatal(err)
			}
			if p := e.Pedido(); !slices.Contains(p, c.graba) {
				t.Errorf("al grabar = %q", p)
			}
			if st, _ := con.Status(ctx); st["reachable"] != true || st["out1_in2"] != true || st["out1_in3"] != false {
				t.Errorf("estado = %v", st)
			}
		})
	}
}

func TestEtiquetas(t *testing.T) {
	e := pruebas.TCP(t, Name, "", pruebas.Hasta('\r'), func(o string) string {
		switch o {
		case "#ROUTE? 1,1\r":
			return "~01@ROUTE 1,1,2\r\n"
		case "#LABEL? 0,1\r":
			return "~01@LABEL 0,1,1,PC, sala\r\n"
		case "#LABEL? 1,1\r":
			return "~01@LABEL 1,1,1,Proyector\r\n"
		}
		return "~01@LABEL ERR 003\r\n"
	})
	n, err := Driver{}.PointNames(context.Background(), e.Cfg)
	if err != nil || len(n) != 2 || n["in1"] != "PC, sala" || n["out1"] != "Proyector" {
		t.Errorf("%v %v", n, err)
	}
	e.Cfg.Commands = map[string]string{"x": "#NADA\r"}
	c, _ := Driver{}.Connect(context.Background(), e.Cfg)
	if _, err := c.Do(context.Background(), "x", nil); err == nil || !strings.Contains(err.Error(), "ERR") {
		t.Errorf("un rechazo es un error: %v", err)
	}
}
