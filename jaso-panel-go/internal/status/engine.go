// Package status es el motor de estado compartido: UN `GET /status` por equipo y ciclo,
// lo miren veinte tablets o ninguna.
//
// Espejo de `apps/server/src/status/` (engine.ts y sse.ts). Aquí es donde el servidor
// intermedio deja de ser un peaje: veinte tablets de pared mirando la misma sala son
// veinte clientes que no saben nada unos de otros; si cada una sondease por su cuenta,
// jaso-rc recibiría veinte peticiones por ciclo sobre el mismo socket serie.
package status

import (
	"context"
	"errors"
	"math/rand"
	"sync"
	"time"

	"jaso-panel/internal/jasorc"
	"jaso-panel/internal/servers"
)

// jitterFraction dispersa las lecturas. Los equipos de un panel se suscriben todos en el
// mismo milisegundo, cuando la tablet abre el flujo: con un intervalo exacto se quedarían
// alineados para siempre y jaso-rc recibiría toda la sala en ráfagas. Un 10 % los
// descorrelaciona en pocos ciclos sin que nadie note el retraso.
//
// El SUELO del ciclo (5 s, el timeout de `status` de jaso-rc) no vive aquí sino en
// `config`: es una decisión de configuración, no del motor. Los tests necesitan ciclos de
// milisegundos y el motor no debe impedírselo.
const jitterFraction = 0.1

// Ref identifica un equipo dentro de una instancia de jaso-rc.
type Ref struct {
	ServerID string `json:"serverId"`
	DeviceID string `json:"deviceId"`
}

// Key es la clave con la que se indexa un equipo. Mismo formato que el original
// («serverId» + espacio + «deviceId») para que las cachés coincidan.
func (r Ref) Key() string { return r.ServerID + " " + r.DeviceID }

// Snapshot es lo que el motor sabe de un equipo en un instante.
type Snapshot struct {
	Ref Ref `json:"ref"`
	// At es el instante del último INTENTO de lectura, en milisegundos desde epoch.
	// 0 = todavía no se ha intentado.
	At int64 `json:"at"`
	// Status es nil cuando no se pudo preguntar. Deliberadamente NO se conserva la
	// última lectura buena: una lista de equipos rancia es inofensiva, un estado rancio
	// no. Enseñar «encendido» de hace un minuto junto a un aviso de fallo lleva a alguien
	// a pulsar «apagar» sobre un proyector que ya está apagado.
	Status jasorc.DeviceStatus `json:"status"`
	// Error está presente cuando no se pudo PREGUNTAR por el equipo. Es distinto de
	// `status.reachable == false`, que es una respuesta: preguntamos y el equipo está caído.
	Error *jasorc.Failure `json:"error,omitempty"`
}

// Source es de dónde sale un estado. Un adaptador, para que el motor se pueda probar sin
// red.
type Source interface {
	Read(ctx context.Context, ref Ref) (jasorc.DeviceStatus, error)
}

// RegistrySource lee el estado a través del registro de servidores.
type RegistrySource struct{ registro *servers.Registry }

// NewRegistrySource adapta el registro al motor.
func NewRegistrySource(registro *servers.Registry) RegistrySource {
	return RegistrySource{registro: registro}
}

// Read consulta el estado en vivo del equipo.
func (s RegistrySource) Read(ctx context.Context, ref Ref) (jasorc.DeviceStatus, error) {
	// `Client` falla si el servidor se borró mientras un panel lo miraba: el motor lo
	// convierte en un error de sondeo, no en un pánico.
	cliente, err := s.registro.Client(ref.ServerID)
	if err != nil {
		return nil, err
	}
	return cliente.GetStatus(ctx, ref.DeviceID)
}

// Reloj abstrae el tiempo para poder probar los ciclos sin esperas reales (el original
// usa los *fake timers* de vitest).
type Reloj interface {
	Ahora() int64
	Programar(d time.Duration, f func()) Programado
}

// Programado es un temporizador cancelable.
type Programado interface{ Parar() }

// RelojReal es el reloj de producción.
type RelojReal struct{}

// Ahora devuelve los milisegundos desde epoch.
func (RelojReal) Ahora() int64 { return time.Now().UnixMilli() }

// Programar ejecuta `f` en su propia goroutine tras `d`.
func (RelojReal) Programar(d time.Duration, f func()) Programado {
	return temporizadorReal{temporizador: time.AfterFunc(d, f)}
}

// temporizadorReal adapta *time.Timer a la interfaz Programado (Stop vs Parar).
type temporizadorReal struct{ temporizador *time.Timer }

func (t temporizadorReal) Parar() { t.temporizador.Stop() }

// Options configura el motor.
type Options struct {
	// Interval es el ciclo de sondeo. Sin suelo: el suelo lo pone `config`, y los tests
	// necesitan ciclos de milisegundos.
	Interval time.Duration
	Reloj    Reloj
	Random   func() float64
}

type suscriptor struct {
	id int
	fn func(Snapshot)
}

type vigilancia struct {
	ref          Ref
	suscriptores []suscriptor
	temporizador Programado
	// turno cambia con cada lectura programada: una que ya había vencido al adelantarla no cuenta.
	turno int
	// otra: ha habido una orden mientras se leía, y lo leído puede ser de antes.
	otra bool
	// seguidas son las lecturas que quedan más juntas de lo normal, tras una orden.
	seguidas int
}

type asignacion struct {
	clave string
	id    int
}

// Engine es el motor: cuenta suscriptores por equipo, el primero enciende el ciclo y el
// último lo apaga.
type Engine struct {
	fuente    Source
	intervalo time.Duration
	reloj     Reloj
	aleatorio func() float64

	mu           sync.Mutex
	vigilancias  map[string]*vigilancia
	instantaneas map[string]Snapshot
	siguienteID  int
	cerrado      bool
}

// NewEngine construye el motor.
func NewEngine(fuente Source, opts Options) *Engine {
	reloj := opts.Reloj
	if reloj == nil {
		reloj = RelojReal{}
	}
	aleatorio := opts.Random
	if aleatorio == nil {
		aleatorio = rand.Float64
	}
	return &Engine{
		fuente:       fuente,
		intervalo:    opts.Interval,
		reloj:        reloj,
		aleatorio:    aleatorio,
		vigilancias:  map[string]*vigilancia{},
		instantaneas: map[string]Snapshot{},
	}
}

// Known es lo que ya se sabe de esos equipos, sin provocar ninguna lectura. Es lo primero
// que recibe una tablet al conectarse: la número veinte pinta la sala entera sin que
// jaso-rc se entere de que ha llegado.
func (e *Engine) Known(refs []Ref) []Snapshot {
	e.mu.Lock()
	defer e.mu.Unlock()

	salida := make([]Snapshot, 0, len(refs))
	for _, ref := range refs {
		if snapshot, hay := e.instantaneas[ref.Key()]; hay {
			salida = append(salida, snapshot)
			continue
		}
		salida = append(salida, Snapshot{Ref: ref, At: 0, Status: nil})
	}
	return salida
}

// Subscribe engancha una escucha a esos equipos y devuelve la baja. Llamar a la baja dos
// veces es inofensivo.
func (e *Engine) Subscribe(refs []Ref, escucha func(Snapshot)) (baja func()) {
	e.mu.Lock()
	if e.cerrado {
		e.mu.Unlock()
		return func() {}
	}

	asignaciones := make([]asignacion, 0, len(refs))
	vistos := make(map[string]bool, len(refs))
	for _, ref := range refs {
		clave := ref.Key()
		if vistos[clave] {
			continue
		}
		vistos[clave] = true

		v := e.vigilancias[clave]
		if v == nil {
			v = &vigilancia{ref: ref}
			e.vigilancias[clave] = v
		}
		id := e.siguienteID
		e.siguienteID++
		v.suscriptores = append(v.suscriptores, suscriptor{id: id, fn: escucha})
		asignaciones = append(asignaciones, asignacion{clave: clave, id: id})

		// El primero enciende el ciclo. El resto se cuelga del que ya está en marcha.
		if len(v.suscriptores) == 1 {
			e.programar(v)
		}
	}
	e.mu.Unlock()

	var una sync.Once
	return func() {
		una.Do(func() { e.darDeBaja(asignaciones) })
	}
}

// Close para el motor entero y suelta a todos los suscriptores.
func (e *Engine) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.cerrado = true
	for _, v := range e.vigilancias {
		if v.temporizador != nil {
			v.temporizador.Parar()
		}
		v.suscriptores = nil
	}
	e.vigilancias = map[string]*vigilancia{}
}

func (e *Engine) darDeBaja(asignaciones []asignacion) {
	e.mu.Lock()
	defer e.mu.Unlock()

	for _, a := range asignaciones {
		v := e.vigilancias[a.clave]
		if v == nil {
			continue
		}
		v.suscriptores = sinSuscriptor(v.suscriptores, a.id)
		if len(v.suscriptores) > 0 {
			continue
		}
		// Nadie mira: se para. Un panel descolgado de la pared deja de costarle nada a
		// jaso-rc. La última lectura se conserva para quien vuelva.
		if v.temporizador != nil {
			v.temporizador.Parar()
		}
		delete(e.vigilancias, a.clave)
	}
}

// programar agenda el siguiente ciclo de una vigilancia. Se llama con el candado tomado.
func (e *Engine) programar(v *vigilancia) {
	var restante time.Duration

	if snapshot, hay := e.instantaneas[v.ref.Key()]; hay {
		// Un equipo que se acaba de leer no se relee porque llegue otra tablet: se espera
		// lo que le quedaba de ciclo.
		edad := time.Duration(e.reloj.Ahora()-snapshot.At) * time.Millisecond
		restante = e.intervalo - edad
		if restante < 0 {
			restante = 0
		}
	}
	// Sin lectura previa, `restante` es 0: uno frío se lee ya, que la pantalla está en blanco.

	var retardo time.Duration
	if restante > 0 {
		retardo = restante + time.Duration(e.aleatorio()*float64(e.intervalo)*jitterFraction)
	}
	e.ponerEn(v, retardo)
}

// ponerEn deja programada la lectura, y solo esa. Con el candado tomado.
func (e *Engine) ponerEn(v *vigilancia, retardo time.Duration) {
	if v.temporizador != nil {
		v.temporizador.Parar()
	}
	v.turno++
	turno := v.turno
	v.temporizador = e.reloj.Programar(retardo, func() { e.poll(v, turno) })
}

// trasOrden es lo que se deja a un equipo para que haga lo que se le ha pedido antes de preguntarle.
const trasOrden = 400 * time.Millisecond

// Una tele tarda unos segundos en decir que se ha encendido: tras una orden se pregunta unas veces más seguido.
const (
	seguido  = 2 * time.Second
	seguidas = 3
)

// Refresh adelanta la lectura de un equipo al que se le acaba de mandar algo: el botón de la entrada que
// se ha elegido no puede tardar un ciclo en iluminarse. Mientras siguen llegando órdenes, como al mover
// un fader, se espera a la última.
func (e *Engine) Refresh(ref Ref) {
	e.mu.Lock()
	defer e.mu.Unlock()
	v := e.vigilancias[ref.Key()]
	switch {
	case v == nil || e.cerrado:
	case v.temporizador == nil:
		v.otra = true
	default:
		v.seguidas = seguidas
		e.ponerEn(v, trasOrden)
	}
}

func (e *Engine) poll(v *vigilancia, turno int) {
	e.mu.Lock()
	if turno != v.turno {
		e.mu.Unlock()
		return
	}
	v.temporizador = nil
	if e.cerrado || len(v.suscriptores) == 0 {
		e.mu.Unlock()
		return
	}
	ref := v.ref
	e.mu.Unlock()

	// Fuera del candado: esto sale a la red y puede tardar.
	snapshot := e.leer(ref)
	clave := ref.Key()

	e.mu.Lock()
	// La lectura tarda; en ese hueco el último cliente pudo colgar, o el motor cerrarse.
	// El dato se guarda igualmente: es bueno, y quien vuelva se lo encontrará caliente.
	e.instantaneas[clave] = snapshot
	if e.cerrado || e.vigilancias[clave] != v {
		e.mu.Unlock()
		return
	}
	suscriptores := append([]suscriptor(nil), v.suscriptores...)
	e.mu.Unlock()

	for _, s := range suscriptores {
		s.fn(snapshot)
	}

	e.mu.Lock()
	if !e.cerrado && e.vigilancias[clave] == v && len(v.suscriptores) > 0 {
		if v.otra {
			v.otra = false
			v.seguidas = seguidas
			e.ponerEn(v, trasOrden)
		} else if v.seguidas > 0 && seguido < e.intervalo {
			v.seguidas--
			e.ponerEn(v, seguido)
		} else {
			e.programar(v)
		}
	}
	e.mu.Unlock()
}

func (e *Engine) leer(ref Ref) Snapshot {
	estado, err := e.fuente.Read(context.Background(), ref)
	if err == nil {
		return Snapshot{Ref: ref, At: e.reloj.Ahora(), Status: estado}
	}

	// `reachable: false` NO llega por aquí: eso es un 200 y es una respuesta (§4.4). Aquí
	// solo cae lo que impide preguntar: la red, el token, un servidor borrado.
	var fallo *jasorc.Error
	if errors.As(err, &fallo) {
		failure := fallo.Failure()
		return Snapshot{Ref: ref, At: e.reloj.Ahora(), Error: &failure}
	}
	return Snapshot{Ref: ref, At: e.reloj.Ahora(), Error: &jasorc.Failure{
		Kind:      jasorc.KindServerError,
		Message:   "No se pudo consultar el equipo.",
		Retryable: false,
	}}
}

func sinSuscriptor(lista []suscriptor, id int) []suscriptor {
	salida := lista[:0]
	for _, s := range lista {
		if s.id != id {
			salida = append(salida, s)
		}
	}
	return salida
}
