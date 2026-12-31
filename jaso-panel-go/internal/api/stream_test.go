package api

import (
	"fmt"
	"net/http"
	"sort"
	"testing"
	"time"
)

// Portado de `apps/server/src/routes/stream.test.ts` (12 casos). En el original son tests
// de integración sobre la API entera; aquí, igual: arnés con jaso-rc de mentira, sesión de
// administrador, emparejamiento real y un cliente SSE que parsea el cable a mano.

const esperaLarga = 6 * time.Second

func TestElPrimerMarcoEsElEstadoQueYaSeConocia(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	serverID := a.crearServidor()
	credencial := a.emparejar(layoutDeAula(serverID), "tablet")
	a.mock.resetStats()

	flujo := a.conectar(credencial)
	flujo.esperar(t, esperaLarga, func(m []marco) bool { return len(m) >= 1 }, "al primer marco")

	marcos := flujo.ver()
	if marcos[0].Evento != "snapshot" {
		t.Fatalf("el primer marco debería ser el snapshot, es %q", marcos[0].Evento)
	}

	dispositivos, _ := marcos[0].Datos["devices"].([]any)
	if len(dispositivos) != 2 {
		t.Fatalf("el snapshot debería traer los 2 equipos del layout, trae %d", len(dispositivos))
	}
	// Nadie ha mirado esta sala todavía: se anuncia sin estado en vez de inventárselo.
	for _, d := range dispositivos {
		dispositivo, _ := d.(map[string]any)
		if dispositivo["status"] != nil {
			t.Errorf("el estado no debería inventarse: %v", dispositivo)
		}
		if at, _ := dispositivo["at"].(float64); at != 0 {
			t.Errorf("at debería ser 0, es %v", dispositivo["at"])
		}
	}
}

func TestElFlujoSoloHablaDeLosEquiposDelLayout(t *testing.T) {
	a := nuevoArnes(t, 200*time.Millisecond)
	serverID := a.crearServidor()
	credencial := a.emparejar(layoutDeAula(serverID), "tablet")

	flujo := a.conectar(credencial)
	flujo.esperar(t, esperaLarga, func(m []marco) bool { return cuenta(m, "update") >= 2 }, "a dos actualizaciones")

	vistos := map[string]bool{}
	for _, m := range flujo.ver() {
		if dispositivo := dispositivoDe(m); dispositivo != nil {
			vistos[refDe(dispositivo)] = true
		}
	}
	var nombres []string
	for id := range vistos {
		nombres = append(nombres, id)
	}
	sort.Strings(nombres)
	if len(nombres) != 2 || nombres[0] != "luz" || nombres[1] != "proyector" {
		t.Errorf("equipos vistos = %v, se esperaban [luz proyector]", nombres)
	}

	// El proyector del auditorio existe en jaso-rc y el token puede leerlo. La tablet del
	// aula no lo ve porque no está en su layout, no porque se lo hayamos escondido.
	status, _ := a.mock.stats()
	if status["auditorio-proy"] != 0 {
		t.Errorf("no debería sondearse un equipo ajeno al layout: %v", status)
	}
}

func TestElEstadoDelEquipoLlegaEntero(t *testing.T) {
	a := nuevoArnes(t, 200*time.Millisecond)
	serverID := a.crearServidor()
	credencial := a.emparejar(layoutDeAula(serverID), "tablet")

	flujo := a.conectar(credencial)
	flujo.esperar(t, esperaLarga, func(m []marco) bool { return ultimoDe(m, "proyector") != nil }, "al estado del proyector")

	dispositivo := ultimoDe(flujo.ver(), "proyector")
	estado, _ := dispositivo["status"].(map[string]any)
	if estado == nil {
		t.Fatalf("el snapshot no trae estado: %v", dispositivo)
	}
	if alcanzable, _ := estado["reachable"].(bool); !alcanzable {
		t.Errorf("reachable = %v", estado["reachable"])
	}
	// El mapa entero, no solo el badge.
	if estado["power"] != "on" || estado["lamp"] != "1200 1" {
		t.Errorf("el estado llegó incompleto: %v", estado)
	}
}

func TestSinCredencialNoHayFlujo(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	serverID := a.crearServidor()
	a.emparejar(layoutDeAula(serverID), "tablet")

	flujo := a.conectar("")
	if flujo.resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, se esperaba 401", flujo.resp.StatusCode)
	}
}

func TestUnaCredencialRevocadaNoAbreElFlujo(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	serverID := a.crearServidor()
	credencial := a.emparejar(layoutDeAula(serverID), "tablet")

	var listado struct {
		Panels []map[string]any `json:"panels"`
	}
	a.json(http.MethodGet, "/api/panels", nil, nil, &listado)
	if codigo := a.json(http.MethodPost, "/api/panels/"+listado.Panels[0]["id"].(string)+"/revoke",
		nil, nil, nil); codigo != http.StatusOK {
		t.Fatalf("revocar = %d", codigo)
	}

	flujo := a.conectar(credencial)
	if flujo.resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, se esperaba 401", flujo.resp.StatusCode)
	}
}

func TestUnaTabletVeOcuparseYLiberarseElEquipoQuePulsaOtra(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	serverID := a.crearServidor()
	credencial := a.emparejar(layoutDeAula(serverID), "tablet")

	// La tablet A solo mira; la B pulsa el botón.
	mirando := a.conectar(credencial)
	mirando.esperar(t, esperaLarga, func(m []marco) bool { return cuenta(m, "snapshot") == 1 }, "al snapshot")

	if codigo := a.json(http.MethodPost, "/api/panel/widgets/encender/execute", nil,
		map[string]string{"Authorization": "Bearer " + credencial}, nil); codigo != http.StatusOK {
		t.Fatalf("ejecutar = %d, se esperaba 200", codigo)
	}

	// A, que no tocó nada, se enteró de las dos transiciones del equipo.
	mirando.esperar(t, esperaLarga, func(m []marco) bool { return len(ocupadosDe(m, "proyector")) >= 2 }, "al ocupado/libre")
	if estados := ocupadosDe(mirando.ver(), "proyector"); len(estados) != 2 || !estados[0] || estados[1] {
		t.Errorf("busy = %v, se esperaba [true false]", estados)
	}
}

func TestElFlujoSoloAnunciaLosEquiposDelPropioLayout(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	serverID := a.crearServidor()
	credencial := a.emparejar(layoutDeAula(serverID), "tablet")

	flujo := a.conectar(credencial)
	flujo.esperar(t, esperaLarga, func(m []marco) bool { return cuenta(m, "snapshot") == 1 }, "al snapshot")

	a.json(http.MethodPost, "/api/panel/widgets/encender/execute", nil,
		map[string]string{"Authorization": "Bearer " + credencial}, nil)
	flujo.esperar(t, esperaLarga, func(m []marco) bool { return cuenta(m, "busy") >= 2 }, "a los dos avisos de ocupado")

	// Nunca un `busy` de un equipo que no está en el layout de esta tablet.
	for _, m := range flujo.ver() {
		if m.Evento != "busy" {
			continue
		}
		id := refDe(m.Datos)
		if id != "proyector" && id != "luz" {
			t.Errorf("aviso de ocupado de un equipo ajeno: %v", m.Datos)
		}
	}
}

func TestLaTabletQueLlegaConUnComandoEnVueloLoVeEnElSnapshot(t *testing.T) {
	a := nuevoArnes(t, time.Second)
	a.mock.setDispositivos(
		dispositivoMock{ID: "proyector", Driver: "pjlink", Host: "192.168.1.50", Port: 4352,
			Commands: []string{"power_on"}, CommandDelayMs: 400},
		dispositivoMock{ID: "luz", Driver: "dali-load", Host: "", Port: 0, Commands: []string{"on", "level"}},
	)
	serverID := a.crearServidor()
	credencial := a.emparejar(layoutDeAula(serverID), "tablet")

	// Se lanza un comando lento y, sin esperarlo, se conecta una tablet nueva.
	terminado := make(chan int, 1)
	go func() {
		terminado <- a.json(http.MethodPost, "/api/panel/widgets/encender/execute", nil,
			map[string]string{"Authorization": "Bearer " + credencial}, nil)
	}()
	time.Sleep(80 * time.Millisecond) // que el comando arranque y tome el candado

	tarde := a.conectar(credencial)
	tarde.esperar(t, esperaLarga, func(m []marco) bool { return cuenta(m, "snapshot") == 1 }, "al snapshot de la tardía")

	snapshot := tarde.ver()[0]
	ocupados, _ := snapshot.Datos["busy"].([]any)
	if len(ocupados) != 1 {
		t.Fatalf("el snapshot debería traer 1 equipo ocupado, trae %d: %v", len(ocupados), snapshot.Datos["busy"])
	}
	referencia, _ := ocupados[0].(map[string]any)
	if id, _ := referencia["deviceId"].(string); id != "proyector" {
		t.Errorf("el equipo ocupado es %q, se esperaba proyector", id)
	}

	if codigo := <-terminado; codigo != http.StatusOK {
		t.Errorf("ejecutar = %d", codigo)
	}
}

func TestReachableFalseEsUnaRespuestaNoUnErrorDelFlujo(t *testing.T) {
	a := nuevoArnes(t, 200*time.Millisecond)
	a.mock.setDispositivos(
		dispositivoMock{ID: "proyector", Driver: "pjlink", Host: "h", Port: 1,
			Commands: []string{"power_on"}, Down: "status_unreachable"},
		dispositivoMock{ID: "luz", Driver: "dali-load", Host: "", Port: 0, Commands: []string{"on", "level"}},
	)
	serverID := a.crearServidor()
	credencial := a.emparejar(layoutDeAula(serverID), "tablet")

	flujo := a.conectar(credencial)
	flujo.esperar(t, esperaLarga, func(m []marco) bool { return ultimoDe(m, "proyector") != nil }, "al estado del proyector")

	dispositivo := ultimoDe(flujo.ver(), "proyector")
	estado, _ := dispositivo["status"].(map[string]any)
	if alcanzable, _ := estado["reachable"].(bool); alcanzable {
		t.Errorf("reachable = %v, se esperaba false", estado["reachable"])
	}
	if dispositivo["error"] != nil {
		t.Errorf("no debería haber error: es una respuesta: %v", dispositivo["error"])
	}
}

func TestUn502SiEsUnErrorYNoArrastraEstadoRancioso(t *testing.T) {
	a := nuevoArnes(t, 200*time.Millisecond)
	a.mock.setDispositivos(
		dispositivoMock{ID: "proyector", Driver: "pjlink", Host: "h", Port: 1,
			Commands: []string{"power_on"}, Down: "http_502"},
		dispositivoMock{ID: "luz", Driver: "dali-load", Host: "", Port: 0, Commands: []string{"on", "level"}},
	)
	serverID := a.crearServidor()
	credencial := a.emparejar(layoutDeAula(serverID), "tablet")

	flujo := a.conectar(credencial)
	flujo.esperar(t, esperaLarga, func(m []marco) bool { return ultimoDe(m, "proyector") != nil }, "al estado del proyector")

	dispositivo := ultimoDe(flujo.ver(), "proyector")
	if dispositivo["status"] != nil {
		t.Errorf("no debe quedar un estado rancioso: %v", dispositivo["status"])
	}
	fallo, _ := dispositivo["error"].(map[string]any)
	if fallo == nil {
		t.Fatalf("se esperaba un error en el snapshot: %v", dispositivo)
	}
	if fallo["kind"] != "device_error" {
		t.Errorf("kind = %v, se esperaba device_error", fallo["kind"])
	}
	if reintentable, _ := fallo["retryable"].(bool); !reintentable {
		t.Errorf("retryable = %v, se esperaba true", fallo["retryable"])
	}
}

func TestLasDiecinueveSeEnganchanALaLecturaDeLaPrimera(t *testing.T) {
	const ciclo = 120 * time.Millisecond
	a := nuevoArnes(t, ciclo)
	serverID := a.crearServidor()
	credencial := a.emparejar(layoutDeAula(serverID), "tablet")
	a.mock.resetStats()

	// La primera enciende el ciclo. Se espera a que las dos lecturas hayan ocurrido.
	primera := a.conectar(credencial)
	primera.esperar(t, esperaLarga, func(m []marco) bool { return cuenta(m, "update") >= 2 }, "a dos lecturas")

	status, _ := a.mock.stats()
	if status["proyector"] != 1 || status["luz"] != 1 {
		t.Fatalf("lecturas = %v, se esperaba una de cada equipo", status)
	}

	// Y ahora las otras diecinueve, dentro del mismo ciclo.
	resto := make([]*flujo, 19)
	for i := range resto {
		resto[i] = a.conectar(credencial)
	}
	for i, f := range resto {
		numero := i
		f.esperar(t, esperaLarga, func(m []marco) bool { return cuenta(m, "snapshot") == 1 },
			fmt.Sprintf("al snapshot de la tablet %d", numero))
	}

	// jaso-rc no se ha enterado de que han llegado, y ninguna pinta una sala en blanco.
	status, _ = a.mock.stats()
	if status["proyector"] != 1 || status["luz"] != 1 {
		t.Errorf("jaso-rc se enteró de que llegaron: %v", status)
	}
	for i, f := range resto {
		snapshot := f.ver()[0]
		dispositivos, _ := snapshot.Datos["devices"].([]any)
		if len(dispositivos) != 2 {
			t.Errorf("la tablet %d recibió %d equipos", i, len(dispositivos))
			continue
		}
		for _, d := range dispositivos {
			dispositivo, _ := d.(map[string]any)
			estado, _ := dispositivo["status"].(map[string]any)
			if estado == nil {
				t.Errorf("la tablet %d no traía estado en el snapshot: %v", i, dispositivo)
				continue
			}
			if alcanzable, _ := estado["reachable"].(bool); !alcanzable {
				t.Errorf("la tablet %d traía reachable=%v", i, estado["reachable"])
			}
		}
	}

	// Tres ciclos más de reloj, con las veinte colgadas del flujo.
	time.Sleep(ciclo*3 + ciclo/3)

	// Aquí está el motivo de que exista el servidor intermedio: veinte tablets × cuatro
	// ciclos serían ochenta peticiones. El jitter del 10 % deja el margen de este rango.
	status, _ = a.mock.stats()
	lecturas := status["proyector"]
	if lecturas < 3 || lecturas > 5 {
		t.Errorf("lecturas = %d, se esperaban entre 3 y 5", lecturas)
	}

	// Y compartir el sondeo no es servir menos: cada tablet vio todas las lecturas. Las
	// diecinueve tardías se perdieron la primera como `update`, pero la traían en el
	// `snapshot`, que es justamente por lo que no hubo que repetirla.
	if n := len(actualizacionesDe(primera.ver(), "proyector")); n != lecturas {
		t.Errorf("la primera vio %d actualizaciones, se esperaban %d", n, lecturas)
	}
	for i, f := range resto {
		if n := len(actualizacionesDe(f.ver(), "proyector")); n != lecturas-1 {
			t.Errorf("la tablet %d vio %d actualizaciones, se esperaban %d", i, n, lecturas-1)
		}
	}
}

func TestCuandoCuelganTodasJasoRcDejaDeRecibirPeticiones(t *testing.T) {
	a := nuevoArnes(t, 60*time.Millisecond)
	serverID := a.crearServidor()
	credencial := a.emparejar(layoutDeAula(serverID), "tablet")

	flujos := make([]*flujo, 3)
	for i := range flujos {
		flujos[i] = a.conectar(credencial)
	}
	for i, f := range flujos {
		numero := i
		f.esperar(t, esperaLarga, func(m []marco) bool { return cuenta(m, "update") >= 2 },
			fmt.Sprintf("a dos actualizaciones en el flujo %d", numero))
	}

	for _, f := range flujos {
		f.cerrar()
	}
	// El cierre del socket viaja; hay que dejarle llegar antes de contar.
	time.Sleep(200 * time.Millisecond)
	a.mock.resetStats()
	time.Sleep(400 * time.Millisecond) // cinco ciclos

	// Un panel descolgado de la pared deja de costarle nada a jaso-rc.
	status, _ := a.mock.stats()
	if len(status) != 0 {
		t.Errorf("jaso-rc sigue recibiendo peticiones tras colgar todas: %v", status)
	}
}
