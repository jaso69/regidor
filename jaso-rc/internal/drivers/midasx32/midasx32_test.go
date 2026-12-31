package midasx32

import (
	"context"
	"encoding/binary"
	"math"
	"net"
	"strconv"
	"testing"

	"jaso-rc/internal/drivers"
)

func TestParseCommand(t *testing.T) {
	cases := []struct {
		spec     string
		wantAddr string
		wantN    int
		wantErr  bool
	}{
		{"/main/st/mix/on i:0", "/main/st/mix/on", 1, false},
		{"/ch/01/mix/fader f:0.5", "/ch/01/mix/fader", 1, false},
		{"/load s:scene i:%v", "/load", 2, false},
		{"/info", "/info", 0, false},
		{"/x 1 0.5 hola", "/x", 3, false}, // inferencia de tipos
		{"sin-barra", "", 0, true},
		{"", "", 0, true},
		{"/x z:1", "", 0, true},  // prefijo desconocido
		{"/x %v", "", 0, true},   // hueco sin tipo
		{"/x i:no", "", 0, true}, // entero inválido
	}
	for _, c := range cases {
		cmd, err := parseCommand(c.spec)
		if (err != nil) != c.wantErr {
			t.Errorf("parseCommand(%q): err=%v, wantErr=%v", c.spec, err, c.wantErr)
			continue
		}
		if c.wantErr {
			continue
		}
		if cmd.address != c.wantAddr {
			t.Errorf("parseCommand(%q).address=%q, want %q", c.spec, cmd.address, c.wantAddr)
		}
		if len(cmd.args) != c.wantN {
			t.Errorf("parseCommand(%q): %d args, want %d", c.spec, len(cmd.args), c.wantN)
		}
	}
}

func TestInferredTypes(t *testing.T) {
	cmd, err := parseCommand("/x 5 0.5 texto")
	if err != nil {
		t.Fatal(err)
	}
	if cmd.args[0].typ != 'i' || cmd.args[0].ival != 5 {
		t.Errorf("arg0=%+v, want int 5", cmd.args[0])
	}
	if cmd.args[1].typ != 'f' || cmd.args[1].fval != 0.5 {
		t.Errorf("arg1=%+v, want float 0.5", cmd.args[1])
	}
	if cmd.args[2].typ != 's' || cmd.args[2].sval != "texto" {
		t.Errorf("arg2=%+v, want string texto", cmd.args[2])
	}
}

func TestEncodeRoundTrip(t *testing.T) {
	cmd, err := parseCommand("/ch/01/mix/fader f:0.5")
	if err != nil {
		t.Fatal(err)
	}
	packet, err := cmd.encode(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(packet)%4 != 0 {
		t.Errorf("paquete no alineado a 4 bytes: %d", len(packet))
	}
	addr, args, err := parseMessage(packet)
	if err != nil {
		t.Fatal(err)
	}
	if addr != "/ch/01/mix/fader" {
		t.Errorf("addr=%q", addr)
	}
	if len(args) != 1 {
		t.Fatalf("%d args, want 1", len(args))
	}
	if f, ok := args[0].(float32); !ok || f != 0.5 {
		t.Errorf("arg0=%v (%T), want float32 0.5", args[0], args[0])
	}
}

func TestEncodePlaceholder(t *testing.T) {
	cmd, err := parseCommand("/main/st/mix/fader f:%v")
	if err != nil {
		t.Fatal(err)
	}
	// Sin 'value' debe fallar.
	if _, err := cmd.encode(nil); err == nil {
		t.Error("esperaba error sin 'value'")
	}
	// Con 'value' (string, como llega por query) debe codificar el float.
	packet, err := cmd.encode(map[string]any{"value": "0.75"})
	if err != nil {
		t.Fatal(err)
	}
	_, args, err := parseMessage(packet)
	if err != nil {
		t.Fatal(err)
	}
	if f := args[0].(float32); f != 0.75 {
		t.Errorf("fader=%v, want 0.75", f)
	}
}

func TestConnectRejectsTCP(t *testing.T) {
	_, err := Driver{}.Connect(context.Background(), drivers.DeviceConfig{
		Host: "1.2.3.4", Transport: "tcp", Commands: map[string]string{"x": "/a i:1"},
	})
	if err == nil {
		t.Fatal("esperaba rechazo de transport tcp")
	}
}

func TestConnectValidatesCommands(t *testing.T) {
	_, err := Driver{}.Connect(context.Background(), drivers.DeviceConfig{
		Host: "1.2.3.4", Commands: map[string]string{"malo": "sin-barra"},
	})
	if err == nil {
		t.Fatal("esperaba rechazo de comando inválido")
	}
}

// fakeMixer arranca un servidor UDP OSC de mentira que responde a "/info" y hace
// eco de cualquier "set" recibido en un canal para poder inspeccionarlo.
func fakeMixer(t *testing.T) (drivers.Conn, <-chan []byte) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })

	received := make(chan []byte, 4)
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			msg := append([]byte(nil), buf[:n]...)
			received <- msg
			addr, _, _ := parseMessage(msg)
			if addr == "/info" {
				reply := appendOSCString(nil, "/info")
				reply = appendOSCString(reply, ",ssss")
				reply = appendOSCString(reply, "V2.05")
				reply = appendOSCString(reply, "osc-server")
				reply = appendOSCString(reply, "X32")
				reply = appendOSCString(reply, "2.12")
				pc.WriteTo(reply, from)
			}
		}
	}()

	host, portStr, _ := net.SplitHostPort(pc.LocalAddr().String())
	port, _ := strconv.Atoi(portStr)
	conn, err := Driver{}.Connect(context.Background(), drivers.DeviceConfig{
		ID:        "mesa",
		Host:      host,
		Port:      port,
		Transport: "udp",
		TimeoutMS: 1000,
		Commands: map[string]string{
			"main_fader": "/main/st/mix/fader f:%v",
			"main_mute":  "/main/st/mix/on i:0",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return conn, received
}

func TestDoSetFader(t *testing.T) {
	conn, received := fakeMixer(t)
	res, err := conn.Do(context.Background(), "main_fader", map[string]any{"value": "0.5"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Raw != "OK" {
		t.Errorf("raw=%q, want OK", res.Raw)
	}
	msg := <-received
	addr, args, err := parseMessage(msg)
	if err != nil {
		t.Fatal(err)
	}
	if addr != "/main/st/mix/fader" {
		t.Errorf("addr=%q", addr)
	}
	if f := args[0].(float32); f != 0.5 {
		t.Errorf("fader=%v, want 0.5", f)
	}
}

func TestStatus(t *testing.T) {
	conn, _ := fakeMixer(t)
	st, err := conn.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st["reachable"] != true {
		t.Errorf("reachable=%v, want true", st["reachable"])
	}
	if st["model"] != "X32" {
		t.Errorf("model=%v, want X32", st["model"])
	}
	if st["firmware"] != "2.12" {
		t.Errorf("firmware=%v, want 2.12", st["firmware"])
	}
}

// Comprobación de que un float conocido se codifica en el hex esperado del doc.
func TestFloatEncoding(t *testing.T) {
	got := binary.BigEndian.Uint32(appendFloat32(nil, 0.5))
	if got != 0x3f000000 {
		t.Errorf("0.5 → %08x, want 3f000000", got)
	}
	if math.Float32frombits(0x3f800000) != 1.0 {
		t.Error("decodificación de 1.0 incorrecta")
	}
}
