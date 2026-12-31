// Package drivers define el contrato común para hablar con cualquier equipo,
// independientemente de su protocolo, y un registro de drivers disponibles.
package drivers

import (
	"context"
	"fmt"
	"sync"
)

// DeviceConfig son los datos que el núcleo pasa a un driver para conectar con
// un equipo concreto. Es un modelo neutro respecto al protocolo.
type DeviceConfig struct {
	ID        string
	Driver    string
	Host      string
	Port      int
	Transport string // "tcp" | "udp" | "serial"
	TimeoutMS int
	// Password es la credencial opcional del equipo (p. ej. autenticación
	// PJLink). Vacía si el equipo no requiere autenticación.
	Password string
	// MonitorID es la dirección del equipo en protocolos que la usan (p. ej. el
	// Monitor ID de Philips SICP en cadenas daisy-chain). 0 = sin especificar;
	// el driver aplica su valor por defecto.
	MonitorID int
	// Persistent indica que el equipo debe mantener el socket abierto entre
	// comandos (con reconexión automática). Los drivers que no soporten sesión
	// persistente lo ignoran.
	Persistent bool
	// Parámetros de línea serie (RS-232), usados por los drivers cuyo Transport
	// es "serial". SerialPort es la ruta del dispositivo (/dev/ttyUSB0, COM3…);
	// DataBits/Parity/StopBits son opcionales (el driver aplica 8/none/1 si van a
	// cero/vacío). En el resto de transportes se ignoran.
	SerialPort string
	Baud       int
	DataBits   int
	Parity     string // "none" | "even" | "odd"
	StopBits   int
	// Commands mapea el nombre lógico de un comando (el que se expone como
	// endpoint) a su definición concreta para el driver. En el driver
	// generic-tcp, el valor es la cadena cruda a enviar.
	Commands map[string]string
}

// Result es la respuesta de ejecutar un comando.
type Result struct {
	Raw string `json:"raw,omitempty"`
}

// Conn representa una conexión (o capacidad de conexión) a un equipo concreto.
type Conn interface {
	// Do ejecuta un comando lógico ya configurado con sus parámetros.
	Do(ctx context.Context, command string, params map[string]any) (Result, error)
	// Status devuelve el estado actual del equipo.
	Status(ctx context.Context) (map[string]any, error)
	// Close libera los recursos asociados.
	Close() error
}

// Driver sabe cómo crear conexiones a un tipo de equipo.
type Driver interface {
	Connect(ctx context.Context, cfg DeviceConfig) (Conn, error)
}

// CommandSpec describe un comando conocido de un driver: el nombre lógico
// sugerido, el valor que va en la configuración (lo que se envía al equipo) y
// una descripción legible. Sirve para que la UI ofrezca comandos predefinidos
// en lugar de obligar a teclear el protocolo a mano.
type CommandSpec struct {
	Name        string // nombre lógico sugerido, p. ej. "power_on"
	Value       string // valor a poner en la config, p. ej. "POWR 1"
	Description string // descripción legible
}

// Cataloger lo implementan (opcionalmente) los drivers que exponen un catálogo
// de comandos conocidos. El driver genérico no lo implementa (sus comandos son
// texto libre); PJLink sí.
type Cataloger interface {
	Catalog() []CommandSpec
}

// Catalog devuelve el catálogo de comandos conocidos de un driver, o nil si el
// driver no publica ninguno.
func Catalog(name string) []CommandSpec {
	d, err := Get(name)
	if err != nil {
		return nil
	}
	if c, ok := d.(Cataloger); ok {
		return c.Catalog()
	}
	return nil
}

// registry guarda los drivers disponibles por nombre.
var (
	mu       sync.RWMutex
	registry = map[string]Driver{}
)

// Register da de alta un driver bajo un nombre. Se llama desde init() de cada
// paquete de driver. Hace panic si el nombre está duplicado (error de programa).
func Register(name string, d Driver) {
	mu.Lock()
	defer mu.Unlock()
	if _, dup := registry[name]; dup {
		panic(fmt.Sprintf("drivers: driver duplicado %q", name))
	}
	registry[name] = d
}

// Get devuelve el driver registrado con ese nombre.
func Get(name string) (Driver, error) {
	mu.RLock()
	defer mu.RUnlock()
	d, ok := registry[name]
	if !ok {
		return nil, fmt.Errorf("driver desconocido: %q", name)
	}
	return d, nil
}

// Names lista los nombres de drivers registrados.
func Names() []string {
	mu.RLock()
	defer mu.RUnlock()
	names := make([]string, 0, len(registry))
	for n := range registry {
		names = append(names, n)
	}
	return names
}
