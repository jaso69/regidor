// Package jasorc es el cliente de la API HTTP de jaso-rc.
//
// Espejo de `apps/server/src/jasorc/` y de las formas de `packages/shared/src/jasorc.ts`
// (que a su vez son espejo de la API de `jaso-rc/README.md`). No inventar campos aquí: si no
// está en ese documento, no existe en la API.
package jasorc

// DeviceView es un equipo tal y como lo publica jaso-rc.
type DeviceView struct {
	ID     string `json:"id"`
	Driver string `json:"driver"`
	// Vacío en las cargas DALI: no tienen red propia, hablan por su pasarela (§4.2).
	Host string `json:"host"`
	// 0 en las cargas DALI. Nunca mostrar ":0" en la UI.
	Port     int      `json:"port"`
	Commands []string `json:"commands"`
	// Vacío con un jaso-rc anterior, que no lo publica.
	Controls []Control `json:"controls,omitempty"`
}

// Control es un comando listo para ponerlo en un mando. Lo decide jaso-rc (internal/controls).
type Control struct {
	Command   string  `json:"command"`
	Label     string  `json:"label"`
	Kind      string  `json:"kind"`
	Min       float64 `json:"min,omitempty"`
	Max       float64 `json:"max,omitempty"`
	Step      float64 `json:"step,omitempty"`
	StatusKey string  `json:"statusKey,omitempty"`
	Display   string  `json:"display,omitempty"`
	Mute      *Mute   `json:"mute,omitempty"`
	Group     string  `json:"group,omitempty"`
	Release   string  `json:"release,omitempty"`
	Hold      string  `json:"hold,omitempty"`
	// Save graba encima del preset o de la escena: no va puesto, se activa en el diseñador.
	Save string `json:"save,omitempty"`
	// Preset: carga algo guardado en el equipo.
	Preset bool `json:"preset,omitempty"`
	// Steps es lo que hace una macro de la sala: con ello se sabe si ya está todo como ella lo deja.
	Steps []ControlStep `json:"steps,omitempty"`
}

// ControlStep es una orden de una macro. Las esperas no cuentan.
type ControlStep struct {
	Device  string `json:"device"`
	Command string `json:"command"`
}

// Mute es el silencio que acompaña a un fader.
type Mute struct {
	On        string `json:"on"`
	Off       string `json:"off"`
	StatusKey string `json:"statusKey"`
	Light     bool   `json:"light,omitempty"`
}

// HasNetworkAddress dice si el equipo tiene dirección de red propia (una carga DALI
// no la tiene).
func (d DeviceView) HasNetworkAddress() bool { return d.Host != "" && d.Port != 0 }

// DeviceStatus es un mapa ABIERTO: solo `reachable` lo ponen todos los drivers, el
// resto depende del driver, y un driver nuevo traerá claves que hoy no conocemos (§4.4).
type DeviceStatus map[string]any

// Reachable informa de si el equipo respondió. Ausente = no lo dice (no = caído).
func (s DeviceStatus) Reachable() (bool, bool) {
	v, ok := s["reachable"].(bool)
	return v, ok
}

// ErrorText es el error que publica el driver cuando el equipo no responde.
func (s DeviceStatus) ErrorText() string {
	v, ok := s["error"].(string)
	if !ok {
		return ""
	}
	return v
}

// CommandResult es la respuesta de un comando. `raw` NO sirve para confirmar el
// estado del equipo (§4.5).
type CommandResult map[string]any

// Raw es la respuesta cruda del equipo, si la hay.
func (r CommandResult) Raw() string {
	v, ok := r["raw"].(string)
	if !ok {
		return ""
	}
	return v
}

// CommandParams son los parámetros de un comando. Siempre se envían por POST: en GET
// todos llegarían al driver como strings (`"200"` en vez de `200`).
type CommandParams map[string]any

// ErrorKind es un fallo de jaso-rc ya desambiguado.
//
// Dos 403 que se parecen mucho y significan cosas opuestas (§3.3, §5):
//
//   - `forbidden_network`: 403 en TEXTO PLANO, la IP no está en `allow_cidrs`.
//     Es un problema de red, no de credencial. Corta incluso `/health`.
//   - `readonly`: 403 con `{"error": …}`, el token no puede ejecutar comandos.
type ErrorKind string

// Tipos de fallo que jaso-rc sabe producir.
const (
	KindUnreachable      ErrorKind = "unreachable"
	KindUnauthorized     ErrorKind = "unauthorized"
	KindReadonly         ErrorKind = "readonly"
	KindForbiddenNetwork ErrorKind = "forbidden_network"
	KindNotFound         ErrorKind = "not_found"
	// 502: jaso-rc está bien, el EQUIPO no responde. El error más común en producción.
	KindDeviceError      ErrorKind = "device_error"
	KindBadRequest       ErrorKind = "bad_request"
	KindMethodNotAllowed ErrorKind = "method_not_allowed"
	KindServerError      ErrorKind = "server_error"
)

// ErrorMessages es el mensaje que ve el operador, uno por tipo.
var ErrorMessages = map[ErrorKind]string{
	KindUnreachable:      "No se puede contactar con el servidor de control.",
	KindUnauthorized:     "El token no es válido o falta.",
	KindReadonly:         "Este token es de solo lectura y no puede ejecutar comandos.",
	KindForbiddenNetwork: "El servidor de control rechaza nuestra IP: no está en su lista blanca de redes.",
	KindNotFound:         "El equipo no existe en el servidor de control.",
	KindDeviceError:      "El equipo no respondió.",
	KindBadRequest:       "El servidor de control rechazó la petición.",
	KindMethodNotAllowed: "Método no soportado por el servidor de control.",
	KindServerError:      "Fallo interno del servidor de control.",
}

// Failure es un fallo ya tipado, tal y como cruza el cable hacia la tablet.
type Failure struct {
	Kind    ErrorKind `json:"kind"`
	Message string    `json:"message"`
	// Un equipo caído no es culpa nuestra ni del servidor: reintentar tiene sentido.
	Retryable bool `json:"retryable"`
}
