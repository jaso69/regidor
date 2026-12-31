package pjlink

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"net"
	"strings"
	"testing"

	"jaso-rc/internal/drivers"
)

func TestParseResponse(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"%1POWR=OK", "OK", false},
		{"%1POWR=1", "1", false},
		{"%1INPT=31", "31", false},
		{"%1POWR=ERR1", "", true},
		{"%1POWR=ERR3", "", true},
		{"PJLINK ERRA", "", true},
		{"basura sin igual", "", true},
	}
	for _, c := range cases {
		got, err := parseResponse(c.in)
		if (err != nil) != c.wantErr {
			t.Errorf("parseResponse(%q): err=%v, wantErr=%v", c.in, err, c.wantErr)
		}
		if got != c.want {
			t.Errorf("parseResponse(%q)=%q, want %q", c.in, got, c.want)
		}
	}
}

func TestDecodeHelpers(t *testing.T) {
	if got := decodePower("1"); got != "on" {
		t.Errorf("decodePower(1)=%q, want on", got)
	}
	if got := decodePower("3"); got != "warmup" {
		t.Errorf("decodePower(3)=%q, want warmup", got)
	}
	errs := decodeErrors("020100")
	if errs["fan"] != "ok" || errs["lamp"] != "error" || errs["temperature"] != "ok" || errs["cover"] != "warning" {
		t.Errorf("decodeErrors mal: %v", errs)
	}
}

// fakeProjector arranca un proyector PJLink de mentira que valida la contraseña
// y responde a un único comando. Devuelve el driver ya conectado a él.
func fakeProjector(t *testing.T, password string, respond func(cmd string) string) drivers.Conn {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })

	const seed = "abcdef01"
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				if password == "" {
					fmt.Fprint(c, "PJLINK 0\r")
				} else {
					fmt.Fprintf(c, "PJLINK 1 %s\r", seed)
				}
				buf := make([]byte, 256)
				n, _ := c.Read(buf)
				line := strings.TrimRight(string(buf[:n]), "\r\n")
				if password != "" {
					if len(line) < 32 {
						fmt.Fprint(c, "PJLINK ERRA\r")
						return
					}
					want := md5.Sum([]byte(seed + password))
					if line[:32] != hex.EncodeToString(want[:]) {
						fmt.Fprint(c, "PJLINK ERRA\r")
						return
					}
					line = line[32:]
				}
				cmd := strings.TrimPrefix(line, "%1")
				if i := strings.IndexByte(cmd, ' '); i >= 0 {
					cmd = cmd[:i]
				}
				fmt.Fprintf(c, "%%1%s=%s\r", cmd, respond(cmd))
			}()
		}
	}()

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	var port int
	fmt.Sscanf(portStr, "%d", &port)
	conn, err := Driver{}.Connect(context.Background(), drivers.DeviceConfig{
		ID:        "test",
		Host:      host,
		Port:      port,
		Transport: "tcp",
		TimeoutMS: 2000,
		Password:  password,
		Commands:  map[string]string{"on": "POWR 1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

func TestDoNoAuth(t *testing.T) {
	conn := fakeProjector(t, "", func(string) string { return "OK" })
	res, err := conn.Do(context.Background(), "on", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Raw != "OK" {
		t.Errorf("raw=%q, want OK", res.Raw)
	}
}

func TestDoWithAuth(t *testing.T) {
	conn := fakeProjector(t, "secreto", func(string) string { return "OK" })
	res, err := conn.Do(context.Background(), "on", nil)
	if err != nil {
		t.Fatalf("auth correcta debería funcionar: %v", err)
	}
	if res.Raw != "OK" {
		t.Errorf("raw=%q, want OK", res.Raw)
	}
}

func TestAuthRejectedWrongPassword(t *testing.T) {
	// El proyector espera "secreto"; el driver está configurado con "mala".
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	const seed = "abcdef01"
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				fmt.Fprintf(c, "PJLINK 1 %s\r", seed)
				buf := make([]byte, 256)
				n, _ := c.Read(buf)
				line := strings.TrimRight(string(buf[:n]), "\r\n")
				want := md5.Sum([]byte(seed + "secreto"))
				if len(line) < 32 || line[:32] != hex.EncodeToString(want[:]) {
					fmt.Fprint(c, "PJLINK ERRA\r")
					return
				}
				fmt.Fprint(c, "%1POWR=OK\r")
			}()
		}
	}()
	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	var port int
	fmt.Sscanf(portStr, "%d", &port)
	conn, _ := Driver{}.Connect(context.Background(), drivers.DeviceConfig{
		Host: host, Port: port, Transport: "tcp", TimeoutMS: 2000,
		Password: "mala", Commands: map[string]string{"on": "POWR 1"},
	})
	_, err = conn.Do(context.Background(), "on", nil)
	if err == nil || !strings.Contains(err.Error(), "rechazada") {
		t.Errorf("esperaba error de auth rechazada, got %v", err)
	}
}

func TestAuthRequiredButNoPassword(t *testing.T) {
	// Proyector que exige auth, pero el driver no tiene contraseña configurada.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); fmt.Fprint(c, "PJLINK 1 abcdef01\r") }()
		}
	}()
	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	var port int
	fmt.Sscanf(portStr, "%d", &port)
	conn, _ := Driver{}.Connect(context.Background(), drivers.DeviceConfig{
		Host: host, Port: port, Transport: "tcp", TimeoutMS: 2000,
		Password: "", Commands: map[string]string{"on": "POWR 1"},
	})
	_, err = conn.Do(context.Background(), "on", nil)
	if err == nil || !strings.Contains(err.Error(), "contraseña") {
		t.Errorf("esperaba error por falta de contraseña, got %v", err)
	}
}
