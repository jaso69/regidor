// Package commands ejecuta comandos contra los equipos, serializados por equipo.
//
// Espejo de `apps/server/src/commands/` (lock.ts y execute.ts).
package commands

import (
	"sync"

	"jaso-panel/internal/layout"
)

// BusyListener se avisa cuando un equipo pasa a ocupado (true) o vuelve a libre (false).
type BusyListener func(ref layout.Ref, busy bool)

type oyenteOcupado struct {
	id int
	fn BusyListener
}

type cerrojo struct {
	// ocupado mientras haya un comando en vuelo o alguien esperando.
	ocupado bool
	// cola FIFO de quien espera su turno.
	cola []chan struct{}
}

// DeviceLock serializa los comandos por equipo: uno en vuelo, el resto en cola.
//
// Los drivers de jaso-rc ya serializan el acceso al equipo, y una ráfaga de clics encola
// comandos sobre un socket único (§6.3). El candado vive aquí, en el servidor, y no en cada
// tablet: veinte paneles pulsando el mismo botón son veinte clientes distintos, y ninguno
// puede saber lo que están haciendo los otros diecinueve. Por eso también es el único sitio
// que puede avisar a las veinte de que el equipo está ocupado.
type DeviceLock struct {
	mu          sync.Mutex
	cerrojos    map[string]*cerrojo
	ocupados    map[string]layout.Ref
	oyentes     []oyenteOcupado
	siguienteID int
}

// NewDeviceLock crea el candado.
func NewDeviceLock() *DeviceLock {
	return &DeviceLock{
		cerrojos: map[string]*cerrojo{},
		ocupados: map[string]layout.Ref{},
	}
}

// IsBusy dice si el equipo tiene un comando en vuelo o en cola.
func (l *DeviceLock) IsBusy(ref layout.Ref) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	c, hay := l.cerrojos[ref.Key()]
	return hay && c.ocupado
}

// BusyRefs enumera los equipos ocupados ahora mismo. Es lo que recibe una tablet que llega
// tarde: sin esto, vería el botón habilitado y encolaría a ciegas.
func (l *DeviceLock) BusyRefs() []layout.Ref {
	l.mu.Lock()
	defer l.mu.Unlock()
	salida := make([]layout.Ref, 0, len(l.ocupados))
	for _, ref := range l.ocupados {
		salida = append(salida, ref)
	}
	return salida
}

// OnBusyChange suscribe una escucha y devuelve la baja.
func (l *DeviceLock) OnBusyChange(escucha BusyListener) (baja func()) {
	l.mu.Lock()
	id := l.siguienteID
	l.siguienteID++
	l.oyentes = append(l.oyentes, oyenteOcupado{id: id, fn: escucha})
	l.mu.Unlock()

	var una sync.Once
	return func() {
		una.Do(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			salida := l.oyentes[:0]
			for _, o := range l.oyentes {
				if o.id != id {
					salida = append(salida, o)
				}
			}
			l.oyentes = salida
		})
	}
}

// Adquirir toma el turno del equipo y devuelve cómo soltarlo. Es FIFO: quien llega antes,
// pasa antes, aunque el de delante tarde.
func (l *DeviceLock) Adquirir(ref layout.Ref) (soltar func()) {
	clave := ref.Key()

	l.mu.Lock()
	c, hay := l.cerrojos[clave]
	if !hay {
		c = &cerrojo{}
		l.cerrojos[clave] = c
	}
	if !c.ocupado {
		// El equipo pasa a ocupado con el primero de la ráfaga; los que se encolan detrás
		// ya lo encontraron ocupado y no reanuncian nada.
		c.ocupado = true
		l.ocupados[clave] = ref
		oyentes := append([]oyenteOcupado(nil), l.oyentes...)
		l.mu.Unlock()
		emitir(oyentes, ref, true)
		return func() { l.soltar(clave, ref) }
	}

	espera := make(chan struct{})
	c.cola = append(c.cola, espera)
	l.mu.Unlock()

	<-espera
	return func() { l.soltar(clave, ref) }
}

func (l *DeviceLock) soltar(clave string, ref layout.Ref) {
	l.mu.Lock()
	c, hay := l.cerrojos[clave]
	if !hay {
		l.mu.Unlock()
		return
	}
	if len(c.cola) > 0 {
		// Solo lo suelta el último de la cola: si otro encadenó detrás, el equipo sigue
		// ocupado y el siguiente entra sin que las demás tablets vean parpadear el botón.
		siguiente := c.cola[0]
		c.cola = c.cola[1:]
		l.mu.Unlock()
		close(siguiente)
		return
	}

	delete(l.cerrojos, clave)
	delete(l.ocupados, clave)
	oyentes := append([]oyenteOcupado(nil), l.oyentes...)
	l.mu.Unlock()
	emitir(oyentes, ref, false)
}

func emitir(oyentes []oyenteOcupado, ref layout.Ref, busy bool) {
	for _, o := range oyentes {
		o.fn(ref, busy)
	}
}

// ConCerrojo ejecuta `tarea` con el turno del equipo tomado, y lo suelta pase lo que pase.
//
// Un comando que falla no debe envenenar la cola: el siguiente se ejecuta igual. `soltar`
// va en un defer precisamente para eso.
func ConCerrojo[T any](l *DeviceLock, ref layout.Ref, tarea func() (T, error)) (T, error) {
	soltar := l.Adquirir(ref)
	defer soltar()
	return tarea()
}
