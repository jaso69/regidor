// Package generictcp implementa un driver genérico que envía cadenas crudas por
// TCP a un equipo. Sirve como primer driver de prueba: cada comando lógico se
// define en la configuración como el texto a enviar.
package generictcp

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"jaso-rc/internal/drivers"
)

// Nombre bajo el que se registra el driver.
const Name = "generic-tcp"

func init() {
	drivers.Register(Name, Driver{})
}

// Driver crea conexiones TCP genéricas.
type Driver struct{}

// Connect valida la configuración y devuelve una Conn lista para usar. No abre
// el socket todavía: por defecto se conecta por comando (conexión efímera). Si
// el equipo pide network.persistent, mantiene un socket abierto con reconexión
// automática (drivers.Persistent).
func (Driver) Connect(_ context.Context, cfg drivers.DeviceConfig) (drivers.Conn, error) {
	if cfg.Transport != "" && cfg.Transport != "tcp" {
		return nil, fmt.Errorf("generic-tcp solo soporta transport tcp, recibido %q", cfg.Transport)
	}
	if cfg.Host == "" || cfg.Port == 0 {
		return nil, fmt.Errorf("generic-tcp requiere host y port")
	}
	timeout := time.Duration(cfg.TimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	c := &conn{cfg: cfg, addr: net.JoinHostPort(cfg.Host, fmt.Sprint(cfg.Port)), timeout: timeout}
	if cfg.Persistent {
		c.pers = drivers.NewPersistent("tcp", c.addr, timeout)
	}
	return c, nil
}

// conn representa un equipo concreto controlado por TCP. Si pers no es nil, el
// equipo usa una conexión persistente con reconexión; si es nil, se conecta y
// desconecta en cada comando.
type conn struct {
	cfg     drivers.DeviceConfig
	addr    string
	timeout time.Duration
	pers    *drivers.Persistent
}

// Do busca el comando en la configuración y envía su carga cruda por TCP,
// devolviendo lo que responda el equipo (si responde algo antes del timeout).
func (c *conn) Do(ctx context.Context, command string, params map[string]any) (drivers.Result, error) {
	tmpl, ok := c.cfg.Commands[command]
	if !ok {
		return drivers.Result{}, fmt.Errorf("comando %q no configurado para el equipo %q", command, c.cfg.ID)
	}
	payload, err := drivers.RenderPayload(tmpl, params)
	if err != nil {
		return drivers.Result{}, fmt.Errorf("comando %q: %w", command, err)
	}

	// Modo persistente: reutiliza el socket y reconecta si se cayó.
	if c.pers != nil {
		var raw string
		err := c.pers.Exchange(ctx, func(nc net.Conn, br *bufio.Reader) error {
			_ = nc.SetDeadline(time.Now().Add(c.timeout))
			if _, err := nc.Write([]byte(payload)); err != nil {
				return fmt.Errorf("enviando comando: %w", err)
			}
			// Lectura best-effort de la respuesta; muchos equipos no responden.
			buf := make([]byte, 512)
			n, err := br.Read(buf)
			raw = string(buf[:n])
			// Un timeout significa "el equipo no respondió", algo normal: no es
			// un fallo de conexión. Pero un EOF u otro error de I/O indica que el
			// socket persistente se cayó: lo propagamos para que Exchange
			// reconecte y reenvíe en una conexión nueva (en vez de perder el
			// comando en silencio hasta el siguiente Write).
			var ne net.Error
			if err != nil && !(errors.As(err, &ne) && ne.Timeout()) && n == 0 {
				return err
			}
			return nil
		})
		if err != nil {
			return drivers.Result{}, err
		}
		return drivers.Result{Raw: raw}, nil
	}

	// Modo efímero: una conexión por comando.
	d := net.Dialer{Timeout: c.timeout}
	nc, err := d.DialContext(ctx, "tcp", c.addr)
	if err != nil {
		return drivers.Result{}, fmt.Errorf("conectando a %s: %w", c.addr, err)
	}
	defer nc.Close()

	_ = nc.SetDeadline(time.Now().Add(c.timeout))
	if _, err := nc.Write([]byte(payload)); err != nil {
		return drivers.Result{}, fmt.Errorf("enviando comando: %w", err)
	}

	// Lectura best-effort de la respuesta; muchos equipos no responden.
	buf := make([]byte, 512)
	n, _ := nc.Read(buf)
	return drivers.Result{Raw: string(buf[:n])}, nil
}

// Status en este driver genérico no puede saber el estado real del equipo:
// devuelve un estado básico de alcanzabilidad TCP. En modo persistente asegura
// (o restablece) el socket reutilizado en vez de abrir uno nuevo.
func (c *conn) Status(ctx context.Context) (map[string]any, error) {
	if c.pers != nil {
		if err := c.pers.Exchange(ctx, func(net.Conn, *bufio.Reader) error { return nil }); err != nil {
			return map[string]any{"reachable": false, "error": err.Error()}, nil
		}
		return map[string]any{"reachable": true}, nil
	}

	d := net.Dialer{Timeout: c.timeout}
	nc, err := d.DialContext(ctx, "tcp", c.addr)
	if err != nil {
		return map[string]any{"reachable": false, "error": err.Error()}, nil
	}
	_ = nc.Close()
	return map[string]any{"reachable": true}, nil
}

// Close cierra el socket persistente si lo hay; en modo efímero no hay nada que
// liberar.
func (c *conn) Close() error {
	if c.pers != nil {
		return c.pers.Close()
	}
	return nil
}
