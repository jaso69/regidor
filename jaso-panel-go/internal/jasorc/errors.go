package jasorc

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Error es un fallo al hablar con jaso-rc, ya tipado.
type Error struct {
	Kind ErrorKind
	// Status es el código HTTP; 0 cuando no hubo respuesta.
	Status int
	// Detail es el mensaje tal cual lo dio jaso-rc, en castellano. Útil en el log,
	// no en la UI.
	Detail string
	// Message es lo que ve el operador, si el de su tipo no lo explica.
	Message string
	cause   error
}

func (e *Error) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return ErrorMessages[e.Kind]
}

// Unwrap permite usar errors.Is/As sobre la causa original.
func (e *Error) Unwrap() error { return e.cause }

// Retryable: un equipo caído no es culpa nuestra ni del servidor, reintentar tiene
// sentido; una credencial mal puesta no mejora reintentando.
func (e *Error) Retryable() bool {
	return e.Kind == KindDeviceError || e.Kind == KindUnreachable
}

// Failure lo convierte en la forma que cruza el cable hacia la tablet.
func (e *Error) Failure() Failure {
	return Failure{Kind: e.Kind, Message: e.Error(), Retryable: e.Retryable()}
}

func nuevoError(kind ErrorKind, causa error) *Error {
	return &Error{Kind: kind, cause: causa}
}

// ErrorFromResponse traduce una respuesta de jaso-rc a un error tipado.
//
// La sutileza que da nombre a esta función son los DOS 403 distintos (§3.3, §5):
//
//   - `allow_cidrs` rechaza la IP → 403 en TEXTO PLANO `origen no autorizado`
//   - el token es `readonly`      → 403 con JSON `{"error": "token de solo lectura: …"}`
//
// Significan cosas opuestas —un problema de red frente a un problema de permisos— y
// la única forma de distinguirlos es mirar el `Content-Type`. Interpretar el primero
// como JSON, además, revienta.
func ErrorFromResponse(status int, contentType, body string) *Error {
	esJSON := strings.Contains(contentType, "json")

	var detalle string
	if esJSON {
		detalle = parseErrorField(body)
	} else {
		detalle = strings.TrimSpace(body)
	}

	var kind ErrorKind
	switch status {
	case 401:
		kind = KindUnauthorized
	case 403:
		if esJSON {
			kind = KindReadonly
		} else {
			kind = KindForbiddenNetwork
		}
	case 404:
		kind = KindNotFound
	case 400:
		kind = KindBadRequest
	case 405:
		kind = KindMethodNotAllowed
	case 502:
		// jaso-rc está bien; el EQUIPO no responde. También lo da un comando no configurado.
		kind = KindDeviceError
	default:
		kind = KindServerError
	}
	return &Error{Kind: kind, Status: status, Detail: detalle}
}

// parseErrorField saca el campo "error" de un cuerpo JSON. Un JSON que no parsea es
// tan poco informativo como un cuerpo vacío.
func parseErrorField(body string) string {
	var datos struct {
		Error any `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &datos); err != nil {
		return ""
	}
	if datos.Error == nil {
		return ""
	}
	return fmt.Sprint(datos.Error)
}
