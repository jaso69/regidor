package novastar

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/hex"
	"io"
	"strings"
	"testing"

	"jaso-rc/internal/drivers/pruebas"
)

// Las tramas son las del manual de NovaStar, byte a byte.
func TestTramasDelManual(t *testing.T) {
	for v, quiero := range map[string]string{
		// La línea del 100 % del manual trae 5a5b, que no es la suma de sus bytes: es una errata.
		"brightness 0":  "00555a",
		"brightness 10": "1a6f5a", // el manual redondea hacia abajo (19)
		"brightness 90": "e63b5b",
		"mode normal":   "03007056",
		"mode freeze":   "04007156",
		"mode black":    "05007256",
		"input 1 0":     "0000007e56",
		"preset 1":      "00ba56",
	} {
		b, err := trama(v, "")
		if s := hex.EncodeToString(append([]byte{}, b0(b)...)); err != nil || !strings.HasSuffix(s, quiero) {
			t.Errorf("%s = %s (%v), quería …%s", v, s, err, quiero)
		}
	}
	if s := hex.EncodeToString(montar(false, dirModelo, nil, 2)); s != "55aa0000fe000000000000000200000002005756" {
		t.Errorf("leer el modelo = %s", s)
	}
	for _, v := range []string{"mode", "mode otro", "preset 11", "input 4 0", "BLACKOUT ON", ""} {
		if _, err := trama(v, "5"); err == nil {
			t.Errorf("%q debería fallar", v)
		}
	}
}

func b0(b [][]byte) []byte {
	if len(b) == 0 {
		return nil
	}
	return b[0]
}

func TestEquipo(t *testing.T) {
	leer := func(r *bufio.Reader) (string, error) {
		cab := make([]byte, 18)
		if _, err := io.ReadFull(r, cab); err != nil {
			return "", err
		}
		n := 2
		if cab[10] == 1 {
			n += int(binary.LittleEndian.Uint16(cab[16:]))
		}
		resto := make([]byte, n)
		_, err := io.ReadFull(r, resto)
		return string(append(cab, resto...)), err
	}
	e := pruebas.TCP(t, Name, "", leer, func(o string) string {
		b := []byte(o)
		var datos []byte
		if b[10] == 0 {
			datos = make([]byte, binary.LittleEndian.Uint16(b[16:]))
			if len(datos) == 2 {
				copy(datos, []byte{0x0C, 0x62})
			} else {
				datos[2] = 1
			}
		}
		r := append([]byte{0xAA, 0x55}, b[2:16]...)
		r = binary.LittleEndian.AppendUint16(r, uint16(len(datos)))
		r = append(r, datos...)
		return string(binary.LittleEndian.AppendUint16(r, suma(r[2:])))
	})
	e.Cfg.Commands = map[string]string{"brillo": "brightness %v", "h1": "input 1 0", "h2": "input 1 1"}
	c, err := Driver{}.Connect(context.Background(), e.Cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Do(context.Background(), "brillo", map[string]any{"value": 50}); err != nil {
		t.Fatal(err)
	}
	if p := e.Pedido(); len(p) != 1 || p[0][18] != 128 {
		t.Errorf("brillo = %x", p)
	}
	st, _ := c.Status(context.Background())
	if st["reachable"] != true || st["model"] != "VX1000" || st["h1"] != false || st["h2"] != true {
		t.Errorf("estado = %v", st)
	}
}
