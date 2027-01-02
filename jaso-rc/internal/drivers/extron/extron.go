// Package extron controla matrices y conmutadores Extron por SIS sobre Telnet (23).
//
// El valor de un comando es la cadena SIS tal cual («3*1!» lleva la entrada 3 a la salida 1), con
// los escapes de siempre. El driver pone lo que un socket en crudo no hace: la contraseña, los
// errores (E01…) y qué hay puesto en cada salida.
package extron

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"jaso-rc/internal/drivers"
)

// Name es el nombre del driver.
const Name = "extron-sis"

func init() { drivers.Register(Name, Driver{}) }

// Driver crea conexiones a equipos Extron.
type Driver struct{}

// Points son las entradas y salidas, y lo que se hace con cada una.
func (Driver) Points() []drivers.PointGroup {
	return []drivers.PointGroup{
		{ID: "in", Label: "Entradas", Item: "Entrada", From: 1, To: 16, NameQuery: "\x1b{n}NI\r"},
		{ID: "out", Label: "Salidas", Item: "Salida", From: 1, To: 16, NameQuery: "\x1b{n}NO\r"},
		{ID: "blank", Label: "Tapar la imagen de una salida", Item: "Salida", From: 1, To: 16, Unnamed: true, Commands: []drivers.CommandSpec{
			{Name: "blank{n}_on", Value: "{n}*1B"}, {Name: "blank{n}_off", Value: "{n}*0B"}}},
		{ID: "preset_", Label: "Presets", Item: "Preset", From: 1, To: 32, Commands: []drivers.CommandSpec{{Name: "preset_{n}", Value: "{n}."}, {Name: "preset_{n}_save", Value: "{n},"}}},
	}
}

// Cross lleva una entrada a una salida, con su sonido.
func (Driver) Cross(in, out int) string { return fmt.Sprintf("%d*%d!", in, out) }

var (
	cruce = regexp.MustCompile(`^(\d+)\*(\d+)[!%]$`)
	// tapar es «1*1B» (tapa la salida 1) o «1*0B» (la enseña), y tapada, lo que contesta a «1B»: 2 es sin señal.
	tapar  = regexp.MustCompile(`^(\d+)\*([01])B$`)
	tapada = regexp.MustCompile(`^(?:Vmt\s?\d+\*)?([012])$`)
)

// Reports: lo que hay puesto en cada salida, y si está tapada, se puede leer.
func (Driver) Reports(v string) bool { return cruce.MatchString(v) || tapar.MatchString(v) }

// Connect prepara la sesión, que se abre con el primer comando.
func (Driver) Connect(_ context.Context, cfg drivers.DeviceConfig) (drivers.Conn, error) {
	return abrir(cfg)
}

func abrir(cfg drivers.DeviceConfig) (*conn, error) {
	if cfg.Host == "" {
		return nil, fmt.Errorf("%s requiere host", Name)
	}
	if cfg.Port == 0 {
		cfg.Port = 23
	}
	c := &conn{cfg: cfg}
	c.pers = drivers.NewPersistent("tcp", net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)), time.Duration(cfg.TimeoutMS)*time.Millisecond)
	c.pers.Hello = c.saludo
	return c, nil
}

// PointNames lee el nombre de cada entrada y salida, hasta la primera que no existe.
func (Driver) PointNames(ctx context.Context, cfg drivers.DeviceConfig) (map[string]string, error) {
	c, err := abrir(cfg)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	nombres := map[string]string{}
	for _, g := range (Driver{}).Points()[:2] {
		for _, p := range g.List() {
			r, err := c.pedir(ctx, p.Query)
			if err != nil {
				if r == "" {
					return nil, err
				}
				break
			}
			nombres[p.ID] = r
		}
	}
	return nombres, nil
}

type conn struct {
	cfg  drivers.DeviceConfig
	pers *drivers.Persistent
}

func (c *conn) Close() error { return c.pers.Close() }

// saludo se traga la presentación y da la contraseña si la pide.
func (c *conn) saludo(nc net.Conn, br *bufio.Reader) error {
	visto := ""
	for i := 0; i < 2048; i++ {
		_ = nc.SetReadDeadline(time.Now().Add(700 * time.Millisecond))
		b, err := br.ReadByte()
		if err != nil {
			break // ya no dice más
		}
		visto += string(rune(b))
		if strings.HasSuffix(visto, "Password:") {
			if c.cfg.Password == "" {
				return fmt.Errorf("el equipo pide contraseña: ponla en su ficha")
			}
			if strings.Count(visto, "Password:") > 1 {
				return fmt.Errorf("el equipo no acepta la contraseña")
			}
			if _, err := nc.Write([]byte(c.cfg.Password + "\r")); err != nil {
				return err
			}
		}
	}
	return nil
}

var fallo = regexp.MustCompile(`^E\d\d$`)

// pedir manda una orden y devuelve su respuesta. Con un error del equipo devuelve las dos cosas.
func (c *conn) pedir(ctx context.Context, orden string) (string, error) {
	r := ""
	err := c.pers.Exchange(ctx, func(nc net.Conn, br *bufio.Reader) error {
		// Lo que haya llegado sin pedirlo (un cambio desde el frontal) no es la respuesta.
		_, _ = br.Discard(br.Buffered())
		_ = nc.SetDeadline(time.Now().Add(c.pers.Timeout()))
		if _, err := nc.Write([]byte(orden)); err != nil {
			return fmt.Errorf("enviando: %w", err)
		}
		l, err := br.ReadString('\n')
		if err != nil {
			return fmt.Errorf("sin respuesta: %w", err)
		}
		r = strings.TrimSpace(l)
		return nil
	})
	if err != nil {
		return "", err
	}
	if fallo.MatchString(r) {
		motivo := map[string]string{"E01": "esa entrada no existe", "E11": "ese preset no está guardado", "E12": "esa salida no existe", "E13": "valor no válido", "E14": "no vale en este modelo"}[r]
		if motivo == "" {
			motivo = "el equipo lo rechaza"
		}
		return r, fmt.Errorf("%s (%s)", motivo, r)
	}
	return r, nil
}

func (c *conn) Do(ctx context.Context, command string, params map[string]any) (drivers.Result, error) {
	v, ok := c.cfg.Commands[command]
	if !ok {
		return drivers.Result{}, fmt.Errorf("comando %q no configurado para el equipo %q", command, c.cfg.ID)
	}
	orden, err := drivers.RenderPayload(v, params)
	if err != nil {
		return drivers.Result{}, err
	}
	r, err := c.pedir(ctx, orden)
	return drivers.Result{Raw: r}, err
}

// Status dice qué entrada tiene cada salida elegida, y si está tapada.
func (c *conn) Status(ctx context.Context) (map[string]any, error) {
	puestas, tapadas := map[string]int{}, map[string]int{}
	for _, v := range c.cfg.Commands {
		if m := cruce.FindStringSubmatch(v); m != nil {
			puestas[m[2]] = -1
		} else if m := tapar.FindStringSubmatch(v); m != nil {
			tapadas[m[1]] = -1
		}
	}
	if len(puestas) == 0 {
		puestas["1"] = -1 // algo hay que preguntar para saber si está
	}
	for salida := range puestas {
		r, err := c.pedir(ctx, salida+"%")
		if err != nil && r == "" {
			return map[string]any{"reachable": false, "error": err.Error()}, nil
		}
		if n, err := strconv.Atoi(r); err == nil {
			puestas[salida] = n
		}
	}
	for salida := range tapadas {
		r, err := c.pedir(ctx, salida+"B")
		if err != nil && r == "" {
			break // hay modelos que no lo dicen: no es que el equipo no esté
		}
		if m := tapada.FindStringSubmatch(r); m != nil {
			tapadas[salida] = min(1, int(m[1][0]-'0'))
		}
	}
	st := map[string]any{"reachable": true}
	drivers.Active(st, c.cfg.Commands, func(v string) (bool, bool) {
		if m := tapar.FindStringSubmatch(v); m != nil {
			return tapadas[m[1]] >= 0, strconv.Itoa(tapadas[m[1]]) == m[2]
		}
		m := cruce.FindStringSubmatch(v)
		if m == nil || puestas[m[2]] < 0 {
			return false, false
		}
		return true, strconv.Itoa(puestas[m[2]]) == strings.TrimLeft(m[1], "0")
	})
	return st, nil
}
