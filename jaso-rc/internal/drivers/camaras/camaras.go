// Package camaras controla cámaras PTZ por red: las Canon con el protocolo XC y las AVer con VISCA sobre IP.
//
// Los valores de los comandos son los mismos en todas: «pan left», «zoom in», «preset 3»… Mover empieza al
// pulsar y sigue hasta que se manda parar.
package camaras

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"jaso-rc/internal/drivers"
)

// maxPresets: en AVer, a partir del 95 algunos números no son presets sino órdenes.
const maxPresets = 64

// velocidadInicial, de 1 a 10.
const velocidadInicial = 5

// limite es lo que puede moverse sin que nadie mande parar. Si la tablet se queda sin red con el dedo en la
// flecha, el «parar» no llega. Una variable, por los tests.
var limite = 15 * time.Second

// aparato es lo que cambia de una marca a otra. Las órdenes son los valores, sin su número; vel va de 1 a 10.
type aparato interface {
	ordenar(ctx context.Context, orden string, n int, vel float64) error
	// estado dice si está encendida y en qué preset; si se pide, si sigue a las personas. Un preset 0 es que
	// no lo sabe.
	estado(ctx context.Context, seguimiento bool) (st estado, err error)
	Close() error
}

type estado struct {
	encendida bool
	preset    int
	sigue     *bool
}

type driver struct {
	puerto int
	nota   string
	abrir  func(cfg drivers.DeviceConfig, espera time.Duration) aparato
}

func (d driver) Hint() string { return d.nota }

// Points son sus movimientos, sus presets y lo demás.
func (driver) Points() []drivers.PointGroup {
	return []drivers.PointGroup{
		{ID: "mover", Label: "Movimiento", Fixed: []drivers.Point{
			drivers.Func("ptz", "Flechas", "ptz_up", "tilt up", "ptz_down", "tilt down", "ptz_left", "pan left", "ptz_right", "pan right", "ptz_stop", "pt stop"),
			drivers.Func("zoom", "Zoom", "zoom_in", "zoom in", "zoom_out", "zoom out", "zoom_stop", "zoom stop"),
			drivers.Func("ptz_home", "Volver al centro", "ptz_home", "home"),
			drivers.Func("ptz_speed", "Velocidad de las flechas", "ptz_speed", "speed %v"),
		}},
		{ID: "preset_", Label: "Presets", Item: "Preset", From: 1, To: maxPresets, Auto: true, HoldSaves: true, Commands: []drivers.CommandSpec{
			{Name: "preset_{n}", Value: "preset {n}"}, {Name: "preset_{n}_save", Value: "save {n}"},
		}},
		{ID: "f", Label: "Funciones", Fixed: []drivers.Point{
			drivers.Func("power", "Encender y apagar", "power_on", "power on", "power_off", "power off"),
			drivers.Func("focus_once", "Enfocar", "focus_once", "focus"),
			drivers.Func("tracking", "Seguir a la persona", "tracking_on", "tracking on", "tracking_off", "tracking off"),
		}},
	}
}

func (driver) Level(v string) (drivers.Level, bool) {
	return drivers.Level{Min: 1, Max: 10, Step: 1, Reported: true}, v == "speed %v"
}

// Reports: si está encendida, el preset en que está y si sigue a la persona.
func (driver) Reports(v string) bool {
	return v == "power on" || v == "tracking on" || strings.HasPrefix(v, "preset ")
}

var valores = regexp.MustCompile(`^(?:(pan left|pan right|tilt up|tilt down|pt stop|zoom in|zoom out|zoom stop|home|power on|power off|focus|tracking on|tracking off|speed %v)|(preset|save) ([1-9]\d?))$`)

func (d driver) Connect(_ context.Context, cfg drivers.DeviceConfig) (drivers.Conn, error) {
	if cfg.Host == "" {
		return nil, fmt.Errorf("%s requiere host", cfg.Driver)
	}
	for n, v := range cfg.Commands {
		m := valores.FindStringSubmatch(v)
		if m == nil {
			return nil, fmt.Errorf("comando %q: la cámara no entiende %q", n, v)
		}
		if k, _ := strconv.Atoi(m[3]); k > maxPresets {
			return nil, fmt.Errorf("comando %q: los presets van del 1 al %d", n, maxPresets)
		}
	}
	return &conn{cfg: cfg, a: d.aparato(cfg), vel: velocidadInicial}, nil
}

func (d driver) aparato(cfg drivers.DeviceConfig) aparato {
	if cfg.Port == 0 {
		cfg.Port = d.puerto
	}
	espera := time.Duration(cfg.TimeoutMS) * time.Millisecond
	if espera <= 0 {
		espera = 2 * time.Second
	}
	return d.abrir(cfg, espera)
}

type conn struct {
	cfg drivers.DeviceConfig
	a   aparato

	mu     sync.Mutex
	vel    float64
	movida bool                   // desde el último preset: ya no está en él
	seguro map[string]*time.Timer // por eje: lo que la para si nadie lo hace
	cierre bool
}

// parada es la orden que para un movimiento, o vacío si la orden no mueve.
func parada(orden string) string {
	switch orden {
	case "pan left", "pan right", "tilt up", "tilt down":
		return "pt stop"
	case "zoom in", "zoom out":
		return "zoom stop"
	}
	return ""
}

func (c *conn) Do(ctx context.Context, command string, params map[string]any) (drivers.Result, error) {
	v, ok := c.cfg.Commands[command]
	if !ok {
		return drivers.Result{}, fmt.Errorf("comando %q no configurado para el equipo %q", command, c.cfg.ID)
	}
	if v == "speed %v" {
		n, err := strconv.ParseFloat(fmt.Sprint(params["value"]), 64)
		if err != nil || math.IsNaN(n) || n < 1 || n > 10 {
			return drivers.Result{}, fmt.Errorf("la velocidad va de 1 a 10: %v", params["value"])
		}
		c.mu.Lock()
		c.vel = n
		c.mu.Unlock()
		return drivers.Result{}, nil
	}
	orden, n := v, 0
	if m := valores.FindStringSubmatch(v); m[2] != "" {
		orden = m[2]
		n, _ = strconv.Atoi(m[3])
	}
	if strings.HasSuffix(orden, "stop") {
		// Parar no puede quedarse a medias porque se haya ido quien lo pidió.
		var cancelar context.CancelFunc
		ctx, cancelar = context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancelar()
		c.armar(orden, false)
	}
	if p := parada(orden); p != "" {
		c.armar(p, true)
	}
	c.mu.Lock()
	vel := c.vel
	c.mu.Unlock()
	if err := c.a.ordenar(ctx, orden, n, vel); err != nil {
		if strings.HasSuffix(orden, "stop") {
			c.armar(orden, true) // no ha llegado: se volverá a intentar
		}
		return drivers.Result{}, err
	}
	c.mu.Lock()
	switch {
	case orden == "preset", orden == "save":
		c.movida = false
	case parada(orden) != "", orden == "home", orden == "tracking on":
		c.movida = true
	}
	c.mu.Unlock()
	return drivers.Result{}, nil
}

// armar pone o quita el seguro que manda parar.
func (c *conn) armar(parar string, si bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if t := c.seguro[parar]; t != nil {
		t.Stop()
		delete(c.seguro, parar)
	}
	if !si || c.cierre {
		return
	}
	if c.seguro == nil {
		c.seguro = map[string]*time.Timer{}
	}
	c.seguro[parar] = time.AfterFunc(limite, func() {
		ctx, cancelar := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelar()
		_ = c.a.ordenar(ctx, parar, 0, 0)
	})
}

// Close para lo que se esté moviendo: con otra configuración ya nadie lo haría.
func (c *conn) Close() error {
	c.mu.Lock()
	c.cierre = true
	pendientes := []string{}
	for p, t := range c.seguro {
		if t.Stop() {
			pendientes = append(pendientes, p)
		}
	}
	c.mu.Unlock()
	for _, p := range pendientes {
		ctx, cancelar := context.WithTimeout(context.Background(), time.Second)
		_ = c.a.ordenar(ctx, p, 0, 0)
		cancelar()
	}
	return c.a.Close()
}

func (c *conn) Status(ctx context.Context) (map[string]any, error) {
	seguimiento := false
	for _, v := range c.cfg.Commands {
		seguimiento = seguimiento || strings.HasPrefix(v, "tracking ")
	}
	e, err := c.a.estado(ctx, seguimiento)
	if err != nil {
		return map[string]any{"reachable": false, "error": err.Error()}, nil
	}
	c.mu.Lock()
	vel, movida := c.vel, c.movida
	c.mu.Unlock()
	st := map[string]any{"reachable": true, "power": map[bool]string{true: "on", false: "off"}[e.encendida]}
	for n, v := range c.cfg.Commands {
		if v == "speed %v" {
			st[n] = vel
		}
	}
	drivers.Active(st, c.cfg.Commands, func(v string) (bool, bool) {
		if v == "power on" {
			return true, e.encendida
		}
		if v == "tracking on" {
			return e.sigue != nil, e.sigue != nil && *e.sigue
		}
		n, es := strings.CutPrefix(v, "preset ")
		return es, !movida && e.encendida && n == strconv.Itoa(e.preset)
	})
	return st, nil
}
