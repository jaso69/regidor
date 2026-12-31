package core

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"jaso-rc/internal/config"
	"jaso-rc/internal/drivers"

	// Drivers necesarios para instanciar equipos y pasarelas en los tests.
	_ "jaso-rc/internal/drivers/generictcp"
	_ "jaso-rc/internal/drivers/lunatone"
)

func intp(n int) *int { return &n }

// tcpDevice crea la config de un equipo generic-tcp (que conecta de forma
// perezosa: Build no abre ningún socket real).
func tcpDevice(id, host string, port int) config.Device {
	return config.Device{
		ID:       id,
		Driver:   "generic-tcp",
		Network:  config.Network{Host: host, Port: port, Transport: "tcp"},
		Commands: map[string]string{"ping": "PING\n"},
	}
}

func TestBuildSuccess(t *testing.T) {
	ctx := context.Background()
	cfgs := []config.Device{
		tcpDevice("a", "127.0.0.1", 9000),
		tcpDevice("b", "127.0.0.1", 9001),
	}
	reg, err := Build(ctx, nil, cfgs)
	if err != nil {
		t.Fatalf("Build falló: %v", err)
	}
	defer reg.Close()

	if _, ok := reg.Get("a"); !ok {
		t.Fatal("no se encontró el equipo 'a'")
	}
	// List debe respetar el orden de la configuración.
	list := reg.List()
	if len(list) != 2 || list[0].Cfg.ID != "a" || list[1].Cfg.ID != "b" {
		t.Fatalf("List no respeta el orden de config: %+v", list)
	}
}

func TestBuildUnknownDriver(t *testing.T) {
	cfg := config.Device{
		ID: "x", Driver: "no-existe",
		Network:  config.Network{Host: "h", Port: 1},
		Commands: map[string]string{"a": "b"},
	}
	if _, err := Build(context.Background(), nil, []config.Device{cfg}); err == nil {
		t.Fatal("Build con driver desconocido debería fallar")
	}
}

func TestBuildInvalidBundle(t *testing.T) {
	// Carga DALI que referencia una pasarela inexistente: ValidateBundle debe
	// rechazarla antes de instanciar nada.
	load := config.Device{
		ID: "luz", Driver: "dali-load", Gateway: "fantasma",
		Dali: &config.DaliSpec{Address: intp(5)}, Commands: map[string]string{"on": "max"},
	}
	if _, err := Build(context.Background(), nil, []config.Device{load}); err == nil {
		t.Fatal("Build con pasarela inexistente debería fallar")
	}
}

func TestBuildDaliLoad(t *testing.T) {
	gws := []config.Gateway{{
		ID: "gw1", Driver: "lunatone-dali2",
		Network: config.Network{Host: "127.0.0.1", Port: 80},
	}}
	devs := []config.Device{{
		ID: "luz", Driver: "dali-load", Gateway: "gw1",
		Dali: &config.DaliSpec{Address: intp(5)}, Commands: map[string]string{"on": "max", "off": "off"},
	}}
	reg, err := Build(context.Background(), gws, devs)
	if err != nil {
		t.Fatalf("Build de carga DALI falló: %v", err)
	}
	defer reg.Close()
	if _, ok := reg.Get("luz"); !ok {
		t.Fatal("no se encontró la carga DALI")
	}
	if _, ok := reg.gateways["gw1"]; !ok {
		t.Fatal("la pasarela no quedó registrada")
	}
}

func TestTargetFromSpec(t *testing.T) {
	if _, err := targetFromSpec(nil); err == nil {
		t.Fatal("spec nil debería fallar")
	}
	if _, err := targetFromSpec(&config.DaliSpec{Address: intp(7)}); err != nil {
		t.Fatalf("dirección corta debería ser válida: %v", err)
	}
	if _, err := targetFromSpec(&config.DaliSpec{Group: intp(2)}); err != nil {
		t.Fatalf("grupo debería ser válido: %v", err)
	}
	if _, err := targetFromSpec(&config.DaliSpec{Broadcast: true}); err != nil {
		t.Fatalf("broadcast debería ser válido: %v", err)
	}
	if _, err := targetFromSpec(&config.DaliSpec{}); err == nil {
		t.Fatal("spec sin destino debería fallar")
	}
}

// newTempManager crea un Manager con ficheros temporales de devices/gateways/macros.
func newTempManager(t *testing.T, gws []config.Gateway, devs []config.Device) *Manager {
	t.Helper()
	dir := t.TempDir()
	paths := Paths{
		Devices:  filepath.Join(dir, "devices.yaml"),
		Gateways: filepath.Join(dir, "gateways.yaml"),
		Macros:   filepath.Join(dir, "macros.yaml"),
	}
	mgr, err := NewManager(context.Background(), paths, gws, devs, nil)
	if err != nil {
		t.Fatalf("NewManager falló: %v", err)
	}
	t.Cleanup(mgr.Close)
	return mgr
}

func TestManagerApplyHotReload(t *testing.T) {
	mgr := newTempManager(t, nil, []config.Device{tcpDevice("a", "127.0.0.1", 9000)})

	// Aplica un nuevo conjunto: se persiste y el registro se recarga.
	next := []config.Device{
		tcpDevice("a", "127.0.0.1", 9000),
		tcpDevice("b", "127.0.0.1", 9001),
	}
	if err := mgr.Apply(context.Background(), next); err != nil {
		t.Fatalf("Apply válido falló: %v", err)
	}
	if len(mgr.List()) != 2 {
		t.Fatalf("esperaba 2 equipos tras Apply, hay %d", len(mgr.List()))
	}
	// El fichero debe haberse escrito.
	if _, err := os.Stat(mgr.devPath); err != nil {
		t.Fatalf("devices.yaml no se escribió: %v", err)
	}
	// Debe poder recargarse y contener 'b'.
	reloaded, err := config.LoadDevices(mgr.devPath)
	if err != nil {
		t.Fatalf("no se pudo recargar devices.yaml: %v", err)
	}
	if len(reloaded) != 2 {
		t.Fatalf("devices.yaml persistido con %d equipos, esperaba 2", len(reloaded))
	}
}

func TestManagerApplyInvalidNoChange(t *testing.T) {
	mgr := newTempManager(t, nil, []config.Device{tcpDevice("a", "127.0.0.1", 9000)})

	// Config inválida (id duplicado): Apply debe fallar sin tocar registro ni fichero.
	bad := []config.Device{
		tcpDevice("dup", "127.0.0.1", 9000),
		tcpDevice("dup", "127.0.0.1", 9001),
	}
	if err := mgr.Apply(context.Background(), bad); err == nil {
		t.Fatal("Apply con id duplicado debería fallar")
	}
	// El registro sigue con el equipo original 'a'.
	if _, ok := mgr.Get("a"); !ok {
		t.Fatal("Apply fallido no debe alterar el registro (falta 'a')")
	}
	if len(mgr.List()) != 1 {
		t.Fatalf("registro alterado por un Apply fallido: %d equipos", len(mgr.List()))
	}
}

// daliLoad crea la config de una carga DALI sobre la pasarela indicada.
func daliLoad(id, gw string, addr int) config.Device {
	return config.Device{
		ID: id, Driver: "dali-load", Gateway: gw,
		Dali: &config.DaliSpec{Address: intp(addr)}, Commands: map[string]string{"on": "max"},
	}
}

// lunatoneGW crea la config de una pasarela DALI Lunatone.
func lunatoneGW(id, host string) config.Gateway {
	return config.Gateway{ID: id, Driver: "lunatone-dali2", Network: config.Network{Host: host, Port: 80}}
}

// TestReplaceSwapsBothAtOnce cubre justo lo que Apply/ApplyGateways no pueden
// hacer por separado: cambiar a la vez las pasarelas y las cargas que las
// referencian (el caso de restaurar una copia de seguridad).
func TestReplaceSwapsBothAtOnce(t *testing.T) {
	mgr := newTempManager(t,
		[]config.Gateway{lunatoneGW("gw-viejo", "127.0.0.1")},
		[]config.Device{daliLoad("luz", "gw-viejo", 5)})

	gws := []config.Gateway{lunatoneGW("gw-nuevo", "127.0.0.2")}
	devs := []config.Device{daliLoad("luz", "gw-nuevo", 7), tcpDevice("proyector", "127.0.0.1", 9000)}
	if err := mgr.Replace(context.Background(), gws, devs, nil); err != nil {
		t.Fatalf("Replace válido falló: %v", err)
	}

	// Registro en caliente: la carga apunta ya a la pasarela nueva.
	if len(mgr.List()) != 2 {
		t.Fatalf("esperaba 2 equipos tras Replace, hay %d", len(mgr.List()))
	}
	if gwList := mgr.Gateways(); len(gwList) != 1 || gwList[0].ID != "gw-nuevo" {
		t.Fatalf("pasarelas no sustituidas: %+v", gwList)
	}
	// Ambos ficheros persistidos y recargables.
	reDevs, err := config.LoadDevices(mgr.devPath)
	if err != nil {
		t.Fatalf("no se pudo recargar devices.yaml: %v", err)
	}
	reGws, err := config.LoadGateways(mgr.gwPath)
	if err != nil {
		t.Fatalf("no se pudo recargar gateways.yaml: %v", err)
	}
	if err := config.ValidateBundle(reGws, reDevs); err != nil {
		t.Fatalf("lo persistido por Replace no es un conjunto válido: %v", err)
	}
}

// TestReplaceResetEmpties comprueba el reset: sin equipos ni pasarelas.
func TestReplaceResetEmpties(t *testing.T) {
	mgr := newTempManager(t,
		[]config.Gateway{lunatoneGW("gw1", "127.0.0.1")},
		[]config.Device{daliLoad("luz", "gw1", 5), tcpDevice("proy", "127.0.0.1", 9000)})

	if err := mgr.Replace(context.Background(), nil, nil, nil); err != nil {
		t.Fatalf("reset falló: %v", err)
	}
	if len(mgr.List()) != 0 || len(mgr.Gateways()) != 0 {
		t.Fatalf("el reset debe dejar el sistema vacío: %d equipos, %d pasarelas",
			len(mgr.List()), len(mgr.Gateways()))
	}
	if devs, err := config.LoadDevices(mgr.devPath); err != nil || len(devs) != 0 {
		t.Fatalf("devices.yaml tras el reset: %d equipos, err=%v", len(devs), err)
	}
	if gws, err := config.LoadGateways(mgr.gwPath); err != nil || len(gws) != 0 {
		t.Fatalf("gateways.yaml tras el reset: %d pasarelas, err=%v", len(gws), err)
	}
}

// TestReplaceInvalidNoChange: una copia incoherente (carga huérfana) no debe
// tocar ni el registro vivo ni los ficheros.
func TestReplaceInvalidNoChange(t *testing.T) {
	mgr := newTempManager(t,
		[]config.Gateway{lunatoneGW("gw1", "127.0.0.1")},
		[]config.Device{daliLoad("luz", "gw1", 5)})

	// La carga referencia una pasarela que no viene en el conjunto.
	err := mgr.Replace(context.Background(), nil, []config.Device{daliLoad("luz", "gw-fantasma", 5)}, nil)
	if err == nil {
		t.Fatal("Replace con una carga huérfana debería fallar")
	}
	if len(mgr.Gateways()) != 1 || len(mgr.List()) != 1 {
		t.Fatal("un Replace fallido no debe alterar el registro")
	}
	if _, err := os.Stat(mgr.devPath); !os.IsNotExist(err) {
		t.Fatal("un Replace fallido no debe escribir devices.yaml")
	}
}

func TestApplyGatewaysOrphanProtection(t *testing.T) {
	gws := []config.Gateway{{
		ID: "gw1", Driver: "lunatone-dali2",
		Network: config.Network{Host: "127.0.0.1", Port: 80},
	}}
	load := config.Device{
		ID: "luz", Driver: "dali-load", Gateway: "gw1",
		Dali: &config.DaliSpec{Address: intp(5)}, Commands: map[string]string{"on": "max"},
	}
	mgr := newTempManager(t, gws, []config.Device{load})

	// Quitar la pasarela dejaría la carga huérfana → debe fallar.
	if err := mgr.ApplyGateways(context.Background(), nil); err == nil {
		t.Fatal("borrar una pasarela en uso debería fallar (carga huérfana)")
	}
	// La pasarela sigue presente.
	if len(mgr.Gateways()) != 1 {
		t.Fatalf("ApplyGateways fallido no debe alterar las pasarelas: %d", len(mgr.Gateways()))
	}
}

// --- Credenciales: literal en la config, secreto resuelto en el driver ---

// spyDriver captura la DeviceConfig que recibe, para comprobar qué llega
// realmente al driver.
type spyDriver struct{ got drivers.DeviceConfig }

func (d *spyDriver) Connect(_ context.Context, cfg drivers.DeviceConfig) (drivers.Conn, error) {
	d.got = cfg
	return spyConn{}, nil
}

type spyConn struct{}

func (spyConn) Do(context.Context, string, map[string]any) (drivers.Result, error) {
	return drivers.Result{}, nil
}
func (spyConn) Status(context.Context) (map[string]any, error) { return nil, nil }
func (spyConn) Close() error                                   { return nil }

// TestBuildExpandsSecretForDriverOnly comprueba las dos mitades del contrato:
// el driver recibe la credencial ya resuelta, y la config que el Manager guarda
// (y por tanto la que va a devices.yaml y a las copias) conserva el literal.
func TestBuildExpandsSecretForDriverOnly(t *testing.T) {
	t.Setenv("JASO_TEST_CORE_PW", "s3cr3t")
	spy := &spyDriver{}
	drivers.Register("spy-driver", spy)

	cfg := config.Device{
		ID: "proy", Driver: "spy-driver",
		Network:  config.Network{Host: "10.0.0.1", Port: 4352, Password: "${JASO_TEST_CORE_PW}"},
		Commands: map[string]string{"on": "POWR 1"},
	}
	mgr := newTempManager(t, nil, []config.Device{cfg})

	if spy.got.Password != "s3cr3t" {
		t.Fatalf("el driver recibió %q, esperaba la credencial resuelta", spy.got.Password)
	}
	if got := mgr.Configs()[0].Network.Password; got != "${JASO_TEST_CORE_PW}" {
		t.Fatalf("la config en memoria = %q, esperaba conservar el literal", got)
	}
}
