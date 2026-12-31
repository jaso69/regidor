package commands

import (
	"errors"
	"sync"
	"testing"
	"time"

	"jaso-panel/internal/layout"
)

// Portado 1:1 de `apps/server/src/commands/lock.test.ts` (9 casos).
//
// El original encadena promesas y necesita `await sleep(0)` para ver la limpieza, porque en
// JavaScript ocurre en un microtask posterior. En Go la liberación es síncrona (`defer`),
// así que aquí no hacen falta esas esperas; y el orden de la cola se comprueba con ayudas
// deterministas en vez de confiar en el planificador de goroutines.

var (
	proyector = layout.Ref{ServerID: "s1", DeviceID: "proy"}
	luz       = layout.Ref{ServerID: "s1", DeviceID: "luz"}
)

// traza recoge el orden de ejecución desde varias goroutines.
type traza struct {
	mu     sync.Mutex
	lineas []string
}

func (t *traza) add(linea string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.lineas = append(t.lineas, linea)
}

func (t *traza) ver() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]string(nil), t.lineas...)
}

func esperarA(t *testing.T, limite time.Duration, condicion func() bool, quejarse string) {
	t.Helper()
	fin := time.Now().Add(limite)
	for time.Now().Before(fin) {
		if condicion() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("se agotó el tiempo esperando: %s", quejarse)
}

// esperarCola espera a que haya `n` comandos esperando turno en ese equipo. Es una ayuda
// de caja blanca (el test vive en el mismo paquete) para que el orden de la ráfaga sea
// determinista y no dependa de cuándo el planificador despierte a cada goroutine.
func esperarCola(t *testing.T, cerrojo *DeviceLock, ref layout.Ref, n int) {
	t.Helper()
	esperarA(t, 2*time.Second, func() bool {
		cerrojo.mu.Lock()
		defer cerrojo.mu.Unlock()
		c := cerrojo.cerrojos[ref.Key()]
		return c != nil && len(c.cola) >= n
	}, "a que la cola del equipo crezca")
}

func TestLockSerializaLosComandosDelMismoEquipo(t *testing.T) {
	cerrojo := NewDeviceLock()
	tr := &traza{}
	var wg sync.WaitGroup

	lanzar := func(nombre string, ms int) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = ConCerrojo(cerrojo, proyector, func() (struct{}, error) {
				tr.add("inicio " + nombre)
				time.Sleep(time.Duration(ms) * time.Millisecond)
				tr.add("fin " + nombre)
				return struct{}{}, nil
			})
		}()
	}

	// Una ráfaga de clics no debe solapar dos comandos sobre el mismo socket.
	lanzar("a", 20)
	esperarA(t, time.Second, func() bool { return len(tr.ver()) >= 1 }, "a que arranque a")
	lanzar("b", 1)
	esperarCola(t, cerrojo, proyector, 1)
	lanzar("c", 1)
	esperarCola(t, cerrojo, proyector, 2)
	wg.Wait()

	quiero := []string{"inicio a", "fin a", "inicio b", "fin b", "inicio c", "fin c"}
	if got := tr.ver(); !iguales(got, quiero) {
		t.Errorf("traza = %v, se esperaba %v", got, quiero)
	}
}

func TestLockNoSerializaEquiposDistintos(t *testing.T) {
	cerrojo := NewDeviceLock()
	tr := &traza{}
	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = ConCerrojo(cerrojo, proyector, func() (struct{}, error) {
			time.Sleep(20 * time.Millisecond)
			tr.add("proyector")
			return struct{}{}, nil
		})
	}()
	esperarA(t, time.Second, func() bool { return cerrojo.IsBusy(proyector) }, "a que el proyector esté ocupado")

	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = ConCerrojo(cerrojo, luz, func() (struct{}, error) {
			tr.add("luz")
			return struct{}{}, nil
		})
	}()
	wg.Wait()

	// El equipo lento no bloquea al otro: son sockets distintos.
	if got := tr.ver(); !iguales(got, []string{"luz", "proyector"}) {
		t.Errorf("traza = %v, se esperaba [luz proyector]", got)
	}
}

func TestLockUnComandoFallidoNoEnvenenaLaCola(t *testing.T) {
	cerrojo := NewDeviceLock()

	_, err := ConCerrojo(cerrojo, proyector, func() (struct{}, error) {
		return struct{}{}, errors.New("el equipo no responde")
	})
	if err == nil || err.Error() != "el equipo no responde" {
		t.Fatalf("err = %v, se esperaba el fallo de la tarea", err)
	}

	// El siguiente comando del mismo equipo tiene que poder ejecutarse.
	resultado, err := ConCerrojo(cerrojo, proyector, func() (string, error) { return "ok", nil })
	if err != nil || resultado != "ok" {
		t.Errorf("tras un fallo, el siguiente comando debe correr: (%q, %v)", resultado, err)
	}
}

func TestLockSueltaElEquipoCuandoLaColaSeVacia(t *testing.T) {
	cerrojo := NewDeviceLock()
	if cerrojo.IsBusy(proyector) {
		t.Fatal("un equipo recién empezado no puede estar ocupado")
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = ConCerrojo(cerrojo, proyector, func() (struct{}, error) {
			time.Sleep(10 * time.Millisecond)
			return struct{}{}, nil
		})
	}()
	esperarA(t, time.Second, func() bool { return cerrojo.IsBusy(proyector) }, "a que el equipo esté ocupado")

	wg.Wait()
	if cerrojo.IsBusy(proyector) {
		t.Error("el equipo debería quedar libre al vaciarse la cola")
	}
}

func TestLockPropagaElResultadoACadaTarea(t *testing.T) {
	cerrojo := NewDeviceLock()
	soltar := make(chan struct{})
	resultados := make(chan int, 2)
	var wg sync.WaitGroup

	// La primera toma el turno y se queda dentro hasta que se le diga: así la segunda está
	// garantizado que se encola detrás, y el orden de los resultados es determinista.
	wg.Add(1)
	go func() {
		defer wg.Done()
		resultado, err := ConCerrojo(cerrojo, proyector, func() (int, error) {
			<-soltar
			return 1, nil
		})
		if err != nil {
			t.Errorf("ConCerrojo falló: %v", err)
			return
		}
		resultados <- resultado
	}()
	esperarA(t, time.Second, func() bool { return cerrojo.IsBusy(proyector) }, "a que el primero tome el turno")

	wg.Add(1)
	go func() {
		defer wg.Done()
		resultado, err := ConCerrojo(cerrojo, proyector, func() (int, error) { return 2, nil })
		if err != nil {
			t.Errorf("ConCerrojo falló: %v", err)
			return
		}
		resultados <- resultado
	}()
	esperarCola(t, cerrojo, proyector, 1)

	close(soltar)
	wg.Wait()
	close(resultados)

	var recibidos []int
	for v := range resultados {
		recibidos = append(recibidos, v)
	}
	if len(recibidos) != 2 || recibidos[0] != 1 || recibidos[1] != 2 {
		t.Errorf("resultados = %v, se esperaba [1 2]", recibidos)
	}
}

func TestLockAnunciaOcupadoYLibreUnaVezCadaUno(t *testing.T) {
	cerrojo := NewDeviceLock()
	var (
		mu      sync.Mutex
		eventos []string
	)
	cerrojo.OnBusyChange(func(ref layout.Ref, busy bool) {
		mu.Lock()
		defer mu.Unlock()
		estado := "false"
		if busy {
			estado = "true"
		}
		eventos = append(eventos, ref.DeviceID+" "+estado)
	})

	// Una ráfaga de tres clics: un solo «ocupado» al principio, un solo «libre» al final.
	// Las otras diecinueve tablets no deben ver parpadear el botón entre comando y comando.
	var wg sync.WaitGroup
	lanzar := func(ms int) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = ConCerrojo(cerrojo, proyector, func() (struct{}, error) {
				time.Sleep(time.Duration(ms) * time.Millisecond)
				return struct{}{}, nil
			})
		}()
	}
	lanzar(10)
	esperarA(t, time.Second, func() bool { return cerrojo.IsBusy(proyector) }, "a que arranque el primero")
	lanzar(1)
	esperarCola(t, cerrojo, proyector, 1)
	lanzar(1)
	esperarCola(t, cerrojo, proyector, 2)
	wg.Wait()

	mu.Lock()
	defer mu.Unlock()
	if !iguales(eventos, []string{"proy true", "proy false"}) {
		t.Errorf("eventos = %v, se esperaba [proy true proy false]", eventos)
	}
}

func TestLockUnComandoFallidoTambienSueltaElOcupado(t *testing.T) {
	cerrojo := NewDeviceLock()
	var (
		mu      sync.Mutex
		eventos []string
	)
	cerrojo.OnBusyChange(func(ref layout.Ref, busy bool) {
		mu.Lock()
		defer mu.Unlock()
		estado := "false"
		if busy {
			estado = "true"
		}
		eventos = append(eventos, ref.DeviceID+" "+estado)
	})

	_, err := ConCerrojo(cerrojo, proyector, func() (struct{}, error) {
		return struct{}{}, errors.New("caído")
	})
	if err == nil {
		t.Fatal("se esperaba el fallo")
	}

	// Un equipo que no respondió no puede quedarse marcado como ocupado para siempre.
	mu.Lock()
	defer mu.Unlock()
	if !iguales(eventos, []string{"proy true", "proy false"}) {
		t.Errorf("eventos = %v, se esperaba [proy true proy false]", eventos)
	}
}

func TestLockBusyRefsEnumeraLoQueHayEnVuelo(t *testing.T) {
	cerrojo := NewDeviceLock()
	if got := cerrojo.BusyRefs(); len(got) != 0 {
		t.Fatalf("busyRefs = %v, se esperaba vacío", got)
	}

	finProy := make(chan struct{})
	finLuz := make(chan struct{})
	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = ConCerrojo(cerrojo, proyector, func() (struct{}, error) {
			<-finProy
			return struct{}{}, nil
		})
	}()
	esperarA(t, time.Second, func() bool { return cerrojo.IsBusy(proyector) }, "a que el proyector esté ocupado")

	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = ConCerrojo(cerrojo, luz, func() (struct{}, error) {
			<-finLuz
			return struct{}{}, nil
		})
	}()
	esperarA(t, time.Second, func() bool { return cerrojo.IsBusy(luz) }, "a que la luz esté ocupada")

	if got := nombres(cerrojo.BusyRefs()); !iguales(got, []string{"luz", "proy"}) {
		t.Errorf("busyRefs = %v, se esperaba [luz proy]", got)
	}

	close(finProy)
	esperarA(t, time.Second, func() bool { return !cerrojo.IsBusy(proyector) }, "a que el proyector quede libre")
	if got := nombres(cerrojo.BusyRefs()); !iguales(got, []string{"luz"}) {
		t.Errorf("busyRefs = %v, se esperaba [luz]", got)
	}

	close(finLuz)
	wg.Wait()
	if got := cerrojo.BusyRefs(); len(got) != 0 {
		t.Errorf("busyRefs = %v, se esperaba vacío", got)
	}
}

func TestLockLaBajaDejaDeRecibirAvisos(t *testing.T) {
	cerrojo := NewDeviceLock()
	var (
		mu      sync.Mutex
		eventos []string
	)
	baja := cerrojo.OnBusyChange(func(layout.Ref, bool) {
		mu.Lock()
		defer mu.Unlock()
		eventos = append(eventos, "x")
	})
	baja()

	_, _ = ConCerrojo(cerrojo, proyector, func() (struct{}, error) { return struct{}{}, nil })

	mu.Lock()
	defer mu.Unlock()
	if len(eventos) != 0 {
		t.Errorf("eventos = %v, se esperaba vacío tras la baja", eventos)
	}
}

func iguales(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func nombres(refs []layout.Ref) []string {
	salida := make([]string, 0, len(refs))
	for _, ref := range refs {
		salida = append(salida, ref.DeviceID)
	}
	// Orden estable para poder comparar: el original ordena en el propio test.
	for i := 1; i < len(salida); i++ {
		for j := i; j > 0 && salida[j] < salida[j-1]; j-- {
			salida[j], salida[j-1] = salida[j-1], salida[j]
		}
	}
	return salida
}
