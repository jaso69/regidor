package status

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"jaso-panel/internal/jasorc"
)

// El formato del cable se comprueba con un parser escrito a mano, igual que hace el test
// del original: si el servidor deja de emitir marcos válidos, esto se entera.

type marco struct {
	evento string
	datos  string
}

func parsearMarcos(cuerpo string) []marco {
	var marcos []marco
	for _, bloque := range strings.Split(cuerpo, "\n\n") {
		var evento, datos string
		for _, linea := range strings.Split(bloque, "\n") {
			switch {
			case strings.HasPrefix(linea, ":"):
				continue // latido
			case strings.HasPrefix(linea, "event:"):
				evento = strings.TrimSpace(strings.TrimPrefix(linea, "event:"))
			case strings.HasPrefix(linea, "data:"):
				datos = strings.TrimSpace(strings.TrimPrefix(linea, "data:"))
			}
		}
		if evento == "" || datos == "" {
			continue
		}
		marcos = append(marcos, marco{evento: evento, datos: datos})
	}
	return marcos
}

// grabadorSeguro es un ResponseWriter con Flusher protegido por candado. Hace falta
// porque el latido escribe desde otra goroutine y `httptest.ResponseRecorder` no es
// seguro para eso (lo destapó el detector de carreras).
type grabadorSeguro struct {
	mu        sync.Mutex
	cabeceras http.Header
	cuerpo    bytes.Buffer
	estado    int
	flushes   int
}

func nuevoGrabador() *grabadorSeguro {
	return &grabadorSeguro{cabeceras: http.Header{}}
}

func (g *grabadorSeguro) Header() http.Header { return g.cabeceras }

func (g *grabadorSeguro) WriteHeader(codigo int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.estado == 0 {
		g.estado = codigo
	}
}

func (g *grabadorSeguro) Write(b []byte) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cuerpo.Write(b)
}

func (g *grabadorSeguro) Flush() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.flushes++
}

func (g *grabadorSeguro) texto() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cuerpo.String()
}

func (g *grabadorSeguro) longitud() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cuerpo.Len()
}

func (g *grabadorSeguro) codigo() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.estado
}

func acortarProtocolo(t *testing.T, latido, reintento time.Duration) {
	t.Helper()
	latidoAntiguo, reintentoAntiguo := Heartbeat, Retry
	Heartbeat, Retry = latido, reintento
	t.Cleanup(func() { Heartbeat, Retry = latidoAntiguo, reintentoAntiguo })
}

func abrir(t *testing.T) (*grabadorSeguro, *Flujo, context.CancelFunc) {
	t.Helper()
	peticion := httptest.NewRequest(http.MethodGet, "/api/panel/stream", nil)
	ctx, cancelar := context.WithCancel(peticion.Context())
	peticion = peticion.WithContext(ctx)

	grabador := nuevoGrabador()
	flujo, err := AbrirFlujo(grabador, peticion)
	if err != nil {
		cancelar()
		t.Fatalf("AbrirFlujo falló: %v", err)
	}
	t.Cleanup(func() { cancelar(); flujo.Cerrar() })
	return grabador, flujo, cancelar
}

func TestAbrirFlujoPoneCabecerasYRetry(t *testing.T) {
	acortarProtocolo(t, time.Hour, 100*time.Millisecond)
	grabador, _, _ := abrir(t)

	cabeceras := grabador.Header()
	if ct := cabeceras.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Errorf("Content-Type = %q", ct)
	}
	if cc := cabeceras.Get("Cache-Control"); !strings.Contains(cc, "no-cache") {
		t.Errorf("Cache-Control = %q", cc)
	}
	// nginx bufferiza el flujo por defecto: sin esto, no llega nada al cliente.
	if xab := cabeceras.Get("X-Accel-Buffering"); xab != "no" {
		t.Errorf("X-Accel-Buffering = %q, se esperaba no", xab)
	}
	if codigo := grabador.codigo(); codigo != http.StatusOK {
		t.Errorf("estado = %d, se esperaba 200", codigo)
	}

	cuerpo := grabador.texto()
	if !strings.HasPrefix(cuerpo, "retry: 100\n\n") {
		t.Errorf("el cuerpo debería empezar por «retry: 100», es %q", cuerpo)
	}
	if marcos := parsearMarcos(cuerpo); len(marcos) != 0 {
		t.Errorf("el retry no es un marco: %v", marcos)
	}
}

func TestEnviarEscribeMarcosValidos(t *testing.T) {
	acortarProtocolo(t, time.Hour, time.Second)
	grabador, flujo, _ := abrir(t)

	instantanea := Snapshot{
		Ref:    Ref{ServerID: "s1", DeviceID: "proyector"},
		At:     1700000000000,
		Status: jasorc.DeviceStatus{"reachable": true, "power": "on"},
	}
	if err := flujo.Enviar("update", instantanea); err != nil {
		t.Fatalf("Enviar falló: %v", err)
	}
	fallo := jasorc.Failure{Kind: jasorc.KindDeviceError, Message: "El equipo no respondió.", Retryable: true}
	if err := flujo.Enviar("otro", Snapshot{Ref: instantanea.Ref, At: 1, Status: nil, Error: &fallo}); err != nil {
		t.Fatalf("Enviar falló: %v", err)
	}

	marcos := parsearMarcos(grabador.texto())
	if len(marcos) != 2 {
		t.Fatalf("se esperaban 2 marcos, hay %d: %v", len(marcos), marcos)
	}

	if marcos[0].evento != "update" {
		t.Errorf("evento = %q, se esperaba update", marcos[0].evento)
	}
	var recibido Snapshot
	if err := json.Unmarshal([]byte(marcos[0].datos), &recibido); err != nil {
		t.Fatalf("el data del marco no es JSON: %v", err)
	}
	if recibido.Ref.DeviceID != "proyector" || recibido.At != 1700000000000 {
		t.Errorf("marco mal serializado: %+v", recibido)
	}
	// El nombre de los campos es contrato con el frontend: ref/at/status/error.
	for _, campo := range []string{`"ref"`, `"at"`, `"status"`} {
		if !strings.Contains(marcos[0].datos, campo) {
			t.Errorf("el JSON del marco no lleva %s: %s", campo, marcos[0].datos)
		}
	}
	// Y `error` se omite cuando no lo hay.
	if strings.Contains(marcos[0].datos, `"error"`) {
		t.Errorf("sin error no debería aparecer la clave: %s", marcos[0].datos)
	}
	if !strings.Contains(marcos[1].datos, `"error"`) {
		t.Errorf("con error debería aparecer la clave: %s", marcos[1].datos)
	}
}

func TestElLatidoLlegaComoComentarioYNoEsUnMarco(t *testing.T) {
	acortarProtocolo(t, 5*time.Millisecond, time.Second)
	grabador, _, _ := abrir(t)

	esperarA(t, 300*time.Millisecond, func() bool {
		return strings.Contains(grabador.texto(), ": ping")
	})

	if marcos := parsearMarcos(grabador.texto()); len(marcos) != 0 {
		t.Errorf("el latido no debe contar como marco: %v", marcos)
	}
}

func TestCerrarEsIdempotenteYAvisaUnaSolaVez(t *testing.T) {
	acortarProtocolo(t, time.Hour, time.Second)
	grabador, flujo, _ := abrir(t)

	var (
		mu     sync.Mutex
		avisos int
	)
	flujo.AlCerrar(func() {
		mu.Lock()
		avisos++
		mu.Unlock()
	})

	flujo.Cerrar()
	flujo.Cerrar()

	if !flujo.Cerrado() {
		t.Error("el flujo debería estar cerrado")
	}
	select {
	case <-flujo.Listo():
	default:
		t.Error("Listo debería estar cerrado")
	}

	mu.Lock()
	veces := avisos
	mu.Unlock()
	if veces != 1 {
		t.Errorf("los callbacks de cierre se avisaron %d veces, se esperaba 1", veces)
	}

	// Enviar tras cerrar no escribe nada y no falla (como el original).
	antes := grabador.longitud()
	if err := flujo.Enviar("update", Snapshot{}); err != nil {
		t.Errorf("Enviar tras cerrar no debería fallar: %v", err)
	}
	if grabador.longitud() != antes {
		t.Error("Enviar tras cerrar escribió en el cuerpo")
	}
}

func TestAlCerrarRegistradoDespuesNoSeQuedaColgado(t *testing.T) {
	acortarProtocolo(t, time.Hour, time.Second)
	_, flujo, _ := abrir(t)
	flujo.Cerrar()

	avisado := false
	flujo.AlCerrar(func() { avisado = true })

	if !avisado {
		t.Error("un callback registrado con el flujo ya cerrado debe ejecutarse al vuelo")
	}
}

func TestSinFlusherFallaClaro(t *testing.T) {
	_, err := AbrirFlujo(sinFlusher{}, httptest.NewRequest(http.MethodGet, "/", nil))
	if err == nil {
		t.Fatal("se esperaba un error con una respuesta que no soporta flushing")
	}
	if !strings.Contains(err.Error(), "flushing") {
		t.Errorf("el error debería explicar que falta flushing: %v", err)
	}
}

func TestLaDesconexionDelClienteCierraElFlujo(t *testing.T) {
	acortarProtocolo(t, time.Hour, time.Second)
	_, flujo, cancelar := abrir(t)

	cancelar()

	esperarA(t, time.Second, func() bool { return flujo.Cerrado() })
}

// sinFlusher es un ResponseWriter mínimo, sin Flush.
type sinFlusher struct{ cabeceras http.Header }

func (s sinFlusher) Header() http.Header {
	if s.cabeceras == nil {
		s.cabeceras = http.Header{}
	}
	return s.cabeceras
}
func (sinFlusher) Write(b []byte) (int, error) { return len(b), nil }
func (sinFlusher) WriteHeader(int)             {}

func esperarA(t *testing.T, limite time.Duration, condicion func() bool) {
	t.Helper()
	fin := time.Now().Add(limite)
	for time.Now().Before(fin) {
		if condicion() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("la condición no se cumplió a tiempo")
}
