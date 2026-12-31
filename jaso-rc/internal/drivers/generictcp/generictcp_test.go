package generictcp_test

import (
	"bufio"
	"context"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"jaso-rc/internal/drivers"
	_ "jaso-rc/internal/drivers/generictcp"
)

// dial conecta un equipo con el driver generic-tcp ya registrado.
func dial(t *testing.T, cfg drivers.DeviceConfig) drivers.Conn {
	t.Helper()
	d, err := drivers.Get("generic-tcp")
	if err != nil {
		t.Fatalf("driver generic-tcp no registrado: %v", err)
	}
	c, err := d.Connect(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// serve levanta un servidor TCP local que atiende cada conexión con handle.
// Devuelve host y puerto ya separados, listos para la DeviceConfig.
func serve(t *testing.T, handle func(net.Conn)) (host string, port int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				handle(c)
			}(nc)
		}
	}()
	h, p, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatalf("SplitHostPort: %v", err)
	}
	n, err := strconv.Atoi(p)
	if err != nil {
		t.Fatalf("puerto %q: %v", p, err)
	}
	return h, n
}

// TestQSysNullTerminated simula un Core Q-SYS: valida que recibe una petición
// JSON-RPC terminada en byte NULL (el terminador de QRC, no CR) y responde.
//
// Q-SYS va en conexión efímera a propósito (sin persistent): el Core cierra la
// sesión tras 60 s sin tráfico, y conectando por comando ese límite nunca aplica.
func TestQSysNullTerminated(t *testing.T) {
	got := make(chan string, 1)
	host, port := serve(t, func(c net.Conn) {
		br := bufio.NewReader(c)
		// El terminador de QRC es el byte 0: es lo que corta la lectura.
		req, err := br.ReadString(0)
		if err != nil {
			return
		}
		got <- req
		_, _ = c.Write([]byte(`{"jsonrpc":"2.0","result":true,"id":1}` + "\x00"))
	})

	c := dial(t, drivers.DeviceConfig{
		ID: "qsys", Host: host, Port: port, Transport: "tcp", TimeoutMS: 2000,
		Commands: map[string]string{
			// Tal cual está en el catálogo: %v para el valor y \x00 de terminador.
			"gain_set": `{"jsonrpc":"2.0","method":"Control.Set","params":{"Name":"MainGain","Value":%v},"id":1}\x00`,
		},
	})

	res, err := c.Do(context.Background(), "gain_set", map[string]any{"value": -12})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}

	select {
	case req := <-got:
		want := `{"jsonrpc":"2.0","method":"Control.Set","params":{"Name":"MainGain","Value":-12},"id":1}` + "\x00"
		if req != want {
			t.Fatalf("el Core recibió %q, se esperaba %q", req, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("el Core no recibió ninguna petición")
	}

	if !strings.Contains(res.Raw, `"result":true`) {
		t.Fatalf("respuesta = %q, se esperaba el resultado JSON-RPC", res.Raw)
	}
}

// TestBiampBannerDiscarded simula un Tesira: manda el banner de bienvenida al
// aceptar la conexión y solo después atiende comandos. Comprueba que el driver
// se traga el banner (no lo confunde con la respuesta) y que el comando llega
// terminado en CR.
func TestBiampBannerDiscarded(t *testing.T) {
	got := make(chan string, 1)
	host, port := serve(t, func(c net.Conn) {
		// Tesira saluda por iniciativa propia, antes de recibir nada.
		_, _ = c.Write([]byte("Welcome to the Tesira Text Protocol Server...\r\n"))
		br := bufio.NewReader(c)
		for {
			req, err := br.ReadString('\r')
			if err != nil {
				return
			}
			got <- req
			_, _ = c.Write([]byte("+OK\r\n"))
		}
	})

	c := dial(t, drivers.DeviceConfig{
		ID: "tesira", Host: host, Port: port, Transport: "tcp", TimeoutMS: 2000,
		// El catálogo marca Tesira como persistente: así el banner se descarta una
		// vez al abrir la sesión, en lugar de en cada comando.
		Persistent: true,
		Commands: map[string]string{
			"mute_on": "Mute1 set mute 1 true\r",
		},
	})

	res, err := c.Do(context.Background(), "mute_on", nil)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}

	select {
	case req := <-got:
		if req != "Mute1 set mute 1 true\r" {
			t.Fatalf("Tesira recibió %q", req)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Tesira no recibió el comando")
	}

	// Lo que se comprueba de verdad: la respuesta es el +OK del comando, no el
	// banner. Sin drainGreeting aquí llegaría "Welcome to the Tesira...".
	if !strings.HasPrefix(res.Raw, "+OK") {
		t.Fatalf("respuesta = %q, se esperaba el +OK del comando (¿banner sin descartar?)", res.Raw)
	}
}

// TestBiampBannerDiscardedOnce comprueba que en una sesión persistente el banner
// se descarta al conectar y no vuelve a interferir: el segundo comando también
// recibe su propio +OK.
func TestBiampBannerDiscardedOnce(t *testing.T) {
	host, port := serve(t, func(c net.Conn) {
		_, _ = c.Write([]byte("Welcome to the Tesira Text Protocol Server...\r\n"))
		br := bufio.NewReader(c)
		for {
			if _, err := br.ReadString('\r'); err != nil {
				return
			}
			_, _ = c.Write([]byte("+OK\r\n"))
		}
	})

	c := dial(t, drivers.DeviceConfig{
		ID: "tesira", Host: host, Port: port, Transport: "tcp", TimeoutMS: 2000,
		Persistent: true,
		Commands:   map[string]string{"mute_on": "Mute1 set mute 1 true\r"},
	})

	for i := 1; i <= 2; i++ {
		res, err := c.Do(context.Background(), "mute_on", nil)
		if err != nil {
			t.Fatalf("Do #%d: %v", i, err)
		}
		if !strings.HasPrefix(res.Raw, "+OK") {
			t.Fatalf("comando #%d: respuesta = %q, se esperaba +OK", i, res.Raw)
		}
	}
}
