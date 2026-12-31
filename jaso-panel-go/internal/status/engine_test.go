package status

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"jaso-panel/internal/jasorc"
)

// Portado 1:1 de `apps/server/src/status/engine.test.ts` (13 casos). En vez de los fake
// timers de vitest se inyecta un reloj falso que avanza a mano.

const intervaloPrueba = 40 * time.Millisecond

var (
	proyector = Ref{ServerID: "s1", DeviceID: "proyector"}
	luz       = Ref{ServerID: "s1", DeviceID: "luz"}
)

// --- reloj falso ---

type relojFalso struct {
	mu          sync.Mutex
	ahora       int64
	programados []*programadoFalso
}

type programadoFalso struct {
	mu     sync.Mutex
	cuando int64
	fn     func()
	hecho  bool
}

func (p *programadoFalso) Parar() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.hecho = true
}

func (r *relojFalso) Ahora() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ahora
}

func (r *relojFalso) Programar(d time.Duration, f func()) Programado {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := &programadoFalso{cuando: r.ahora + d.Milliseconds(), fn: f}
	r.programados = append(r.programados, p)
	return p
}

// Avanzar ejecuta, en orden de vencimiento, todo lo programado dentro del tramo. Los
// callbacks pueden programar más (el ciclo siguiente) y también se ejecutan si vencen
// dentro del tramo. El callback corre en la misma goroutine: el sondeo completa antes de
// seguir avanzando, que es lo que hace determinista a este banco de pruebas.
func (r *relojFalso) Avanzar(d time.Duration) {
	objetivo := r.ahora + d.Milliseconds()

	for {
		r.mu.Lock()
		var siguiente *programadoFalso
		var cuandoSiguiente int64
		for _, p := range r.programados {
			p.mu.Lock()
			vencido, cuando := !p.hecho && p.cuando <= objetivo, p.cuando
			p.mu.Unlock()
			if !vencido {
				continue
			}
			if siguiente == nil || cuando < cuandoSiguiente {
				siguiente, cuandoSiguiente = p, cuando
			}
		}
		if siguiente == nil {
			r.ahora = objetivo
			r.mu.Unlock()
			return
		}

		siguiente.mu.Lock()
		siguiente.hecho = true
		fn := siguiente.fn
		siguiente.mu.Unlock()
		r.ahora = cuandoSiguiente
		r.mu.Unlock()

		fn()
	}
}

// --- fuente falsa y colector ---

type fuenteFalsa struct {
	mu        sync.Mutex
	lecturas  map[string]int
	respuesta func(Ref) (jasorc.DeviceStatus, error)
}

func nuevaFuenteFalsa() *fuenteFalsa {
	return &fuenteFalsa{
		lecturas: map[string]int{},
		respuesta: func(Ref) (jasorc.DeviceStatus, error) {
			return jasorc.DeviceStatus{"reachable": true, "power": "on"}, nil
		},
	}
}

func (f *fuenteFalsa) Read(_ context.Context, ref Ref) (jasorc.DeviceStatus, error) {
	f.mu.Lock()
	f.lecturas[ref.DeviceID]++
	respuesta := f.respuesta
	f.mu.Unlock()
	return respuesta(ref)
}

func (f *fuenteFalsa) veces(deviceID string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lecturas[deviceID]
}

func (f *fuenteFalsa) responder(fn func(Ref) (jasorc.DeviceStatus, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.respuesta = fn
}

type colector struct {
	mu   sync.Mutex
	seen []Snapshot
}

func (c *colector) recoger(s Snapshot) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seen = append(c.seen, s)
}

func (c *colector) vistos() []Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]Snapshot(nil), c.seen...)
}

func montar(t *testing.T) (*fuenteFalsa, *Engine, *relojFalso) {
	t.Helper()
	fuente := nuevaFuenteFalsa()
	reloj := &relojFalso{}
	// Sin dispersión: el jitter existe para descorrelacionar equipos en producción, no
	// para que un test tenga que adivinar cuándo cae el siguiente ciclo.
	motor := NewEngine(fuente, Options{
		Interval: intervaloPrueba,
		Reloj:    reloj,
		Random:   func() float64 { return 0 },
	})
	t.Cleanup(motor.Close)
	return fuente, motor, reloj
}

// --- un sondeo por equipo y ciclo ---

func TestVeinteTabletsMirandoLaMismaSalaSonUnSoloGet(t *testing.T) {
	fuente, motor, reloj := montar(t)

	clientes := make([]*colector, 20)
	for i := range clientes {
		clientes[i] = &colector{}
		motor.Subscribe([]Ref{proyector}, clientes[i].recoger)
	}

	reloj.Avanzar(0)
	if got := fuente.veces("proyector"); got != 1 {
		t.Fatalf("lecturas tras el primer ciclo = %d, se esperaba 1", got)
	}

	reloj.Avanzar(intervaloPrueba * 3)
	if got := fuente.veces("proyector"); got != 4 {
		t.Fatalf("lecturas tras cuatro ciclos = %d, se esperaban 4", got)
	}

	// Y las veinte recibieron las cuatro lecturas: compartir el sondeo no es servir menos.
	for i, cliente := range clientes {
		if n := len(cliente.vistos()); n != 4 {
			t.Errorf("el cliente %d vio %d lecturas, se esperaban 4", i, n)
		}
	}
}

func TestDosEquiposDelMismoPanelSeSondeanCadaUnoLoSuyo(t *testing.T) {
	fuente, motor, reloj := montar(t)

	motor.Subscribe([]Ref{proyector, luz}, (&colector{}).recoger)
	reloj.Avanzar(0)

	if fuente.veces("proyector") != 1 || fuente.veces("luz") != 1 {
		t.Errorf("lecturas = proyector:%d luz:%d, se esperaba 1 y 1",
			fuente.veces("proyector"), fuente.veces("luz"))
	}
}

func TestUnRefRepetidoEnElLayoutNoSeSondeaDosVeces(t *testing.T) {
	fuente, motor, reloj := montar(t)

	motor.Subscribe([]Ref{proyector, proyector}, (&colector{}).recoger)
	reloj.Avanzar(0)

	if got := fuente.veces("proyector"); got != 1 {
		t.Errorf("lecturas = %d, se esperaba 1", got)
	}
}

// --- el ciclo se para cuando nadie mira ---

func TestLaUltimaBajaApagaElSondeo(t *testing.T) {
	fuente, motor, reloj := montar(t)

	baja := motor.Subscribe([]Ref{proyector}, (&colector{}).recoger)
	reloj.Avanzar(0)
	if got := fuente.veces("proyector"); got != 1 {
		t.Fatalf("lecturas = %d, se esperaba 1", got)
	}

	baja()
	reloj.Avanzar(intervaloPrueba * 10)

	// Un panel descolgado de la pared deja de costarle nada a jaso-rc.
	if got := fuente.veces("proyector"); got != 1 {
		t.Errorf("lecturas tras la baja = %d, se esperaba que siguiera en 1", got)
	}
}

func TestMientrasQuedeUnClienteElCicloSigue(t *testing.T) {
	fuente, motor, reloj := montar(t)

	baja := motor.Subscribe([]Ref{proyector}, (&colector{}).recoger)
	quedan := &colector{}
	motor.Subscribe([]Ref{proyector}, quedan.recoger)

	reloj.Avanzar(0)
	baja()
	reloj.Avanzar(intervaloPrueba)

	if got := fuente.veces("proyector"); got != 2 {
		t.Errorf("lecturas = %d, se esperaban 2", got)
	}
	if n := len(quedan.vistos()); n != 2 {
		t.Errorf("el cliente que queda vio %d lecturas, se esperaban 2", n)
	}
}

// --- la última lectura se guarda ---

func TestElQueLlegaTardeSeEnganchaALoCachedoSinProvocarLectura(t *testing.T) {
	fuente, motor, reloj := montar(t)

	motor.Subscribe([]Ref{proyector}, (&colector{}).recoger)
	reloj.Avanzar(0)

	motor.Subscribe([]Ref{proyector}, (&colector{}).recoger)
	reloj.Avanzar(0)

	if got := fuente.veces("proyector"); got != 1 {
		t.Errorf("lecturas = %d, se esperaba 1 (el tarde se engancha a la caché)", got)
	}
	conocido := motor.Known([]Ref{proyector})
	if conocido[0].Status["power"] != "on" {
		t.Errorf("estado cacheado = %v, se esperaba power=on", conocido[0].Status)
	}
}

func TestVolverConLaCacheFrescaEsperaLoQueQuedabaDeCiclo(t *testing.T) {
	fuente, motor, reloj := montar(t)

	baja := motor.Subscribe([]Ref{proyector}, (&colector{}).recoger)
	reloj.Avanzar(0)
	baja()

	reloj.Avanzar(intervaloPrueba - 10*time.Millisecond)
	motor.Subscribe([]Ref{proyector}, (&colector{}).recoger)
	reloj.Avanzar(0)
	if got := fuente.veces("proyector"); got != 1 {
		t.Errorf("lecturas = %d, no debería releerse todavía", got)
	}

	reloj.Avanzar(10 * time.Millisecond)
	if got := fuente.veces("proyector"); got != 2 {
		t.Errorf("lecturas = %d, se esperaban 2 al cumplirse el ciclo", got)
	}
}

func TestVolverConLaCacheRanciaLeeYa(t *testing.T) {
	fuente, motor, reloj := montar(t)

	baja := motor.Subscribe([]Ref{proyector}, (&colector{}).recoger)
	reloj.Avanzar(0)
	baja()

	reloj.Avanzar(intervaloPrueba * 5)
	motor.Subscribe([]Ref{proyector}, (&colector{}).recoger)
	reloj.Avanzar(0)

	// La pantalla no puede quedarse en blanco esperando a que venza un ciclo viejo.
	if got := fuente.veces("proyector"); got != 2 {
		t.Errorf("lecturas = %d, se esperaban 2 (lectura inmediata)", got)
	}
}

func TestUnEquipoQueNadieHaLelidoSeAnunciaSinEstado(t *testing.T) {
	_, motor, _ := montar(t)

	conocido := motor.Known([]Ref{proyector})
	if len(conocido) != 1 {
		t.Fatalf("se esperaba 1 snapshot, hay %d", len(conocido))
	}
	if conocido[0].At != 0 {
		t.Errorf("at = %d, se esperaba 0", conocido[0].At)
	}
	if conocido[0].Status != nil {
		t.Errorf("status = %v, se esperaba nil (no se inventa)", conocido[0].Status)
	}
	if conocido[0].Ref != proyector {
		t.Errorf("ref = %v, se esperaba %v", conocido[0].Ref, proyector)
	}
}

// --- «no pude preguntar» y «el equipo está caído» son cosas distintas ---

func TestReachableFalseEsUnaRespuestaYLlegaSinError(t *testing.T) {
	fuente, motor, reloj := montar(t)
	fuente.responder(func(Ref) (jasorc.DeviceStatus, error) {
		return jasorc.DeviceStatus{"reachable": false, "error": "dial tcp: connection refused"}, nil
	})

	motor.Subscribe([]Ref{proyector}, (&colector{}).recoger)
	reloj.Avanzar(0)

	snapshot := motor.Known([]Ref{proyector})[0]
	if alcanzable, ok := snapshot.Status.Reachable(); !ok || alcanzable {
		t.Errorf("reachable = %v (presente: %v), se esperaba false", alcanzable, ok)
	}
	if snapshot.Error != nil {
		t.Errorf("error = %v, no debería haberlo: es una respuesta", snapshot.Error)
	}
}

func TestUnFalloDeRedNoDejaUnEstadoRanciosoEnPantalla(t *testing.T) {
	fuente, motor, reloj := montar(t)

	motor.Subscribe([]Ref{proyector}, (&colector{}).recoger)
	reloj.Avanzar(0)

	fuente.responder(func(Ref) (jasorc.DeviceStatus, error) {
		return nil, &jasorc.Error{Kind: jasorc.KindUnreachable}
	})
	reloj.Avanzar(intervaloPrueba)

	// Enseñar «encendido» de hace un ciclo junto a un aviso de fallo llevaría a alguien a
	// pulsar «apagar» sobre un proyector que ya está apagado.
	snapshot := motor.Known([]Ref{proyector})[0]
	if snapshot.Status != nil {
		t.Errorf("status = %v, debería quedar en nil", snapshot.Status)
	}
	if snapshot.Error == nil {
		t.Fatal("se esperaba un error de sondeo")
	}
	if snapshot.Error.Kind != jasorc.KindUnreachable {
		t.Errorf("kind = %q, se esperaba unreachable", snapshot.Error.Kind)
	}
	if !strings.Contains(snapshot.Error.Message, "No se puede contactar") {
		t.Errorf("message = %q", snapshot.Error.Message)
	}
	if !snapshot.Error.Retryable {
		t.Error("no poder contactar es reintentable")
	}
}

func TestElCicloSobreviveAlErrorYSigueReintentando(t *testing.T) {
	fuente, motor, reloj := montar(t)
	fuente.responder(func(Ref) (jasorc.DeviceStatus, error) {
		return nil, &jasorc.Error{Kind: jasorc.KindDeviceError}
	})

	cliente := &colector{}
	motor.Subscribe([]Ref{proyector}, cliente.recoger)

	reloj.Avanzar(intervaloPrueba * 2)
	if got := fuente.veces("proyector"); got != 3 {
		t.Errorf("lecturas = %d, se esperaban 3", got)
	}
	if n := len(cliente.vistos()); n != 3 {
		t.Errorf("el cliente vio %d avisos, se esperaban 3", n)
	}
}

func TestUnServidorBorradoMientrasUnPanelLoMiraNoTumbaElMotor(t *testing.T) {
	fuente, motor, reloj := montar(t)
	// El registro falla con un error normal (servidor desconocido), no con un *jasorc.Error.
	fuente.responder(func(Ref) (jasorc.DeviceStatus, error) {
		return nil, errors.New("servidor desconocido: s1")
	})

	motor.Subscribe([]Ref{proyector}, (&colector{}).recoger)
	reloj.Avanzar(0)

	fallo := motor.Known([]Ref{proyector})[0].Error
	if fallo == nil {
		t.Fatal("se esperaba un error de sondeo")
	}
	if fallo.Kind != jasorc.KindServerError {
		t.Errorf("kind = %q, se esperaba server_error", fallo.Kind)
	}
	if fallo.Retryable {
		t.Error("un servidor borrado no es reintentable tal cual")
	}
}

// Tras una orden no se espera al ciclo: se vuelve a leer enseguida, y una sola vez aunque lleguen muchas.
func TestRefreshTrasUnaOrden(t *testing.T) {
	reloj := &relojFalso{}
	leidas := 0
	var e *Engine
	durante := false
	e = NewEngine(fuenteFn(func(Ref) {
		leidas++
		if durante {
			durante = false
			e.Refresh(proyector)
		}
	}), Options{Interval: 5 * time.Second, Reloj: reloj, Random: func() float64 { return 0 }})
	e.Refresh(proyector) // nadie lo mira: nada
	defer e.Subscribe([]Ref{proyector}, func(Snapshot) {})()
	reloj.Avanzar(time.Second)
	for range 5 {
		e.Refresh(proyector)
		reloj.Avanzar(100 * time.Millisecond)
	}
	if leidas != 1 {
		t.Fatalf("leídas = %d: mientras llegan órdenes se espera", leidas)
	}
	reloj.Avanzar(300 * time.Millisecond)
	if leidas != 2 {
		t.Fatalf("leídas = %d tras la última orden", leidas)
	}
	// Después, tres veces más seguidas, por si tarda en hacerlo, y vuelta al ciclo.
	for i, espera := range []time.Duration{2, 2, 2, 5} {
		reloj.Avanzar(espera*time.Second - time.Millisecond)
		if leidas != 2+i {
			t.Fatalf("leídas = %d antes de tiempo", leidas)
		}
		reloj.Avanzar(time.Millisecond)
		if leidas != 3+i {
			t.Fatalf("leídas = %d en la %dª tras la orden", leidas, i+1)
		}
	}
	// Una orden en mitad de una lectura: esa lectura puede ser de antes, hace falta otra.
	durante = true
	reloj.Avanzar(5400 * time.Millisecond)
	if leidas != 8 {
		t.Fatalf("leídas = %d con una orden en mitad de la lectura", leidas)
	}
}

type fuenteFn func(Ref)

func (f fuenteFn) Read(_ context.Context, ref Ref) (jasorc.DeviceStatus, error) {
	f(ref)
	return jasorc.DeviceStatus{"reachable": true}, nil
}
