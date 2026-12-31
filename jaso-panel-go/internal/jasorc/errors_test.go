package jasorc

import "testing"

// La traducción de respuestas a errores tipados. El cliente del original no tiene test
// propio para esto (lo cubren los del cliente), pero es la frontera donde un error mal
// clasificado manda al operador a buscar el problema donde no está.
func TestErrorFromResponseDistingueLosDos403(t *testing.T) {
	casos := []struct {
		nombre       string
		status       int
		contentType  string
		body         string
		quiero       ErrorKind
		detalle      string
		reintentable bool
	}{
		{
			nombre: "403 en texto plano: problema de red, no de credencial",
			status: 403, contentType: "text/plain; charset=utf-8",
			body: "origen no autorizado\n", quiero: KindForbiddenNetwork,
			detalle: "origen no autorizado", reintentable: false,
		},
		{
			nombre: "403 con JSON: token de solo lectura",
			status: 403, contentType: "application/json; charset=utf-8",
			body:    `{"error":"token de solo lectura: no puede ejecutar comandos"}`,
			quiero:  KindReadonly,
			detalle: "token de solo lectura: no puede ejecutar comandos", reintentable: false,
		},
		{
			nombre: "401", status: 401, contentType: "application/json",
			body:   `{"error":"token no válido o ausente"}`,
			quiero: KindUnauthorized, detalle: "token no válido o ausente",
		},
		{
			nombre: "404", status: 404, contentType: "application/json",
			body:   `{"error":"equipo no encontrado"}`,
			quiero: KindNotFound, detalle: "equipo no encontrado",
		},
		{
			nombre: "400", status: 400, contentType: "application/json",
			body:   `{"error":"cuerpo JSON inválido"}`,
			quiero: KindBadRequest, detalle: "cuerpo JSON inválido",
		},
		{
			nombre: "405", status: 405, contentType: "application/json",
			body:   `{"error":"método no permitido"}`,
			quiero: KindMethodNotAllowed, detalle: "método no permitido",
		},
		{
			nombre: "502: jaso-rc está bien, el equipo no",
			status: 502, contentType: "application/json",
			body:   `{"error":"el equipo no responde: i/o timeout"}`,
			quiero: KindDeviceError, detalle: "el equipo no responde: i/o timeout", reintentable: true,
		},
		{
			nombre: "500", status: 500, contentType: "application/json",
			body: `{"error":"boom"}`, quiero: KindServerError, detalle: "boom",
		},
		{
			nombre: "302: una redirección es una anomalía, no un salto",
			status: 302, contentType: "text/html",
			body: "<html>", quiero: KindServerError, detalle: "<html>",
		},
		{
			nombre: "JSON sin campo error: detalle vacío, no el cuerpo crudo",
			status: 500, contentType: "application/json",
			body: `{"otra":"cosa"}`, quiero: KindServerError, detalle: "",
		},
		{
			nombre: "JSON ilegible: detalle vacío",
			status: 500, contentType: "application/json",
			body: "no-es-json", quiero: KindServerError, detalle: "",
		},
		{
			nombre: "502 en texto plano: el detalle se recorta",
			status: 502, contentType: "text/plain",
			body: "  el equipo no responde  \n", quiero: KindDeviceError,
			detalle: "el equipo no responde", reintentable: true,
		},
	}

	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			fallo := ErrorFromResponse(caso.status, caso.contentType, caso.body)

			if fallo.Kind != caso.quiero {
				t.Errorf("kind = %q, se esperaba %q", fallo.Kind, caso.quiero)
			}
			if fallo.Detail != caso.detalle {
				t.Errorf("detail = %q, se esperaba %q", fallo.Detail, caso.detalle)
			}
			if fallo.Retryable() != caso.reintentable {
				t.Errorf("retryable = %v, se esperaba %v", fallo.Retryable(), caso.reintentable)
			}
			if fallo.Status != caso.status {
				t.Errorf("status = %d, se esperaba %d", fallo.Status, caso.status)
			}
		})
	}
}

func TestFailureLlevaElMensajeDelCatalogo(t *testing.T) {
	fallo := &Error{Kind: KindForbiddenNetwork, Status: 403, Detail: "origen no autorizado"}

	parte := fallo.Failure()
	if parte.Kind != KindForbiddenNetwork {
		t.Errorf("kind = %q", parte.Kind)
	}
	if parte.Message != ErrorMessages[KindForbiddenNetwork] {
		t.Errorf("message = %q, se esperaba el del catálogo", parte.Message)
	}
	if parte.Retryable {
		t.Error("un 403 de red no es reintentable")
	}
}

func TestTodosLosTiposDeFalloTienenMensaje(t *testing.T) {
	// Un tipo nuevo sin mensaje saldría hacia la tablet como cadena vacía.
	tipos := []ErrorKind{
		KindUnreachable, KindUnauthorized, KindReadonly, KindForbiddenNetwork,
		KindNotFound, KindDeviceError, KindBadRequest, KindMethodNotAllowed, KindServerError,
	}
	for _, kind := range tipos {
		if ErrorMessages[kind] == "" {
			t.Errorf("el tipo %q no tiene mensaje en el catálogo", kind)
		}
	}
	if len(ErrorMessages) != len(tipos) {
		t.Errorf("el catálogo tiene %d mensajes y hay %d tipos", len(ErrorMessages), len(tipos))
	}
}
