// Package lgsignage controla pantallas profesionales LG por red (9761).
//
// Es el protocolo de su RS-232: «ka 01 01<CR>» —orden, número de pantalla y dato en hexadecimal— y
// contesta «a 01 OK01x». El valor del comando es la orden y su dato («ka 01»); el número de pantalla
// lo pone el driver. Con %v, el dato es el valor (0–100).
package lgsignage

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
const Name = "lg-signage"

func init() { drivers.Register(Name, Driver{}) }

// Driver crea conexiones a pantallas LG.
type Driver struct{}

// Hint: sin esto no se puede encender.
func (Driver) Hint() string {
	return "Para poder encenderla por red, activa en su menú el encendido por LAN (Mobile TV On / Wake on LAN)."
}

// Points son las funciones de la pantalla.
func (Driver) Points() []drivers.PointGroup {
	return []drivers.PointGroup{
		{ID: "f", Label: "Funciones", Fixed: []drivers.Point{
			drivers.Func("power", "Encender y apagar", "power_on", "ka 01", "power_off", "ka 00"),
			drivers.Func("volume_set", "Volumen", "volume_set", "kf %v"),
			drivers.Func("mute", "Silenciar", "mute_on", "ke 00", "mute_off", "ke 01"),
			drivers.Func("blackout", "Tapar la imagen", "blackout_on", "kd 01", "blackout_off", "kd 00"),
		}},
		{ID: "input", Label: "Entradas", Fixed: []drivers.Point{
			drivers.Input("input_hdmi1", "HDMI 1", "xb 90"), drivers.Input("input_hdmi2", "HDMI 2", "xb 91"),
			drivers.Input("input_hdmi3", "HDMI 3", "xb 92"), drivers.Input("input_displayport1", "DisplayPort", "xb c0"),
			drivers.Input("input_dvi1", "DVI", "xb 70"),
		}},
	}
}

// Level: el volumen.
func (Driver) Level(v string) (drivers.Level, bool) {
	return drivers.Level{Max: 100, Step: 1, Reported: true}, v == "kf %v"
}

// Reports: si está encendida y qué entrada tiene.
func (Driver) Reports(v string) bool { return v == "ka 01" || strings.HasPrefix(v, "xb ") }

var orden = regexp.MustCompile(`^([a-z])([a-z]) ([0-9a-f]{2}|%v)$`)

// Connect comprueba los comandos.
func (Driver) Connect(_ context.Context, cfg drivers.DeviceConfig) (drivers.Conn, error) {
	if cfg.Host == "" {
		return nil, fmt.Errorf("%s requiere host", Name)
	}
	for n, v := range cfg.Commands {
		if !orden.MatchString(strings.ToLower(v)) {
			return nil, fmt.Errorf("%s: comando %q: se escribe como «ka 01», no %q", Name, n, v)
		}
	}
	if cfg.Port == 0 {
		cfg.Port = 9761
	}
	if cfg.MonitorID == 0 {
		cfg.MonitorID = 1
	}
	return &conn{cfg: cfg, pers: drivers.NewPersistent("tcp", net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)), time.Duration(cfg.TimeoutMS)*time.Millisecond)}, nil
}

type conn struct {
	cfg  drivers.DeviceConfig
	pers *drivers.Persistent
}

func (c *conn) Close() error { return c.pers.Close() }

// pedir manda una orden y devuelve el dato que confirma la pantalla.
func (c *conn) pedir(ctx context.Context, cmd, dato string) (string, error) {
	r := ""
	err := c.pers.Exchange(ctx, func(nc net.Conn, br *bufio.Reader) error {
		_, _ = br.Discard(br.Buffered())
		_ = nc.SetDeadline(time.Now().Add(c.pers.Timeout()))
		if _, err := fmt.Fprintf(nc, "%s %02x %s\r", cmd, c.cfg.MonitorID, dato); err != nil {
			return fmt.Errorf("enviando: %w", err)
		}
		l, err := br.ReadString('x')
		if err != nil {
			return fmt.Errorf("sin respuesta: %w", err)
		}
		r = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(l, "x")))
		return nil
	})
	if err != nil {
		return "", err
	}
	if i := strings.Index(r, "ok"); i >= 0 {
		return r[i+2:], nil
	}
	return "", fmt.Errorf("la pantalla lo rechaza (%s)", r)
}

func (c *conn) Do(ctx context.Context, command string, params map[string]any) (drivers.Result, error) {
	v, ok := c.cfg.Commands[command]
	if !ok {
		return drivers.Result{}, fmt.Errorf("comando %q no configurado para el equipo %q", command, c.cfg.ID)
	}
	m := orden.FindStringSubmatch(strings.ToLower(v))
	if m[3] == "%v" {
		n, err := strconv.ParseFloat(fmt.Sprint(params["value"]), 64)
		if err != nil || n < 0 || n > 100 {
			return drivers.Result{}, fmt.Errorf("el valor va de 0 a 100: %v", params["value"])
		}
		m[3] = fmt.Sprintf("%02x", int(n+0.5))
	}
	r, err := c.pedir(ctx, m[1]+m[2], m[3])
	return drivers.Result{Raw: r}, err
}

// Status lee encendido, volumen, silencio y entrada. Apagada solo contesta a lo primero.
func (c *conn) Status(ctx context.Context) (map[string]any, error) {
	e, err := c.pedir(ctx, "ka", "ff")
	if err != nil {
		return map[string]any{"reachable": false, "error": err.Error()}, nil
	}
	st := map[string]any{"reachable": true, "power": map[bool]string{true: "on", false: "off"}[e == "01"]}
	entrada := ""
	if e == "01" {
		if r, err := c.pedir(ctx, "kf", "ff"); err == nil {
			if n, err := strconv.ParseInt(r, 16, 16); err == nil {
				for k, v := range c.cfg.Commands {
					if v == "kf %v" {
						st[k] = n
					}
				}
			}
		}
		if r, err := c.pedir(ctx, "ke", "ff"); err == nil {
			st["mute"] = r == "00"
		}
		entrada, _ = c.pedir(ctx, "xb", "ff")
	}
	drivers.Active(st, c.cfg.Commands, func(v string) (bool, bool) {
		if v == "ka 01" {
			return true, e == "01"
		}
		dato, es := strings.CutPrefix(strings.ToLower(v), "xb ")
		return es && entrada != "", dato == entrada
	})
	return st, nil
}
