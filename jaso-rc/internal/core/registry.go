// Package core orquesta los equipos: a partir de la configuración instancia sus
// drivers y mantiene el registro de equipos vivos que la API consulta.
package core

import (
	"context"
	"fmt"
	"sort"

	"jaso-rc/internal/config"
	"jaso-rc/internal/drivers"
	"jaso-rc/internal/drivers/dali"
	"jaso-rc/internal/drivers/daliload"
)

// Device es un equipo ya instanciado y listo para recibir órdenes.
type Device struct {
	Cfg  config.Device
	Conn drivers.Conn
}

// Commands devuelve los nombres de comando disponibles, ordenados.
func (d *Device) Commands() []string {
	names := make([]string, 0, len(d.Cfg.Commands))
	for n := range d.Cfg.Commands {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Registry contiene todos los equipos configurados, indexados por id, y las
// pasarelas compartidas que algunas cargas (DALI) reutilizan.
type Registry struct {
	devices  map[string]*Device
	order    []string                // ids en el orden de la configuración
	gateways map[string]dali.DaliBus // pasarelas compartidas, por id
}

// Build instancia las pasarelas y el driver de cada equipo y construye el
// registro. Falla si algún driver/pasarela es desconocido o rechaza su
// configuración, o si una carga referencia una pasarela inexistente.
func Build(ctx context.Context, gws []config.Gateway, cfgs []config.Device) (*Registry, error) {
	if err := config.ValidateBundle(gws, cfgs); err != nil {
		return nil, err
	}
	r := &Registry{
		devices:  make(map[string]*Device, len(cfgs)),
		gateways: make(map[string]dali.DaliBus, len(gws)),
	}
	// 1) Abre las pasarelas compartidas (una vez por pasarela).
	for _, g := range gws {
		bus, err := dali.Open(g.Driver, dali.GatewayConfig{
			ID:        g.ID,
			Host:      g.Network.Host,
			Port:      g.Network.Port,
			TimeoutMS: g.Network.TimeoutMS,
			// La credencial se resuelve aquí, en el último momento: la config en
			// memoria (y en disco) guarda el literal ${VAR}.
			Password: config.ExpandSecret(g.Network.Password),
		})
		if err != nil {
			r.Close()
			return nil, fmt.Errorf("pasarela %q: %w", g.ID, err)
		}
		r.gateways[g.ID] = bus
	}
	// 2) Construye cada equipo: carga DALI (multiplexa sobre su pasarela) o
	//    equipo de red directo (driver propio).
	for _, c := range cfgs {
		conn, err := r.buildConn(ctx, c)
		if err != nil {
			r.Close()
			return nil, fmt.Errorf("equipo %q: %w", c.ID, err)
		}
		r.devices[c.ID] = &Device{Cfg: c, Conn: conn}
		r.order = append(r.order, c.ID)
	}
	return r, nil
}

// buildConn crea la conexión de un equipo según sea carga DALI o equipo de red.
func (r *Registry) buildConn(ctx context.Context, c config.Device) (drivers.Conn, error) {
	if c.Gateway != "" {
		bus, ok := r.gateways[c.Gateway]
		if !ok { // ValidateBundle ya lo comprueba; defensa en profundidad.
			return nil, fmt.Errorf("referencia la pasarela %q, que no existe", c.Gateway)
		}
		target, err := targetFromSpec(c.Dali)
		if err != nil {
			return nil, err
		}
		return daliload.New(c.ID, bus, target, c.Commands)
	}

	drv, err := drivers.Get(c.Driver)
	if err != nil {
		return nil, err
	}
	return drv.Connect(ctx, drivers.DeviceConfig{
		ID:         c.ID,
		Driver:     c.Driver,
		Host:       c.Network.Host,
		Port:       c.Network.Port,
		Transport:  c.Network.Transport,
		TimeoutMS:  c.Network.TimeoutMS,
		Password:   config.ExpandSecret(c.Network.Password),
		MonitorID:  c.Network.MonitorID,
		Persistent: c.Network.Persistent,
		SerialPort: c.Network.SerialPort,
		Baud:       c.Network.Baud,
		DataBits:   c.Network.DataBits,
		Parity:     c.Network.Parity,
		StopBits:   c.Network.StopBits,
		Commands:   c.Commands,
	})
}

// targetFromSpec traduce la dirección DALI de la configuración al Target del bus.
func targetFromSpec(s *config.DaliSpec) (dali.Target, error) {
	switch {
	case s == nil:
		return dali.Target{}, fmt.Errorf("falta 'dali'")
	case s.Address != nil:
		return dali.ShortAddr(uint8(*s.Address)), nil
	case s.Group != nil:
		return dali.GroupAddr(uint8(*s.Group)), nil
	case s.Broadcast:
		return dali.Broadcast(), nil
	default:
		return dali.Target{}, fmt.Errorf("'dali' sin destino")
	}
}

// Get devuelve un equipo por id.
func (r *Registry) Get(id string) (*Device, bool) {
	d, ok := r.devices[id]
	return d, ok
}

// List devuelve los equipos en el orden de la configuración.
func (r *Registry) List() []*Device {
	out := make([]*Device, 0, len(r.order))
	for _, id := range r.order {
		out = append(out, r.devices[id])
	}
	return out
}

// Close libera las conexiones de todos los equipos y cierra las pasarelas
// compartidas (después de las cargas que las usan).
func (r *Registry) Close() {
	for _, d := range r.devices {
		_ = d.Conn.Close()
	}
	for _, bus := range r.gateways {
		_ = bus.Close()
	}
}
