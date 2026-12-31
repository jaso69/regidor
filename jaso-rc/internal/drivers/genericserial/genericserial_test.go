package genericserial

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"go.bug.st/serial"

	"jaso-rc/internal/drivers"
)

func TestBuildModeDefaults(t *testing.T) {
	m, err := buildMode(drivers.DeviceConfig{Baud: 9600})
	if err != nil {
		t.Fatal(err)
	}
	if m.BaudRate != 9600 || m.DataBits != 8 || m.Parity != serial.NoParity || m.StopBits != serial.OneStopBit {
		t.Fatalf("defaults inesperados: %+v", m)
	}
}

func TestBuildModeExplicit(t *testing.T) {
	m, err := buildMode(drivers.DeviceConfig{Baud: 115200, DataBits: 7, Parity: "even", StopBits: 2})
	if err != nil {
		t.Fatal(err)
	}
	if m.DataBits != 7 || m.Parity != serial.EvenParity || m.StopBits != serial.TwoStopBits {
		t.Fatalf("modo explícito mal traducido: %+v", m)
	}
}

func TestBuildModeInvalid(t *testing.T) {
	if _, err := buildMode(drivers.DeviceConfig{Baud: 9600, Parity: "mark"}); err == nil {
		t.Fatal("parity inválido debería fallar")
	}
	if _, err := buildMode(drivers.DeviceConfig{Baud: 9600, StopBits: 3}); err == nil {
		t.Fatal("stop_bits inválido debería fallar")
	}
}

func TestConnectValidation(t *testing.T) {
	cases := []drivers.DeviceConfig{
		{Transport: "tcp", SerialPort: "/dev/ttyUSB0", Baud: 9600}, // transporte no serial
		{Transport: "serial", Baud: 9600},                          // sin puerto
		{Transport: "serial", SerialPort: "/dev/ttyUSB0"},          // sin baud
	}
	for i, c := range cases {
		if _, err := (Driver{}).Connect(context.Background(), c); err == nil {
			t.Fatalf("caso %d: se esperaba error de validación", i)
		}
	}
}

// TestSerialEndToEnd abre un par de PTYs enlazados con socat, deja un responder
// haciendo eco de "ACK\r" en un extremo y comprueba que el driver, en el otro
// extremo, envía el comando y recibe la respuesta. Es el equivalente serie a la
// prueba con `nc` de los drivers de red.
func TestSerialEndToEnd(t *testing.T) {
	if _, err := exec.LookPath("socat"); err != nil {
		t.Skip("socat no disponible")
	}
	dir := t.TempDir()
	portA := filepath.Join(dir, "ttyA")
	portB := filepath.Join(dir, "ttyB")

	cmd := exec.Command("socat",
		"pty,raw,echo=0,link="+portA,
		"pty,raw,echo=0,link="+portB)
	if err := cmd.Start(); err != nil {
		t.Fatalf("arrancando socat: %v", err)
	}
	defer func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() }()

	// Espera a que socat cree ambos enlaces.
	waitFor(t, portA)
	waitFor(t, portB)

	// Responder: abre el extremo B, lee lo que llegue y contesta "ACK\r".
	resp, err := serial.Open(portB, &serial.Mode{BaudRate: 9600})
	if err != nil {
		t.Fatalf("abriendo responder: %v", err)
	}
	defer resp.Close()
	go func() {
		buf := make([]byte, 64)
		for {
			n, err := resp.Read(buf)
			if err != nil {
				return
			}
			if n > 0 {
				_, _ = resp.Write([]byte("ACK\r"))
			}
		}
	}()

	// Driver bajo prueba en el extremo A.
	conn, err := (Driver{}).Connect(context.Background(), drivers.DeviceConfig{
		ID: "matriz", Transport: "serial", SerialPort: portA, Baud: 9600,
		TimeoutMS: 1000,
		Commands:  map[string]string{"route": "SW 01,03\r"},
	})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close()

	res, err := conn.Do(context.Background(), "route", nil)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	if res.Raw != "ACK\r" {
		t.Fatalf("respuesta inesperada: %q", res.Raw)
	}

	// Comando no configurado.
	if _, err := conn.Do(context.Background(), "nope", nil); err == nil {
		t.Fatal("comando no configurado debería fallar")
	}
}

func waitFor(t *testing.T, path string) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if _, err := serial.GetPortsList(); err == nil {
			if fileExists(path) {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("el enlace %s no apareció", path)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
