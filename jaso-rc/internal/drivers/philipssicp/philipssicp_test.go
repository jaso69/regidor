package philipssicp

import (
	"bytes"
	"context"
	"net"
	"testing"
	"time"

	"jaso-rc/internal/drivers"
)

func TestBuildFrame(t *testing.T) {
	// Power Off (Data = 18 01), Monitor ID 1 → paquete documentado en SICP:
	// 06 01 00 18 01 1E (checksum XOR = 0x1E).
	got := buildFrame(0x01, []byte{0x18, 0x01})
	want := []byte{0x06, 0x01, 0x00, 0x18, 0x01, 0x1E}
	if !bytes.Equal(got, want) {
		t.Fatalf("buildFrame = % X, quería % X", got, want)
	}
}

func TestBuildFramePowerOn(t *testing.T) {
	// Power On (Data = 18 02): 06 01 00 18 02 1D.
	got := buildFrame(0x01, []byte{0x18, 0x02})
	want := []byte{0x06, 0x01, 0x00, 0x18, 0x02, 0x1D}
	if !bytes.Equal(got, want) {
		t.Fatalf("buildFrame = % X, quería % X", got, want)
	}
}

func TestChecksum(t *testing.T) {
	if got := checksum([]byte{0x06, 0x01, 0x00, 0x18, 0x01}); got != 0x1E {
		t.Fatalf("checksum = %#x, quería 0x1E", got)
	}
}

func TestParseBody(t *testing.T) {
	cases := map[string][]byte{
		"18 02": {0x18, 0x02},
		"ac0d":  {0xAC, 0x0D},
		"AC 0D": {0xAC, 0x0D},
		"56":    {0x56},
	}
	for in, want := range cases {
		got, err := parseBody(in)
		if err != nil {
			t.Errorf("parseBody(%q) error: %v", in, err)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("parseBody(%q) = % X, quería % X", in, got, want)
		}
	}
	if _, err := parseBody("zz"); err == nil {
		t.Error("parseBody(\"zz\") debería fallar (hex inválido)")
	}
	if _, err := parseBody("1"); err == nil {
		t.Error("parseBody(\"1\") debería fallar (longitud impar)")
	}
}

func TestControlReport(t *testing.T) {
	ack := []byte{0x06, 0x01, 0x00, 0x00, 0x06, 0x01}
	if code, ok := controlReport(ack); !ok || code != respACK {
		t.Fatalf("controlReport(ACK) = %#x, %v", code, ok)
	}
	// Get-report (Data[0] != 0x00) no es un report de control.
	getResp := []byte{0x06, 0x01, 0x00, 0x19, 0x02, 0x1C}
	if _, ok := controlReport(getResp); ok {
		t.Fatal("un get-report no debería interpretarse como report de control")
	}
}

func TestConnectValidatesHex(t *testing.T) {
	_, err := Driver{}.Connect(context.Background(), drivers.DeviceConfig{
		Host:     "127.0.0.1",
		Commands: map[string]string{"malo": "zz"},
	})
	if err == nil {
		t.Fatal("Connect debería rechazar un cuerpo hex inválido")
	}
}

// TestDoAgainstFakeDisplay levanta un servidor TCP que responde ACK y comprueba
// que Do monta el marco correcto y acepta la respuesta.
func TestDoAgainstFakeDisplay(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	received := make(chan []byte, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		buf := make([]byte, 64)
		n, _ := c.Read(buf)
		received <- append([]byte(nil), buf[:n]...)
		// Responde ACK: 06 01 00 00 06 <cksum>.
		ack := buildFrame(0x01, []byte{0x00, 0x06})
		_, _ = c.Write(ack)
	}()

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	var port int
	if _, err := fmtSscan(portStr, &port); err != nil {
		t.Fatal(err)
	}
	cn, err := Driver{}.Connect(context.Background(), drivers.DeviceConfig{
		ID: "test", Host: host, Port: port,
		Commands: map[string]string{"power_on": "18 02"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	res, err := cn.Do(ctx, "power_on", nil)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	if res.Raw != "ACK" {
		t.Fatalf("Raw = %q, quería ACK", res.Raw)
	}
	got := <-received
	want := []byte{0x06, 0x01, 0x00, 0x18, 0x02, 0x1D}
	if !bytes.Equal(got, want) {
		t.Fatalf("marco enviado = % X, quería % X", got, want)
	}
}

// fmtSscan evita importar strconv/fmt.Sscan directamente en varios sitios.
func fmtSscan(s string, p *int) (int, error) {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, &net.AddrError{Err: "puerto no numérico", Addr: s}
		}
		n = n*10 + int(r-'0')
	}
	*p = n
	return 1, nil
}
