// Package daliluces da de alta una pasarela DALI como un solo equipo, con todos sus grupos, luminarias y
// escenas. La otra manera —una pasarela y un equipo por cada luz (daliload)— sigue valiendo.
//
// Valores de los comandos: el destino («all», «group 3», «light 12») y el verbo de daliload («max», «off»,
// «level», «scene 2»).
package daliluces

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"jaso-rc/internal/drivers"
	"jaso-rc/internal/drivers/dali"
	"jaso-rc/internal/drivers/daliload"
	"jaso-rc/internal/drivers/lunatone"
)

// Name es el nombre del driver para las pasarelas Lunatone.
const Name = "dali-lunatone"

func init() { drivers.Register(Name, Driver{Gateway: lunatone.Name}) }

// Driver vale para cualquier pasarela que implemente dali.DaliBus.
type Driver struct{ Gateway string }

func luz(id, destino string) []drivers.CommandSpec {
	return []drivers.CommandSpec{{Name: id + "_fader", Value: destino + " level"}, {Name: id + "_on", Value: destino + " max"}, {Name: id + "_off", Value: destino + " off"}}
}

// Hint: de dónde salen los nombres.
func (Driver) Hint() string {
	return "Es para la pasarela Lunatone DALI-2 IoT. Las luminarias tienen que estar ya buscadas («scan») en su página web."
}

// Points es todo lo que cabe en un bus DALI.
func (Driver) Points() []drivers.PointGroup {
	return []drivers.PointGroup{
		{ID: "all", Label: "Todas", Item: "Todas las luces", Commands: luz("all", "all")},
		{ID: "group", Label: "Grupos", Item: "Grupo", From: 0, To: 15, Commands: luz("group{n}", "group {n}"), Auto: true},
		{ID: "scene_", Label: "Escenas", Item: "Escena", From: 0, To: 15, Commands: []drivers.CommandSpec{{Name: "scene_{n}", Value: "all scene {n}"}, {Name: "scene_{n}_save", Value: "all save {n}"}}},
		{ID: "light", Label: "Luminarias", Item: "Luminaria", From: 0, To: 63, Commands: luz("light{n}", "light {n}")},
	}
}

// Level: la intensidad.
func (Driver) Level(v string) (drivers.Level, bool) {
	return drivers.Level{Max: 254, Step: 1, Reported: true}, strings.HasSuffix(v, " level")
}

func separar(v string) (dali.Target, string, error) {
	f := strings.Fields(v)
	if len(f) >= 2 && f[0] == "all" {
		return dali.Broadcast(), strings.Join(f[1:], " "), nil
	}
	if len(f) >= 3 && (f[0] == "group" || f[0] == "light") {
		if n, err := strconv.ParseUint(f[1], 10, 8); err == nil {
			t := dali.ShortAddr(uint8(n))
			if f[0] == "group" {
				t = dali.GroupAddr(uint8(n))
			}
			return t, strings.Join(f[2:], " "), t.Validate()
		}
	}
	return dali.Target{}, "", fmt.Errorf("orden no válida: %q", v)
}

func (d Driver) abrir(cfg drivers.DeviceConfig) (dali.DaliBus, error) {
	return dali.Open(d.Gateway, dali.GatewayConfig{ID: cfg.ID, Host: cfg.Host, Port: cfg.Port, TimeoutMS: cfg.TimeoutMS, Password: cfg.Password})
}

// PointNames lee las luminarias con su nombre y los grupos que se usan.
func (d Driver) PointNames(ctx context.Context, cfg drivers.DeviceConfig) (map[string]string, error) {
	bus, err := d.abrir(cfg)
	if err != nil {
		return nil, err
	}
	defer bus.Close()
	l, ok := bus.(dali.Lister)
	if !ok {
		return nil, fmt.Errorf("esta pasarela no da la lista de luminarias")
	}
	luces, err := l.Lights(ctx)
	if err != nil {
		return nil, err
	}
	nombres := map[string]string{}
	for _, x := range luces {
		nombres[fmt.Sprintf("light%d", x.Address)] = x.Name
		for _, g := range x.Groups {
			nombres[fmt.Sprintf("group%d", g)] = ""
		}
	}
	return nombres, nil
}

type orden struct {
	destino dali.Target
	verbo   string
	carga   *daliload.Conn
}

type conn struct {
	id      string
	bus     dali.DaliBus
	ordenes map[string]orden
}

// Connect prepara un destino por comando sobre el mismo bus.
func (d Driver) Connect(_ context.Context, cfg drivers.DeviceConfig) (drivers.Conn, error) {
	bus, err := d.abrir(cfg)
	if err != nil {
		return nil, err
	}
	c := &conn{id: cfg.ID, bus: bus, ordenes: map[string]orden{}}
	for n, v := range cfg.Commands {
		t, verbo, err := separar(v)
		if err == nil {
			var carga *daliload.Conn
			if carga, err = daliload.New(cfg.ID, bus, t, map[string]string{n: verbo}); err == nil {
				c.ordenes[n] = orden{t, verbo, carga}
				continue
			}
		}
		_ = bus.Close()
		return nil, fmt.Errorf("comando %q: %w", n, err)
	}
	return c, nil
}

func (c *conn) Close() error { return c.bus.Close() }

func (c *conn) Do(ctx context.Context, command string, params map[string]any) (drivers.Result, error) {
	o, ok := c.ordenes[command]
	if !ok {
		return drivers.Result{}, fmt.Errorf("comando %q no configurado para el equipo %q", command, c.id)
	}
	return o.carga.Do(ctx, command, params)
}

// Status lee la intensidad de cada destino.
func (c *conn) Status(ctx context.Context) (map[string]any, error) {
	st := map[string]any{"reachable": true}
	if l, ok := c.bus.(dali.Lister); ok {
		if _, err := l.Lights(ctx); err != nil {
			return map[string]any{"reachable": false, "error": err.Error()}, nil
		}
	}
	for n, o := range c.ordenes {
		if o.verbo != "level" && o.verbo != "off" {
			continue
		}
		nivel, err := c.bus.QueryLevel(ctx, o.destino)
		if err != nil {
			continue // un grupo sin luminarias: no se inventa
		}
		if o.verbo == "off" {
			st[n] = nivel == 0
		} else {
			st[n] = int(nivel)
		}
	}
	return st, nil
}
