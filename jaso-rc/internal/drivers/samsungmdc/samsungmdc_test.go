package samsungmdc

import (
	"bytes"
	"context"
	"net"
	"strconv"
	"testing"
	"time"

	"jaso-rc/internal/drivers"
)

func TestBuildFrame(t *testing.T) {
	cases := []struct {
		name string
		cmd  byte
		id   byte
		data []byte
		want []byte
	}{
		// Ejemplos documentados de MDC para el Display ID 1.
		{"power on id 1", 0x11, 0x01, []byte{0x01}, []byte{0xAA, 0x11, 0x01, 0x01, 0x01, 0x14}},
		{"power off id 1", 0x11, 0x01, []byte{0x00}, []byte{0xAA, 0x11, 0x01, 0x01, 0x00, 0x13}},
		// Consulta: sin datos, Len = 0.
		{"power query id 1", 0x11, 0x01, nil, []byte{0xAA, 0x11, 0x01, 0x00, 0x12}},
		{"mute on id 1", 0x13, 0x01, []byte{0x01}, []byte{0xAA, 0x13, 0x01, 0x01, 0x01, 0x16}},
		{"mute off id 1", 0x13, 0x01, []byte{0x00}, []byte{0xAA, 0x13, 0x01, 0x01, 0x00, 0x15}},
		{"hdmi1 id 1", 0x14, 0x01, []byte{0x21}, []byte{0xAA, 0x14, 0x01, 0x01, 0x21, 0x37}},
		{"volumen 50 id 1", 0x12, 0x01, []byte{0x32}, []byte{0xAA, 0x12, 0x01, 0x01, 0x32, 0x46}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := buildFrame(c.cmd, c.id, c.data); !bytes.Equal(got, c.want) {
				t.Fatalf("buildFrame = % X, quería % X", got, c.want)
			}
		})
	}
}

// TestChecksumAcarreo fija el caso que distingue a MDC de SICP: el checksum es
// una suma módulo 256, no un XOR, y el dígito alto del acarreo se descarta.
// 11+FE+01+01 = 0x111 → 0x11.
func TestChecksumAcarreo(t *testing.T) {
	if got := checksum([]byte{0x11, 0xFE, 0x01, 0x01}); got != 0x11 {
		t.Fatalf("checksum con acarreo = %#x, quería 0x11", got)
	}
	// La trama completa de encendido por broadcast (ID 0xFE).
	got := buildFrame(0x11, 0xFE, []byte{0x01})
	want := []byte{0xAA, 0x11, 0xFE, 0x01, 0x01, 0x11}
	if !bytes.Equal(got, want) {
		t.Fatalf("power_on broadcast = % X, quería % X", got, want)
	}
	// Y la de apagado: 11+FE+01+00 = 0x110 → 0x10.
	got = buildFrame(0x11, 0xFE, []byte{0x00})
	want = []byte{0xAA, 0x11, 0xFE, 0x01, 0x00, 0x10}
	if !bytes.Equal(got, want) {
		t.Fatalf("power_off broadcast = % X, quería % X", got, want)
	}
}

func TestChecksum(t *testing.T) {
	if got := checksum([]byte{0x11, 0x01, 0x01, 0x01}); got != 0x14 {
		t.Fatalf("checksum = %#x, quería 0x14", got)
	}
	if got := checksum(nil); got != 0x00 {
		t.Fatalf("checksum(nil) = %#x, quería 0", got)
	}
}

func TestParseBody(t *testing.T) {
	cases := []struct {
		in       string
		wantCmd  byte
		wantData []byte
	}{
		{"11 01", 0x11, []byte{0x01}},
		{"1101", 0x11, []byte{0x01}}, // bytes pegados
		{"14 21", 0x14, []byte{0x21}},
		{"ac 0d", 0xAC, []byte{0x0D}}, // minúsculas
		{"11", 0x11, nil},             // consulta, sin datos
		{"  11   01  ", 0x11, []byte{0x01}},
	}
	for _, c := range cases {
		b, err := parseBody(c.in)
		if err != nil {
			t.Errorf("parseBody(%q): %v", c.in, err)
			continue
		}
		if b.cmd != c.wantCmd {
			t.Errorf("parseBody(%q).cmd = %#x, quería %#x", c.in, b.cmd, c.wantCmd)
		}
		data, err := b.resolve(nil)
		if err != nil {
			t.Errorf("resolve(%q): %v", c.in, err)
			continue
		}
		if !bytes.Equal(data, c.wantData) {
			t.Errorf("parseBody(%q).data = % X, quería % X", c.in, data, c.wantData)
		}
	}
}

func TestParseBodyInvalido(t *testing.T) {
	for _, in := range []string{"", "   ", "zz", "11 zz", "1", "%v 01"} {
		if _, err := parseBody(in); err == nil {
			t.Errorf("parseBody(%q) debería fallar", in)
		}
	}
}

func TestResolveHueco(t *testing.T) {
	b, err := parseBody("12 %v")
	if err != nil {
		t.Fatal(err)
	}
	// 'value' es decimal: 50 → 0x32, no 0x50.
	data, err := b.resolve(map[string]any{"value": 50})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, []byte{0x32}) {
		t.Fatalf("volumen 50 = % X, quería 32", data)
	}
	// Llega como texto (así viene de la query string).
	if data, err = b.resolve(map[string]any{"value": "100"}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, []byte{0x64}) {
		t.Fatalf("volumen 100 = % X, quería 64", data)
	}
	// Sin 'value'.
	if _, err := b.resolve(nil); err == nil {
		t.Fatal("un comando con hueco y sin 'value' debería fallar")
	}
	// Fuera del rango del volumen (máx. 0x64 = 100).
	if _, err := b.resolve(map[string]any{"value": 101}); err == nil {
		t.Fatal("volumen 101 debería fallar")
	}
	if _, err := b.resolve(map[string]any{"value": -1}); err == nil {
		t.Fatal("volumen negativo debería fallar")
	}
	if _, err := b.resolve(map[string]any{"value": "alto"}); err == nil {
		t.Fatal("'value' no numérico debería fallar")
	}
}

func TestParseResponse(t *testing.T) {
	// ACK a power_on del display 1: AA FF 01 03 41 11 01 <chk>.
	data := []byte{respACK, 0x11, 0x01}
	ack := buildResponse(0x01, data)
	r, err := parseResponse(ack)
	if err != nil {
		t.Fatalf("parseResponse(ACK): %v", err)
	}
	if !r.ack || r.cmd != 0x11 || !bytes.Equal(r.val, []byte{0x01}) {
		t.Fatalf("ACK mal parseado: %+v", r)
	}

	// NAK: mismo formato con 'N'.
	nak := buildResponse(0x01, []byte{respNAK, 0x11, 0x03})
	r, err = parseResponse(nak)
	if err != nil {
		t.Fatalf("parseResponse(NAK): %v", err)
	}
	if r.ack {
		t.Fatal("una respuesta 'N' no debería marcarse como ACK")
	}
	if r.cmd != 0x11 {
		t.Fatalf("NAK.cmd = %#x, quería 0x11", r.cmd)
	}
}

func TestParseResponseInvalida(t *testing.T) {
	valida := buildResponse(0x01, []byte{respACK, 0x11, 0x01})

	corrupta := append([]byte(nil), valida...)
	corrupta[len(corrupta)-1] ^= 0xFF // checksum roto
	if _, err := parseResponse(corrupta); err == nil {
		t.Fatal("un checksum incorrecto debería fallar")
	}

	sinCabecera := append([]byte(nil), valida...)
	sinCabecera[0] = 0x00
	if _, err := parseResponse(sinCabecera); err == nil {
		t.Fatal("una respuesta sin cabecera 0xAA debería fallar")
	}

	rara := buildResponse(0x01, []byte{'X', 0x11, 0x01})
	if _, err := parseResponse(rara); err == nil {
		t.Fatal("una respuesta sin ACK/NAK debería fallar")
	}

	if _, err := parseResponse(valida[:3]); err == nil {
		t.Fatal("una respuesta truncada debería fallar")
	}
	if _, err := parseResponse(nil); err == nil {
		t.Fatal("una respuesta vacía debería fallar")
	}
}

func TestConnectValidaHex(t *testing.T) {
	_, err := Driver{}.Connect(context.Background(), drivers.DeviceConfig{
		Host:     "127.0.0.1",
		Commands: map[string]string{"malo": "zz"},
	})
	if err == nil {
		t.Fatal("Connect debería rechazar un cuerpo hex inválido")
	}
}

func TestConnectValidaConfig(t *testing.T) {
	ok := map[string]string{"power_on": "11 01"}
	cases := []struct {
		name string
		cfg  drivers.DeviceConfig
	}{
		{"sin host", drivers.DeviceConfig{Commands: ok}},
		{"transporte no tcp", drivers.DeviceConfig{Host: "h", Transport: "udp", Commands: ok}},
		{"monitor_id fuera de rango", drivers.DeviceConfig{Host: "h", MonitorID: 256, Commands: ok}},
	}
	for _, c := range cases {
		if _, err := (Driver{}).Connect(context.Background(), c.cfg); err == nil {
			t.Errorf("%s: se esperaba error de validación", c.name)
		}
	}
}

// TestConnectDisplayIDPorDefecto comprueba que un equipo sin monitor_id habla por
// broadcast (0xFE), y que fijarlo lo respeta.
func TestConnectDisplayIDPorDefecto(t *testing.T) {
	cn, err := Driver{}.Connect(context.Background(), drivers.DeviceConfig{
		Host: "h", Commands: map[string]string{"power_on": "11 01"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := cn.(*conn).displayID; got != 0xFE {
		t.Fatalf("display id por defecto = %#x, quería 0xFE", got)
	}
	cn, err = Driver{}.Connect(context.Background(), drivers.DeviceConfig{
		Host: "h", MonitorID: 3, Commands: map[string]string{"power_on": "11 01"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := cn.(*conn).displayID; got != 0x03 {
		t.Fatalf("display id = %#x, quería 0x03", got)
	}
}

// buildResponse monta una respuesta MDC bien formada (con su checksum) para los
// tests y para el display simulado.
func buildResponse(displayID byte, data []byte) []byte {
	resp := make([]byte, 0, len(data)+5)
	resp = append(resp, header, respHeader, displayID, byte(len(data)))
	resp = append(resp, data...)
	return append(resp, checksum(resp[1:]))
}

// fakeDisplay levanta un display MDC simulado: acepta conexiones, valida el
// checksum de la trama recibida y responde con un ACK al comando pedido. Devuelve
// su dirección y un canal con las tramas que va recibiendo.
func fakeDisplay(t *testing.T, val []byte) (host string, port int, received chan []byte) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	received = make(chan []byte, 4)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				buf := make([]byte, 64)
				n, err := c.Read(buf)
				if err != nil || n < 5 {
					return
				}
				frame := append([]byte(nil), buf[:n]...)
				received <- frame
				// Un display real ignora la trama si el checksum no cuadra.
				length := int(frame[3])
				if n < length+5 || frame[n-1] != checksum(frame[1:n-1]) {
					return
				}
				// Responde ACK al comando recibido, con el mismo Display ID.
				data := append([]byte{respACK, frame[1]}, val...)
				_, _ = c.Write(buildResponse(frame[2], data))
			}()
		}
	}()

	hostStr, portStr, _ := net.SplitHostPort(ln.Addr().String())
	p, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatal(err)
	}
	return hostStr, p, received
}

// TestDoContraDisplaySimulado es la prueba de punta a punta: el driver monta la
// trama, el display simulado le valida el checksum y contesta ACK.
func TestDoContraDisplaySimulado(t *testing.T) {
	host, port, received := fakeDisplay(t, []byte{0x01})

	cn, err := Driver{}.Connect(context.Background(), drivers.DeviceConfig{
		ID: "display-sala", Host: host, Port: port, MonitorID: 1, TimeoutMS: 2000,
		Commands: map[string]string{
			"power_on":   "11 01",
			"volume_set": "12 %v",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cn.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	res, err := cn.Do(ctx, "power_on", nil)
	if err != nil {
		t.Fatalf("Do(power_on): %v", err)
	}
	if res.Raw != "ACK 01" {
		t.Fatalf("Raw = %q, quería \"ACK 01\"", res.Raw)
	}
	got := <-received
	want := []byte{0xAA, 0x11, 0x01, 0x01, 0x01, 0x14}
	if !bytes.Equal(got, want) {
		t.Fatalf("trama enviada = % X, quería % X", got, want)
	}

	// Comando parametrizado: value=50 decimal debe viajar como 0x32.
	if _, err := cn.Do(ctx, "volume_set", map[string]any{"value": 50}); err != nil {
		t.Fatalf("Do(volume_set): %v", err)
	}
	got = <-received
	want = []byte{0xAA, 0x12, 0x01, 0x01, 0x32, 0x46}
	if !bytes.Equal(got, want) {
		t.Fatalf("trama de volumen = % X, quería % X", got, want)
	}

	// Comando no configurado.
	if _, err := cn.Do(ctx, "nope", nil); err == nil {
		t.Fatal("un comando no configurado debería fallar")
	}
}

// TestStatusContraDisplaySimulado comprueba que Status traduce el valor de la
// consulta de encendido, y que un display inalcanzable no es un error.
func TestStatusContraDisplaySimulado(t *testing.T) {
	host, port, received := fakeDisplay(t, []byte{0x01}) // power = on

	cn, err := Driver{}.Connect(context.Background(), drivers.DeviceConfig{
		ID: "display-sala", Host: host, Port: port, MonitorID: 1, TimeoutMS: 2000,
		Commands: map[string]string{"power_on": "11 01"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cn.Close()

	st, err := cn.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if st["reachable"] != true || st["power"] != "on" {
		t.Fatalf("Status = %+v, quería reachable:true power:on", st)
	}
	// La consulta va sin datos (Len = 0).
	got := <-received
	want := []byte{0xAA, 0x11, 0x01, 0x00, 0x12}
	if !bytes.Equal(got, want) {
		t.Fatalf("trama de consulta = % X, quería % X", got, want)
	}

	// Un display que no responde: alcanzable=false, pero sin error de sistema.
	cn, err = Driver{}.Connect(context.Background(), drivers.DeviceConfig{
		ID: "muerto", Host: "127.0.0.1", Port: 1, TimeoutMS: 300,
		Commands: map[string]string{"power_on": "11 01"},
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err = cn.Status(context.Background())
	if err != nil {
		t.Fatalf("Status de un display caído no debería devolver error: %v", err)
	}
	if st["reachable"] != false {
		t.Fatalf("Status = %+v, quería reachable:false", st)
	}
}

// TestDoNAK comprueba que un rechazo del display llega como error al usuario.
func TestDoNAK(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		buf := make([]byte, 64)
		if _, err := c.Read(buf); err != nil {
			return
		}
		_, _ = c.Write(buildResponse(0x01, []byte{respNAK, 0x11, 0x03}))
	}()

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)
	cn, err := Driver{}.Connect(context.Background(), drivers.DeviceConfig{
		ID: "d", Host: host, Port: port, MonitorID: 1, TimeoutMS: 2000,
		Commands: map[string]string{"power_on": "11 01"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cn.Do(context.Background(), "power_on", nil); err == nil {
		t.Fatal("un NAK del display debería devolver error")
	}
}
