// Package dali define la abstracción común de un bus DALI (Digital Addressable
// Lighting Interface): a qué elemento del bus se apunta (Target) y qué se le
// puede pedir (DaliBus), con independencia del fabricante de la pasarela.
//
// La idea es que cada familia de pasarela (Lunatone, un TCP crudo, Helvar…)
// implemente DaliBus una sola vez, y que las cargas del sistema (cada luminaria
// o grupo dado de alta) hablen contra esta interfaz. Así una carga puede ser un
// drivers.Conn normal sin que el resto del sistema sepa que hay un bus debajo.
package dali

import (
	"context"
	"fmt"
	"sync"
)

// Niveles de arco DALI. El nivel es un byte 0–254; 255 es un valor especial que
// significa "no cambiar" (MASK). La curva real es logarítmica, pero de eso se
// encarga la propia pasarela/balasto: aquí trabajamos con el valor de arco.
const (
	LevelOff  uint8 = 0   // apagado
	LevelMax  uint8 = 254 // máximo
	LevelMask uint8 = 255 // "no cambiar"
)

// AddrKind distingue los tres modos de direccionamiento del bus.
type AddrKind int

const (
	KindShort     AddrKind = iota // dirección corta individual (0–63)
	KindGroup                     // grupo (0–15)
	KindBroadcast                 // todo el bus
)

// Target identifica el destino de un comando en el bus. Value se ignora para
// KindBroadcast.
type Target struct {
	Kind  AddrKind
	Value uint8
}

// ShortAddr apunta a una dirección corta individual (0–63).
func ShortAddr(n uint8) Target { return Target{Kind: KindShort, Value: n} }

// GroupAddr apunta a un grupo (0–15).
func GroupAddr(n uint8) Target { return Target{Kind: KindGroup, Value: n} }

// Broadcast apunta a todo el bus.
func Broadcast() Target { return Target{Kind: KindBroadcast} }

// Validate comprueba que el destino esté en rango.
func (t Target) Validate() error {
	switch t.Kind {
	case KindShort:
		if t.Value > 63 {
			return fmt.Errorf("dirección corta fuera de rango (0-63): %d", t.Value)
		}
	case KindGroup:
		if t.Value > 15 {
			return fmt.Errorf("grupo fuera de rango (0-15): %d", t.Value)
		}
	case KindBroadcast:
		// sin valor
	default:
		return fmt.Errorf("tipo de direccionamiento desconocido: %d", t.Kind)
	}
	return nil
}

// String da una representación legible para logs y diagnósticos.
func (t Target) String() string {
	switch t.Kind {
	case KindShort:
		return fmt.Sprintf("A%d", t.Value)
	case KindGroup:
		return fmt.Sprintf("G%d", t.Value)
	case KindBroadcast:
		return "BROADCAST"
	default:
		return "?"
	}
}

// DaliBus es lo que sabe hacer una pasarela sobre su bus. Cada método recibe el
// Target al que aplica. Las implementaciones deben ser seguras para uso
// concurrente (el bus solo admite una trama a la vez: se serializa por dentro).
type DaliBus interface {
	// SaveScene guarda en una escena (0–15) el nivel que tiene ahora cada luz del destino.
	SaveScene(ctx context.Context, t Target, scene uint8) error

	// SetLevel fija el nivel de arco (0–254) del destino.
	SetLevel(ctx context.Context, t Target, level uint8) error
	// Off apaga el destino (nivel 0).
	Off(ctx context.Context, t Target) error
	// RecallScene activa una escena (0–15) en el destino.
	RecallScene(ctx context.Context, t Target, scene uint8) error
	// QueryLevel devuelve el nivel de arco actual del destino.
	QueryLevel(ctx context.Context, t Target) (uint8, error)
	// QueryStatus devuelve un estado legible (alcanzabilidad, nivel, etc.).
	QueryStatus(ctx context.Context, t Target) (map[string]any, error)
	// Close libera los recursos de la pasarela (socket, cliente HTTP…).
	Close() error
}

// Light es una luminaria del bus.
type Light struct {
	Address int
	Name    string
	Groups  []int
	Level   uint8
}

// Lister lo implementan las pasarelas que saben qué luminarias hay.
type Lister interface {
	Lights(ctx context.Context) ([]Light, error)
}

// GatewayConfig son los datos que el núcleo pasa para abrir una pasarela. Es un
// modelo neutro respecto al fabricante (paralelo a drivers.DeviceConfig, pero
// para un bus compartido en vez de un equipo suelto).
type GatewayConfig struct {
	ID        string
	Host      string
	Port      int
	TimeoutMS int
	Password  string
}

// GatewayDriver sabe abrir un DaliBus para una familia de pasarela concreta
// (Lunatone, TCP crudo, Helvar…). Cada paquete de pasarela registra el suyo.
type GatewayDriver interface {
	Open(cfg GatewayConfig) (DaliBus, error)
}

var (
	mu       sync.RWMutex
	registry = map[string]GatewayDriver{}
)

// Register da de alta un driver de pasarela bajo un nombre (desde init()). Hace
// panic si el nombre está duplicado (error de programa).
func Register(name string, d GatewayDriver) {
	mu.Lock()
	defer mu.Unlock()
	if _, dup := registry[name]; dup {
		panic(fmt.Sprintf("dali: driver de pasarela duplicado %q", name))
	}
	registry[name] = d
}

// Open abre un DaliBus usando el driver de pasarela registrado con ese nombre.
func Open(name string, cfg GatewayConfig) (DaliBus, error) {
	mu.RLock()
	d, ok := registry[name]
	mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("driver de pasarela desconocido: %q", name)
	}
	return d.Open(cfg)
}

// Names lista los nombres de drivers de pasarela registrados.
func Names() []string {
	mu.RLock()
	defer mu.RUnlock()
	names := make([]string, 0, len(registry))
	for n := range registry {
		names = append(names, n)
	}
	return names
}
