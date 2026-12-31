// Package pruebas tiene equipos falsos para probar los drivers.
package pruebas

import (
	"bufio"
	"net"
	"sync"
	"testing"

	"jaso-rc/internal/drivers"
)

// Equipo es un servidor TCP que apunta lo que le piden.
type Equipo struct {
	Cfg drivers.DeviceConfig
	mu  sync.Mutex
	log []string
}

// Pedido devuelve lo recibido desde la última vez.
func (e *Equipo) Pedido() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	l := e.log
	e.log = nil
	return l
}

// TCP levanta un equipo que saluda, y contesta a cada orden, que acaba en fin. fin lee una orden entera.
func TCP(t *testing.T, driver, saludo string, fin func(*bufio.Reader) (string, error), contestar func(string) string) *Equipo {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	e := &Equipo{Cfg: drivers.DeviceConfig{ID: "prueba", Driver: driver, Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, TimeoutMS: 400}}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, _ = c.Write([]byte(saludo))
				br := bufio.NewReader(c)
				for {
					orden, err := fin(br)
					if err != nil {
						return
					}
					e.mu.Lock()
					e.log = append(e.log, orden)
					e.mu.Unlock()
					if _, err := c.Write([]byte(contestar(orden))); err != nil {
						return
					}
				}
			}()
		}
	}()
	return e
}

// Hasta lee hasta un byte, incluido.
func Hasta(b byte) func(*bufio.Reader) (string, error) {
	return func(r *bufio.Reader) (string, error) { return r.ReadString(b) }
}
