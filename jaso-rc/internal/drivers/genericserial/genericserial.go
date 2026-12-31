// Package genericserial implementa un driver genérico que envía cadenas crudas
// por un puerto serie (RS-232) a un equipo. Es el gemelo serie de generic-tcp:
// cada comando lógico se define en la configuración como el texto a enviar.
//
// A diferencia de TCP, un puerto serie es un recurso exclusivo (solo un proceso
// lo abre) y caro de abrir, así que el puerto se mantiene abierto entre comandos
// con acceso serializado (un mutex: nunca se solapan dos comandos) y reapertura
// automática ante un fallo de E/S, igual que drivers.Persistent hace con el
// socket TCP.
package genericserial

import (
	"context"
	"fmt"
	"sync"
	"time"

	"go.bug.st/serial"

	"jaso-rc/internal/drivers"
)

// Name es el nombre bajo el que se registra el driver.
const Name = "generic-serial"

func init() {
	drivers.Register(Name, Driver{})
}

// ListPorts enumera los puertos serie disponibles en la máquina
// (p. ej. /dev/ttyUSB0, /dev/ttyS0, COM3). La UI la usa para ofrecer un
// desplegable en el alta de equipos serie.
func ListPorts() ([]string, error) {
	return serial.GetPortsList()
}

// Driver crea conexiones serie genéricas.
type Driver struct{}

// Connect valida la configuración y construye la Conn. No abre el puerto
// todavía: se abre de forma perezosa en el primer comando.
func (Driver) Connect(_ context.Context, cfg drivers.DeviceConfig) (drivers.Conn, error) {
	if cfg.Transport != "serial" {
		return nil, fmt.Errorf("generic-serial requiere transport serial, recibido %q", cfg.Transport)
	}
	if cfg.SerialPort == "" {
		return nil, fmt.Errorf("generic-serial requiere serial_port")
	}
	if cfg.Baud <= 0 {
		return nil, fmt.Errorf("generic-serial requiere baud > 0")
	}
	mode, err := buildMode(cfg)
	if err != nil {
		return nil, err
	}
	timeout := time.Duration(cfg.TimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	return &conn{cfg: cfg, mode: mode, timeout: timeout}, nil
}

// buildMode traduce los parámetros de la config al modo de la librería serie,
// aplicando los valores por defecto habituales (8 data bits / none / 1 stop bit).
func buildMode(cfg drivers.DeviceConfig) (*serial.Mode, error) {
	m := &serial.Mode{BaudRate: cfg.Baud, DataBits: cfg.DataBits}
	if m.DataBits == 0 {
		m.DataBits = 8
	}
	switch cfg.Parity {
	case "", "none":
		m.Parity = serial.NoParity
	case "even":
		m.Parity = serial.EvenParity
	case "odd":
		m.Parity = serial.OddParity
	default:
		return nil, fmt.Errorf("parity no válido: %q (usa none|even|odd)", cfg.Parity)
	}
	switch cfg.StopBits {
	case 0, 1:
		m.StopBits = serial.OneStopBit
	case 2:
		m.StopBits = serial.TwoStopBits
	default:
		return nil, fmt.Errorf("stop_bits no válido: %d (usa 1|2)", cfg.StopBits)
	}
	return m, nil
}

// conn representa un equipo controlado por RS-232. Mantiene el puerto abierto
// (perezoso) y serializa el acceso con mu.
type conn struct {
	cfg     drivers.DeviceConfig
	mode    *serial.Mode
	timeout time.Duration

	mu   sync.Mutex // serializa los comandos y protege port
	port serial.Port
}

// ensure abre el puerto si no lo está. Debe llamarse con mu tomado.
func (c *conn) ensure() (serial.Port, error) {
	if c.port != nil {
		return c.port, nil
	}
	p, err := serial.Open(c.cfg.SerialPort, c.mode)
	if err != nil {
		return nil, fmt.Errorf("abriendo puerto %s: %w", c.cfg.SerialPort, err)
	}
	// Lectura best-effort: si el equipo no responde, Read devuelve 0 al vencer.
	_ = p.SetReadTimeout(c.timeout)
	c.port = p
	return p, nil
}

// reset cierra y olvida el puerto (se reabrirá en el próximo comando). Debe
// llamarse con mu tomado.
func (c *conn) reset() {
	if c.port != nil {
		_ = c.port.Close()
		c.port = nil
	}
}

// Do busca el comando en la configuración y escribe su carga cruda por el
// puerto, devolviendo lo que responda el equipo (si responde antes del timeout).
// Ante un fallo de E/S reabre el puerto y reintenta una vez, para no perder el
// comando si el adaptador se reconectó.
func (c *conn) Do(_ context.Context, command string, params map[string]any) (drivers.Result, error) {
	tmpl, ok := c.cfg.Commands[command]
	if !ok {
		return drivers.Result{}, fmt.Errorf("comando %q no configurado para el equipo %q", command, c.cfg.ID)
	}
	payload, err := drivers.RenderPayload(tmpl, params)
	if err != nil {
		return drivers.Result{}, fmt.Errorf("comando %q: %w", command, err)
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		p, err := c.ensure()
		if err != nil {
			return drivers.Result{}, err
		}
		if _, err := p.Write([]byte(payload)); err != nil {
			c.reset() // el puerto pudo caerse: reabrir y reintentar.
			lastErr = fmt.Errorf("enviando comando: %w", err)
			continue
		}
		buf := make([]byte, 512)
		n, err := p.Read(buf)
		if err != nil {
			c.reset()
			lastErr = fmt.Errorf("leyendo respuesta: %w", err)
			continue
		}
		return drivers.Result{Raw: string(buf[:n])}, nil
	}
	return drivers.Result{}, lastErr
}

// Status no puede conocer el estado real del equipo con un driver genérico:
// informa de si el puerto está accesible (se abre correctamente).
func (c *conn) Status(_ context.Context) (map[string]any, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, err := c.ensure(); err != nil {
		return map[string]any{"reachable": false, "error": err.Error()}, nil
	}
	return map[string]any{"reachable": true, "port": c.cfg.SerialPort}, nil
}

// Close cierra el puerto si está abierto. Es idempotente.
func (c *conn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.port == nil {
		return nil
	}
	err := c.port.Close()
	c.port = nil
	return err
}
