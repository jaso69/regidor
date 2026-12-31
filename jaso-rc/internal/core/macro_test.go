package core

import (
	"io"
	"log/slog"
	"net"
	"testing"
	"time"

	"jaso-rc/internal/config"
)

// testLogger silencia los logs del Runner en los tests.
func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// listenEcho levanta un equipo simulado: acepta la conexión y lee lo que llegue.
// Devuelve el puerto en el que escucha.
func listenEcho(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("no se pudo abrir el equipo simulado: %v", err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				buf := make([]byte, 256)
				_, _ = c.Read(buf)
			}()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

// waitForRun espera a que la ejecución termine (las macros corren en segundo
// plano) y devuelve su estado final.
func waitForRun(t *testing.T, rn *Runner, macroID string) *Run {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		run, ok := rn.Status(macroID)
		if ok && run.Done() {
			return run
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("la macro %q no terminó a tiempo", macroID)
	return nil
}

// newRunnerWith monta un Manager con los equipos y macros dados, y su Runner.
func newRunnerWith(t *testing.T, devs []config.Device, macros []config.Macro) *Runner {
	t.Helper()
	mgr := newTempManager(t, nil, devs)
	if err := mgr.ApplyMacros(macros); err != nil {
		t.Fatalf("ApplyMacros falló: %v", err)
	}
	return NewRunner(mgr, testLogger())
}

// El camino feliz: todos los pasos correctos, incluida una espera.
func TestRunnerHappyPath(t *testing.T) {
	port := listenEcho(t)
	devs := []config.Device{tcpDevice("proy", "127.0.0.1", port)}
	macros := []config.Macro{{ID: "encender", Steps: []config.MacroStep{
		{Device: "proy", Command: "ping"},
		{WaitMS: 50},
		{Device: "proy", Command: "ping"},
	}}}
	rn := newRunnerWith(t, devs, macros)

	started, err := rn.Start("encender")
	if err != nil {
		t.Fatalf("Start falló: %v", err)
	}
	if started.Status != StatusRunning {
		t.Fatalf("Start debería devolver la ejecución en marcha, dio %q", started.Status)
	}

	run := waitForRun(t, rn, "encender")
	if run.Status != StatusOK {
		t.Fatalf("esperaba %q, dio %q (%+v)", StatusOK, run.Status, run.Steps)
	}
	if len(run.Steps) != 3 {
		t.Fatalf("esperaba 3 pasos, hay %d", len(run.Steps))
	}
	if run.Steps[1].MS < 40 {
		t.Errorf("la espera de 50 ms no se respetó: %d ms", run.Steps[1].MS)
	}
	if run.FinishedAt == nil {
		t.Error("una ejecución terminada debería tener FinishedAt")
	}
}

// on_error: continue — un equipo caído no impide que se ejecute el resto de la
// escena (bajar la pantalla, quitar el mute), pero la ejecución queda marcada.
func TestRunnerContinuesOnError(t *testing.T) {
	port := listenEcho(t)
	devs := []config.Device{
		tcpDevice("caido", "127.0.0.1", 1), // puerto 1: nadie escucha
		tcpDevice("vivo", "127.0.0.1", port),
	}
	macros := []config.Macro{{ID: "sala", OnError: config.OnErrorContinue, Steps: []config.MacroStep{
		{Device: "caido", Command: "ping"},
		{Device: "vivo", Command: "ping"},
	}}}
	rn := newRunnerWith(t, devs, macros)

	if _, err := rn.Start("sala"); err != nil {
		t.Fatalf("Start falló: %v", err)
	}
	run := waitForRun(t, rn, "sala")

	if run.Status != StatusError {
		t.Fatalf("esperaba %q, dio %q", StatusError, run.Status)
	}
	if len(run.Steps) != 2 {
		t.Fatalf("esperaba 2 pasos ejecutados, hay %d", len(run.Steps))
	}
	if run.Steps[0].Status == StatusOK {
		t.Error("el paso del equipo caído debería haber fallado")
	}
	if run.Steps[1].Status != StatusOK {
		t.Errorf("el segundo paso debería haberse ejecutado igualmente: %+v", run.Steps[1])
	}
}

// on_error: abort — la macro se corta en el primer fallo y los pasos que no se
// llegaron a ejecutar se marcan como omitidos (no desaparecen).
func TestRunnerAbortsOnError(t *testing.T) {
	port := listenEcho(t)
	devs := []config.Device{
		tcpDevice("caido", "127.0.0.1", 1),
		tcpDevice("vivo", "127.0.0.1", port),
	}
	macros := []config.Macro{{ID: "sala", OnError: config.OnErrorAbort, Steps: []config.MacroStep{
		{Device: "caido", Command: "ping"},
		{Device: "vivo", Command: "ping"},
	}}}
	rn := newRunnerWith(t, devs, macros)

	if _, err := rn.Start("sala"); err != nil {
		t.Fatalf("Start falló: %v", err)
	}
	run := waitForRun(t, rn, "sala")

	if run.Status != StatusAborted {
		t.Fatalf("esperaba %q, dio %q", StatusAborted, run.Status)
	}
	if len(run.Steps) != 2 {
		t.Fatalf("los pasos omitidos deberían aparecer igualmente: %+v", run.Steps)
	}
	if run.Steps[1].Status != "skipped" {
		t.Errorf("el segundo paso debería estar omitido, está %q", run.Steps[1].Status)
	}
}

// Disparar dos veces la misma macro mientras corre solaparía dos secuencias sobre
// los mismos equipos: la segunda llamada se rechaza.
func TestRunnerRejectsConcurrentRun(t *testing.T) {
	devs := []config.Device{tcpDevice("proy", "127.0.0.1", 9000)}
	macros := []config.Macro{{ID: "lenta", Steps: []config.MacroStep{{WaitMS: 400}}}}
	rn := newRunnerWith(t, devs, macros)

	if _, err := rn.Start("lenta"); err != nil {
		t.Fatalf("Start falló: %v", err)
	}
	if _, err := rn.Start("lenta"); err != ErrMacroRunning {
		t.Fatalf("la segunda llamada debería dar ErrMacroRunning, dio: %v", err)
	}

	run := waitForRun(t, rn, "lenta")
	if run.Status != StatusOK {
		t.Fatalf("la macro debería terminar bien: %q", run.Status)
	}
	// Terminada, se puede volver a lanzar.
	if _, err := rn.Start("lenta"); err != nil {
		t.Fatalf("tras terminar debería poder relanzarse: %v", err)
	}
}

func TestRunnerUnknownMacro(t *testing.T) {
	rn := newRunnerWith(t, nil, nil)
	if _, err := rn.Start("no-existe"); err != ErrMacroNotFound {
		t.Fatalf("esperaba ErrMacroNotFound, dio: %v", err)
	}
}

// La ejecución se puede consultar por su id (el que devuelve el 202 de la API).
func TestRunnerGetByID(t *testing.T) {
	macros := []config.Macro{{ID: "m", Steps: []config.MacroStep{{WaitMS: 10}}}}
	rn := newRunnerWith(t, nil, macros)

	started, err := rn.Start("m")
	if err != nil {
		t.Fatalf("Start falló: %v", err)
	}
	waitForRun(t, rn, "m")

	got, ok := rn.Get(started.ID)
	if !ok {
		t.Fatalf("la ejecución %q debería recordarse", started.ID)
	}
	if got.Macro != "m" || !got.Done() {
		t.Fatalf("ejecución inesperada: %+v", got)
	}
	if _, ok := rn.Get("inventado"); ok {
		t.Error("un id inventado no debería encontrarse")
	}
}

// Borrar un equipo que una macro usa dejaría un botón roto en la sala: el guardado
// se rechaza en vez de romper la macro por la espalda.
func TestManagerApplyRejectsBreakingMacro(t *testing.T) {
	mgr := newTempManager(t, nil, []config.Device{tcpDevice("proy", "127.0.0.1", 9000)})
	macros := []config.Macro{{ID: "m", Steps: []config.MacroStep{{Device: "proy", Command: "ping"}}}}
	if err := mgr.ApplyMacros(macros); err != nil {
		t.Fatalf("ApplyMacros falló: %v", err)
	}
	// Quitar el equipo que la macro usa debe fallar, y no tocar nada.
	if err := mgr.Apply(t.Context(), nil); err == nil {
		t.Fatal("borrar un equipo usado por una macro debería fallar")
	}
	if len(mgr.List()) != 1 {
		t.Fatal("el registro no debería haberse tocado tras el rechazo")
	}
	if len(mgr.Macros()) != 1 {
		t.Fatal("las macros no deberían haberse tocado tras el rechazo")
	}
}
