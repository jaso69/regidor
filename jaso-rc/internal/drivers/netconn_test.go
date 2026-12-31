package drivers_test

import (
	"bufio"
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"jaso-rc/internal/drivers"
)

// oneShotServer levanta un servidor TCP local que, por cada conexión aceptada,
// lee una línea, responde "echo:<línea>" y cierra el socket. Devuelve la
// dirección y un contador (atómico) de conexiones aceptadas.
func oneShotServer(t *testing.T) (addr string, connCount *int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { ln.Close() })

	var count int32
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			atomic.AddInt32(&count, 1)
			go func(c net.Conn) {
				defer c.Close()
				br := bufio.NewReader(c)
				line, err := br.ReadString('\n')
				if err != nil {
					return
				}
				_, _ = c.Write([]byte("echo:" + line))
			}(nc)
		}
	}()
	return ln.Addr().String(), &count
}

// exchangeLine envía "hi\n" y devuelve la respuesta de una línea, propagando los
// errores de I/O para que Persistent pueda reconectar.
func exchangeLine(p *drivers.Persistent) (string, error) {
	var resp string
	err := p.Exchange(context.Background(), func(nc net.Conn, br *bufio.Reader) error {
		_ = nc.SetDeadline(time.Now().Add(time.Second))
		if _, err := nc.Write([]byte("hi\n")); err != nil {
			return err
		}
		line, err := br.ReadString('\n')
		if err != nil {
			return err
		}
		resp = line
		return nil
	})
	return resp, err
}

// TestPersistentReconnect comprueba que, cuando el equipo cierra el socket tras
// responder, el siguiente intercambio reconecta de forma transparente.
func TestPersistentReconnect(t *testing.T) {
	addr, count := oneShotServer(t)
	p := drivers.NewPersistent("tcp", addr, time.Second)
	defer p.Close()

	got, err := exchangeLine(p)
	if err != nil || got != "echo:hi\n" {
		t.Fatalf("primer intercambio: got %q err %v", got, err)
	}

	// El servidor cerró la conexión tras responder; el segundo intercambio debe
	// detectar el socket caído y reconectar solo.
	got, err = exchangeLine(p)
	if err != nil || got != "echo:hi\n" {
		t.Fatalf("segundo intercambio (reconexión): got %q err %v", got, err)
	}

	if n := atomic.LoadInt32(count); n < 2 {
		t.Fatalf("esperaba reconexión (>=2 conexiones aceptadas), hubo %d", n)
	}
}

// TestPersistentDialError comprueba que un fallo de conexión se propaga sin
// dejar el gestor en un estado inconsistente.
func TestPersistentDialError(t *testing.T) {
	// Puerto reservado por IANA como "discard"/no habitual; usamos una dirección
	// que rechazará la conexión: escuchamos y cerramos de inmediato.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	ln.Close() // nadie escucha ya en addr

	p := drivers.NewPersistent("tcp", addr, 200*time.Millisecond)
	defer p.Close()

	if _, err := exchangeLine(p); err == nil {
		t.Fatal("esperaba error de conexión a un puerto cerrado")
	}
}

// TestPersistentCloseIdempotent comprueba que Close es seguro aunque nunca se
// haya abierto el socket y aunque se llame varias veces.
func TestPersistentCloseIdempotent(t *testing.T) {
	p := drivers.NewPersistent("tcp", "127.0.0.1:1", time.Second)
	if err := p.Close(); err != nil {
		t.Fatalf("Close sin conectar: %v", err)
	}
	if err := p.Close(); err != nil {
		t.Fatalf("Close repetido: %v", err)
	}
}
