package jasorc

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// Portado 1:1 de `apps/server/src/jasorc/client.test.ts` (16 casos), contra el
// jaso-rc falso de `mock_test.go`.

func clienteDePrueba(t *testing.T, m *mockJasoRc, token string) *Client {
	t.Helper()
	c, err := New(Options{BaseURL: m.baseURL(), Token: token})
	if err != nil {
		t.Fatalf("New falló: %v", err)
	}
	t.Cleanup(c.Close)
	return c
}

// entorno crea el mock con el equipo del original y un cliente con token completo.
func entorno(t *testing.T) (*mockJasoRc, *Client) {
	t.Helper()
	m := nuevoMock(t)
	m.setDevices(mockDevice{
		ID: "proyector-sala1", Driver: "pjlink", Host: "192.168.1.50", Port: 4352,
		Commands: []string{"power_on", "power_off"},
		Status:   map[string]any{"power": "on", "input": "31"},
	})
	return m, clienteDePrueba(t, m, m.token)
}

func esperarKind(t *testing.T, err error, kind ErrorKind) *Error {
	t.Helper()
	if err == nil {
		t.Fatalf("se esperaba un error %q y no hubo error", kind)
	}
	var fallo *Error
	if !errors.As(err, &fallo) {
		t.Fatalf("el error no es *jasorc.Error: %v", err)
	}
	if fallo.Kind != kind {
		t.Fatalf("kind = %q, se esperaba %q (detail: %s)", fallo.Kind, kind, fallo.Detail)
	}
	return fallo
}

// --- camino feliz ---

func TestClienteConsultaHealth(t *testing.T) {
	_, c := entorno(t)

	salud, err := c.Health(context.Background())
	if err != nil {
		t.Fatalf("Health falló: %v", err)
	}
	if salud.Status != "ok" {
		t.Errorf("status = %q, se esperaba ok", salud.Status)
	}
}

func TestClienteListaEquipos(t *testing.T) {
	_, c := entorno(t)

	equipos, err := c.ListDevices(context.Background())
	if err != nil {
		t.Fatalf("ListDevices falló: %v", err)
	}
	if len(equipos) != 1 {
		t.Fatalf("se esperaba 1 equipo, llegaron %d", len(equipos))
	}
	if !reflect.DeepEqual(equipos[0].Commands, []string{"power_on", "power_off"}) {
		t.Errorf("commands = %v", equipos[0].Commands)
	}
}

func TestClienteLeeElEstado(t *testing.T) {
	_, c := entorno(t)

	estado, err := c.GetStatus(context.Background(), "proyector-sala1")
	if err != nil {
		t.Fatalf("GetStatus falló: %v", err)
	}
	quiero := map[string]any{"reachable": true, "power": "on", "input": "31"}
	if !reflect.DeepEqual(map[string]any(estado), quiero) {
		t.Errorf("estado = %v, se esperaba %v", estado, quiero)
	}
}

func TestClienteEjecutaUnComando(t *testing.T) {
	_, c := entorno(t)

	resultado, err := c.RunCommand(context.Background(), "proyector-sala1", "power_on", nil)
	if err != nil {
		t.Fatalf("RunCommand falló: %v", err)
	}
	if resultado.Raw() != "OK power_on" {
		t.Errorf("raw = %q, se esperaba %q", resultado.Raw(), "OK power_on")
	}
}

// --- los dos 403, que significan cosas opuestas ---

func TestClienteTextoSinJSONEsProblemaDeRedNoDeToken(t *testing.T) {
	m, c := entorno(t)
	m.setForbidNetwork(true)

	// El fallo que este test previene: interpretar a ciegas como JSON un cuerpo que no
	// lo es revienta, y el operador acaba persiguiendo un token que estaba bien.
	fallo := esperarKind(t, errorDe(c.ListDevices(context.Background())), KindForbiddenNetwork)
	if fallo.Detail != "origen no autorizado" {
		t.Errorf("detail = %q, se esperaba «origen no autorizado»", fallo.Detail)
	}
	if fallo.Retryable() {
		t.Error("un problema de lista blanca no es reintentable")
	}
}

func TestClienteJSONEsTokenDeSoloLectura(t *testing.T) {
	m, _ := entorno(t)
	soloLectura := clienteDePrueba(t, m, m.readonlyToken)

	fallo := esperarKind(t, errorDe(soloLectura.RunCommand(context.Background(), "proyector-sala1", "power_on", nil)), KindReadonly)
	if !strings.Contains(fallo.Detail, "solo lectura") {
		t.Errorf("detail = %q, debería mencionar «solo lectura»", fallo.Detail)
	}
}

func TestClienteUnTokenDeSoloLecturaSiPuedeLeer(t *testing.T) {
	m, _ := entorno(t)
	soloLectura := clienteDePrueba(t, m, m.readonlyToken)

	equipos, err := soloLectura.ListDevices(context.Background())
	if err != nil {
		t.Fatalf("ListDevices falló: %v", err)
	}
	if len(equipos) != 1 {
		t.Errorf("se esperaba 1 equipo, llegaron %d", len(equipos))
	}
}

func TestClienteLaListaBlancaCortaInclusoHealth(t *testing.T) {
	m, c := entorno(t)
	m.setForbidNetwork(true)

	_, err := c.Health(context.Background())
	esperarKind(t, err, KindForbiddenNetwork)
}

// --- errores restantes ---

func TestCliente401SinTokenValido(t *testing.T) {
	m, _ := entorno(t)
	anonimo := clienteDePrueba(t, m, "inventado")

	esperarKind(t, errorDe(anonimo.ListDevices(context.Background())), KindUnauthorized)
}

func TestCliente404ConEquipoInexistente(t *testing.T) {
	_, c := entorno(t)

	esperarKind(t, errorDe(c.GetStatus(context.Background(), "no-existo")), KindNotFound)
}

func TestCliente502ConComandoNoConfigurado(t *testing.T) {
	_, c := entorno(t)

	fallo := esperarKind(t, errorDe(c.RunCommand(context.Background(), "proyector-sala1", "inventado", nil)), KindDeviceError)
	if !fallo.Retryable() {
		t.Error("un equipo que no responde sí es reintentable")
	}
}

func TestCliente502ConEquipoQueFallaDuro(t *testing.T) {
	m, c := entorno(t)
	m.setDevices(mockDevice{ID: "p", Driver: "pjlink", Host: "h", Port: 1, Commands: []string{"on"}, Down: "http_502"})

	esperarKind(t, errorDe(c.GetStatus(context.Background(), "p")), KindDeviceError)
}

func TestClienteUnreachableSiNoHayServidor(t *testing.T) {
	// Puerto 1 en loopback: no hay nada escuchando.
	caido, err := New(Options{BaseURL: "http://127.0.0.1:1", Token: "x"})
	if err != nil {
		t.Fatalf("New falló: %v", err)
	}
	t.Cleanup(caido.Close)

	fallo := esperarKind(t, errorDe(caido.Health(context.Background())), KindUnreachable)
	if !fallo.Retryable() {
		t.Error("no poder contactar es reintentable")
	}
}

// --- equipo caído ---

func TestClienteEquipoCaidoLlegaComoExitoNoComoError(t *testing.T) {
	// La trampa del §4.4: la mayoría de drivers devuelven 200 con `reachable:false`.
	// Un cliente que solo mire el código HTTP se cree que el proyector está encendido.
	m, c := entorno(t)
	m.setDevices(mockDevice{ID: "p", Driver: "pjlink", Host: "h", Port: 1, Commands: []string{"on"}, Down: "status_unreachable"})

	estado, err := c.GetStatus(context.Background(), "p")
	if err != nil {
		t.Fatalf("GetStatus no debería fallar: %v", err)
	}
	if alcanzable, ok := estado.Reachable(); !ok || alcanzable {
		t.Errorf("reachable = %v (presente: %v), se esperaba false", alcanzable, ok)
	}
	if !strings.Contains(estado.ErrorText(), "connection refused") {
		t.Errorf("error = %q, debería mencionar connection refused", estado.ErrorText())
	}
}

// --- capacidad del token ---

func TestClienteDetectaTokenCompletoSinTocarElEquipo(t *testing.T) {
	m, c := entorno(t)

	capacidad, err := c.ProbeTokenCapability(context.Background(), "proyector-sala1")
	if err != nil {
		t.Fatalf("ProbeTokenCapability falló: %v", err)
	}
	if capacidad != CapabilityFull {
		t.Errorf("capacidad = %q, se esperaba full", capacidad)
	}

	// Lo importante: el sondeo no ejecutó ningún comando real del equipo.
	stats := m.ejecutados()
	if _, hubo := stats["proyector-sala1 power_on"]; hubo {
		t.Error("el sondeo ejecutó power_on")
	}
	if _, hubo := stats["proyector-sala1 power_off"]; hubo {
		t.Error("el sondeo ejecutó power_off")
	}
}

func TestClienteDetectaTokenDeSoloLectura(t *testing.T) {
	m, _ := entorno(t)
	soloLectura := clienteDePrueba(t, m, m.readonlyToken)

	capacidad, err := soloLectura.ProbeTokenCapability(context.Background(), "proyector-sala1")
	if err != nil {
		t.Fatalf("ProbeTokenCapability falló: %v", err)
	}
	if capacidad != CapabilityReadonly {
		t.Errorf("capacidad = %q, se esperaba readonly", capacidad)
	}
}

// --- ayudantes ---

// errorDe descarta el valor y devuelve solo el error, para poder encadenar.
func errorDe[T any](_ T, err error) error { return err }
