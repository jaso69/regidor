// Package kramer controla matrices Kramer por red (5000).
//
// Hay tres maneras de pedirles lo mismo según la edad del modelo: #ROUTE y #VID del Protocolo 3000, y
// las tramas de 4 bytes del Protocolo 2000. El comando dice qué se quiere («route 2 1»: la entrada 2 a
// la salida 1) y el driver averigua cuál entiende el equipo. Otro texto se manda tal cual.
package kramer

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"jaso-rc/internal/drivers"
)

// Name es el nombre del driver.
const Name = "kramer-matriz"

func init() { drivers.Register(Name, Driver{}) }

// Driver crea conexiones a matrices Kramer.
type Driver struct{}

// Points son las entradas, las salidas y los presets.
func (Driver) Points() []drivers.PointGroup {
	return []drivers.PointGroup{
		{ID: "in", Label: "Entradas", Item: "Entrada", From: 1, To: 16, NameQuery: "0,{n}"},
		{ID: "out", Label: "Salidas", Item: "Salida", From: 1, To: 16, NameQuery: "1,{n}"},
		{ID: "preset_", Label: "Presets", Item: "Preset", From: 1, To: 16, Commands: []drivers.CommandSpec{{Name: "preset_{n}", Value: "preset {n}"}, {Name: "preset_{n}_save", Value: "save {n}"}}},
	}
}

// Cross lleva una entrada a una salida.
func (Driver) Cross(in, out int) string { return fmt.Sprintf("route %d %d", in, out) }

// Reports: se puede leer lo que hay en cada salida.
func (Driver) Reports(v string) bool { return ruta.MatchString(v) }

var (
	ruta   = regexp.MustCompile(`^route (\d+) (\d+)$`)
	preset = regexp.MustCompile(`^(preset|save) (\d+)$`)
	// La respuesta: ~01@ROUTE 1,2,3 · ~01@VID 3>2 · ~01@LABEL 0,1,1,PC
	respuesta = regexp.MustCompile(`^~\d*@?([A-Z0-9-]+)\??\s*(.*)$`)
)

type modo int

const (
	porSaber modo = iota
	conRoute
	conVid
	conP2000
)

// Connect prepara la sesión.
func (Driver) Connect(_ context.Context, cfg drivers.DeviceConfig) (drivers.Conn, error) {
	return abrir(cfg)
}

func abrir(cfg drivers.DeviceConfig) (*conn, error) {
	if cfg.Host == "" {
		return nil, fmt.Errorf("%s requiere host", Name)
	}
	if cfg.Port == 0 {
		cfg.Port = 5000
	}
	return &conn{cfg: cfg, pers: drivers.NewPersistent("tcp", net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)), time.Duration(cfg.TimeoutMS)*time.Millisecond)}, nil
}

// PointNames lee las etiquetas, hasta la primera que no existe. Los modelos que no las tienen
// devuelven un mapa vacío.
func (Driver) PointNames(ctx context.Context, cfg drivers.DeviceConfig) (map[string]string, error) {
	c, err := abrir(cfg)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	if err := c.averiguar(ctx, 1); err != nil {
		return nil, err
	}
	nombres := map[string]string{}
	if c.modo == conP2000 {
		return nombres, nil
	}
	for _, g := range (Driver{}).Points()[:2] {
		for _, p := range g.List() {
			r, err := c.texto(ctx, "#LABEL? "+p.Query+"\r")
			if err != nil {
				break
			}
			if f := strings.SplitN(r, ",", 4); len(f) == 4 {
				nombres[p.ID] = strings.TrimSpace(f[3])
			}
		}
	}
	return nombres, nil
}

type conn struct {
	cfg  drivers.DeviceConfig
	pers *drivers.Persistent
	mu   sync.Mutex
	modo modo
}

func (c *conn) Close() error { return c.pers.Close() }

var errRechazo = errors.New("el equipo lo rechaza")

// texto manda una orden del Protocolo 3000 y devuelve los parámetros de la respuesta.
func (c *conn) texto(ctx context.Context, orden string) (string, error) {
	pedido := strings.ToUpper(strings.TrimRight(strings.TrimPrefix(strings.Fields(orden)[0], "#"), "?\r"))
	r := ""
	err := c.pers.Exchange(ctx, func(nc net.Conn, br *bufio.Reader) error {
		_, _ = br.Discard(br.Buffered())
		_ = nc.SetDeadline(time.Now().Add(c.pers.Timeout()))
		if _, err := nc.Write([]byte(orden)); err != nil {
			return fmt.Errorf("enviando: %w", err)
		}
		// Se saltan los avisos que manda por su cuenta y la línea vacía de algunos modelos.
		for i := 0; i < 20; i++ {
			l, err := br.ReadString('\n')
			if err != nil {
				return fmt.Errorf("sin respuesta: %w", err)
			}
			m := respuesta.FindStringSubmatch(strings.TrimSpace(l))
			if m != nil && (m[1] == pedido || strings.HasPrefix(m[1], "ERR") || strings.HasPrefix(m[2], "ERR")) {
				r = strings.TrimSpace(m[2])
				if strings.HasPrefix(m[1], "ERR") {
					r = strings.TrimSpace(m[1] + " " + m[2])
				}
				return nil
			}
		}
		return fmt.Errorf("respuesta que no se entiende")
	})
	if err != nil {
		return "", err
	}
	if strings.Contains(r, "ERR") {
		return r, fmt.Errorf("%w (%s)", errRechazo, r)
	}
	return r, nil
}

// binario manda una trama del Protocolo 2000 y devuelve los 4 bytes de vuelta.
func (c *conn) binario(ctx context.Context, instruccion, entrada, salida int) ([]byte, error) {
	r := make([]byte, 4)
	err := c.pers.Exchange(ctx, func(nc net.Conn, br *bufio.Reader) error {
		_, _ = br.Discard(br.Buffered())
		_ = nc.SetDeadline(time.Now().Add(c.pers.Timeout()))
		if _, err := nc.Write([]byte{byte(instruccion), 0x80 | byte(entrada), 0x80 | byte(salida), 0x81}); err != nil {
			return fmt.Errorf("enviando: %w", err)
		}
		// El primer byte de una trama es el único sin el bit alto.
		for {
			b, err := br.ReadByte()
			if err != nil {
				return fmt.Errorf("sin respuesta: %w", err)
			}
			if b == 0x40|byte(instruccion) {
				r[0] = b
				break
			}
		}
		for i := 1; i < 4; i++ {
			b, err := br.ReadByte()
			if err != nil {
				return fmt.Errorf("respuesta incompleta: %w", err)
			}
			r[i] = b
		}
		return nil
	})
	return r, err
}

// averiguar busca, preguntando por una salida y sin cambiar nada, en qué idioma contesta.
func (c *conn) averiguar(ctx context.Context, salida int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.modo != porSaber {
		return nil
	}
	_, err := c.texto(ctx, fmt.Sprintf("#ROUTE? 1,%d\r", salida))
	if err == nil {
		c.modo = conRoute
		return nil
	}
	if errors.Is(err, errRechazo) {
		if _, err = c.texto(ctx, fmt.Sprintf("#VID? %d\r", salida)); err == nil {
			c.modo = conVid
		}
		return err
	}
	if _, otro := c.binario(ctx, 5, 0, salida); otro == nil {
		c.modo = conP2000
		return nil
	}
	return err
}

func (c *conn) Do(ctx context.Context, command string, params map[string]any) (drivers.Result, error) {
	v, ok := c.cfg.Commands[command]
	if !ok {
		return drivers.Result{}, fmt.Errorf("comando %q no configurado para el equipo %q", command, c.cfg.ID)
	}
	m, p := ruta.FindStringSubmatch(v), preset.FindStringSubmatch(v)
	if m == nil && p == nil {
		orden, err := drivers.RenderPayload(v, params)
		if err != nil {
			return drivers.Result{}, err
		}
		if !strings.HasPrefix(orden, "#") {
			return drivers.Result{}, fmt.Errorf("una orden de Kramer empieza por #")
		}
		r, err := c.texto(ctx, orden)
		return drivers.Result{Raw: r}, err
	}
	if err := c.averiguar(ctx, 1); err != nil {
		return drivers.Result{}, err
	}
	var err error
	r := ""
	switch {
	case p != nil && c.modo == conP2000:
		n, _ := strconv.Atoi(p[2])
		instruccion := 4
		if p[1] == "save" {
			instruccion = 3 // con la salida a 0, graba; a 1, lo borraría
		}
		_, err = c.binario(ctx, instruccion, n, 0)
	case p != nil && p[1] == "save":
		r, err = c.texto(ctx, "#PRST-STO "+p[2]+"\r")
	case p != nil:
		r, err = c.texto(ctx, "#PRST-RCL "+p[2]+"\r")
	case c.modo == conP2000:
		in, _ := strconv.Atoi(m[1])
		out, _ := strconv.Atoi(m[2])
		_, err = c.binario(ctx, 1, in, out)
	case c.modo == conVid:
		r, err = c.texto(ctx, "#VID "+m[1]+">"+m[2]+"\r")
	default:
		r, err = c.texto(ctx, "#ROUTE 1,"+m[2]+","+m[1]+"\r")
	}
	return drivers.Result{Raw: r}, err
}

// Status dice qué entrada tiene cada salida elegida.
func (c *conn) Status(ctx context.Context) (map[string]any, error) {
	puestas := map[int]int{}
	for _, v := range c.cfg.Commands {
		if m := ruta.FindStringSubmatch(v); m != nil {
			n, _ := strconv.Atoi(m[2])
			puestas[n] = -1
		}
	}
	if err := c.averiguar(ctx, 1); err != nil {
		return map[string]any{"reachable": false, "error": err.Error()}, nil
	}
	for salida := range puestas {
		n, err := c.leer(ctx, salida)
		if err != nil && !errors.Is(err, errRechazo) {
			return map[string]any{"reachable": false, "error": err.Error()}, nil
		}
		if err == nil {
			puestas[salida] = n
		}
	}
	st := map[string]any{"reachable": true}
	drivers.Active(st, c.cfg.Commands, func(v string) (bool, bool) {
		m := ruta.FindStringSubmatch(v)
		if m == nil {
			return false, false
		}
		out, _ := strconv.Atoi(m[2])
		return puestas[out] >= 0, strconv.Itoa(puestas[out]) == m[1]
	})
	return st, nil
}

func (c *conn) leer(ctx context.Context, salida int) (int, error) {
	switch c.modo {
	case conP2000:
		b, err := c.binario(ctx, 5, 0, salida)
		return int(b[2] & 0x7F), err
	case conVid:
		r, err := c.texto(ctx, fmt.Sprintf("#VID? %d\r", salida))
		if err != nil {
			return -1, err
		}
		antes, _, _ := strings.Cut(r, ">")
		return strconv.Atoi(strings.TrimSpace(antes))
	}
	r, err := c.texto(ctx, fmt.Sprintf("#ROUTE? 1,%d\r", salida))
	if err != nil {
		return -1, err
	}
	f := strings.Split(r, ",")
	return strconv.Atoi(strings.TrimSpace(f[len(f)-1]))
}
