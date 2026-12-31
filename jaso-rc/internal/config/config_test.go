package config

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeFile escribe contenido en un fichero temporal y devuelve su ruta.
func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("no se pudo escribir %s: %v", name, err)
	}
	return path
}

func TestLoadSystemDefaults(t *testing.T) {
	// Fichero mínimo: deben aplicarse todos los valores por defecto.
	path := writeFile(t, "system.yaml", "system:\n  http:\n    port: 0\n")
	s, err := LoadSystem(path)
	if err != nil {
		t.Fatalf("LoadSystem falló: %v", err)
	}
	if s.HTTP.Listen != "0.0.0.0" {
		t.Errorf("listen por defecto = %q, esperaba 0.0.0.0", s.HTTP.Listen)
	}
	if s.HTTP.Port != 8080 {
		t.Errorf("port por defecto = %d, esperaba 8080", s.HTTP.Port)
	}
	if s.LogLevel != "info" {
		t.Errorf("log_level por defecto = %q, esperaba info", s.LogLevel)
	}
}

func TestLoadSystemEnvExpansion(t *testing.T) {
	t.Setenv("JASO_TEST_PORT_LEVEL", "debug")
	path := writeFile(t, "system.yaml", "system:\n  http:\n    port: 9090\n  log_level: ${JASO_TEST_PORT_LEVEL}\n")
	s, err := LoadSystem(path)
	if err != nil {
		t.Fatalf("LoadSystem falló: %v", err)
	}
	if s.LogLevel != "debug" {
		t.Errorf("log_level = %q, esperaba debug (expansión de ${VAR})", s.LogLevel)
	}
}

func TestLoadSystemInvalid(t *testing.T) {
	cases := map[string]string{
		"puerto fuera de rango": "system:\n  http:\n    port: 70000\n",
		"log_level inválido":    "system:\n  http:\n    port: 8080\n  log_level: chatty\n",
		"cidr sin máscara":      "system:\n  http:\n    allow_cidrs: [\"192.168.1.0\"]\n",
		"cidr basura":           "system:\n  http:\n    allow_cidrs: [\"la-lan\"]\n",
		"token sin nombre":      "system:\n  api:\n    tokens:\n      - sha256: \"" + hash64 + "\"\n",
		"token sin sha256":      "system:\n  api:\n    tokens:\n      - name: panel\n",
		"sha256 corto":          "system:\n  api:\n    tokens:\n      - name: panel\n        sha256: \"abc\"\n",
		"sha256 no hexadecimal": "system:\n  api:\n    tokens:\n      - name: panel\n        sha256: \"" + strings.Repeat("z", 64) + "\"\n",
		"nombre de token duplicado": "system:\n  api:\n    tokens:\n      - name: panel\n        sha256: \"" + hash64 + "\"\n" +
			"      - name: panel\n        sha256: \"" + hash64 + "\"\n",
		"session_ttl sin unidad": "system:\n  ui:\n    session_ttl: \"12\"\n",
		"session_ttl negativo":   "system:\n  ui:\n    session_ttl: \"-1h\"\n",
		"session_ttl cero":       "system:\n  ui:\n    session_ttl: \"0s\"\n",
		"tls solo cert_file":     "system:\n  http:\n    tls:\n      cert_file: \"c.pem\"\n",
		"tls solo key_file":      "system:\n  http:\n    tls:\n      key_file: \"k.pem\"\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			path := writeFile(t, "system.yaml", content)
			if _, err := LoadSystem(path); err == nil {
				t.Fatal("esperaba error de validación")
			}
		})
	}
}

// hash64 es un SHA-256 cualquiera en hexadecimal, con la longitud correcta.
const hash64 = "2d711642b726b04401627ca9fbac32f5c8530fb1903cc4db02258717921a4881"

func TestLoadSystemSeguridad(t *testing.T) {
	path := writeFile(t, "system.yaml", "system:\n"+
		"  http:\n    allow_cidrs: [\"192.168.1.0/24\", \"127.0.0.1/32\"]\n"+
		"  api:\n    tokens:\n"+
		"      - name: panel\n        sha256: \""+hash64+"\"\n"+
		"      - name: cartelera\n        sha256: \""+hash64+"\"\n        readonly: true\n")
	s, err := LoadSystem(path)
	if err != nil {
		t.Fatalf("LoadSystem falló: %v", err)
	}
	if len(s.HTTP.AllowCIDRs) != 2 {
		t.Errorf("allow_cidrs = %v, esperaba 2 redes", s.HTTP.AllowCIDRs)
	}
	if len(s.API.Tokens) != 2 {
		t.Fatalf("tokens = %d, esperaba 2", len(s.API.Tokens))
	}
	if s.API.Tokens[0].ReadOnly {
		t.Error("el primer token no debería ser de solo lectura")
	}
	if !s.API.Tokens[1].ReadOnly {
		t.Error("el segundo token debería ser de solo lectura")
	}
}

func TestTLSEnabled(t *testing.T) {
	path := writeFile(t, "system.yaml", "system:\n  http:\n    tls:\n      cert_file: \"c.pem\"\n      key_file: \"k.pem\"\n")
	s, err := LoadSystem(path)
	if err != nil {
		t.Fatalf("LoadSystem falló: %v", err)
	}
	if !s.HTTP.TLS.Enabled() {
		t.Error("con ambos ficheros, TLS debería estar activo")
	}
	// Sin sección tls, se sirve en claro (con aviso al arrancar), no es un error.
	if (TLS{}).Enabled() {
		t.Error("sin ficheros, TLS no debe activarse")
	}
}

func TestSessionDuration(t *testing.T) {
	cases := map[string]time.Duration{
		"":      12 * time.Hour, // por defecto
		"30m":   30 * time.Minute,
		"8h":    8 * time.Hour,
		"pocho": 12 * time.Hour, // no debería llegar aquí (ValidateSystem lo corta), pero no entra en pánico
	}
	for in, want := range cases {
		if got := (UI{SessionTTL: in}).SessionDuration(); got != want {
			t.Errorf("SessionDuration(%q) = %v, se esperaba %v", in, got, want)
		}
	}
}

// El hash bcrypt lleva '$', que no es la sintaxis ${VAR}: la expansión de entorno
// de system.yaml no debe tocarlo.
func TestLoadSystemNoTocaElHashBcrypt(t *testing.T) {
	const hash = "$2a$12$abcdefghijklmnopqrstuv"
	path := writeFile(t, "system.yaml", "system:\n  ui:\n    password_hash: \""+hash+"\"\n    session_ttl: \"8h\"\n")
	s, err := LoadSystem(path)
	if err != nil {
		t.Fatalf("LoadSystem falló: %v", err)
	}
	if s.UI.PasswordHash != hash {
		t.Errorf("password_hash = %q, se esperaba %q intacto", s.UI.PasswordHash, hash)
	}
	if s.UI.SessionDuration() != 8*time.Hour {
		t.Errorf("session_ttl = %v, se esperaba 8h", s.UI.SessionDuration())
	}
}

// Sin sección de seguridad la config sigue cargando: la ausencia de restricciones
// no es un error de validación, es un aviso al arrancar.
func TestLoadSystemSinSeguridad(t *testing.T) {
	path := writeFile(t, "system.yaml", "system:\n  http:\n    port: 8080\n")
	s, err := LoadSystem(path)
	if err != nil {
		t.Fatalf("LoadSystem falló: %v", err)
	}
	if len(s.HTTP.AllowCIDRs) != 0 || len(s.API.Tokens) != 0 {
		t.Error("esperaba listas vacías")
	}
}

func TestLoadSystemMissingFile(t *testing.T) {
	if _, err := LoadSystem(filepath.Join(t.TempDir(), "no-existe.yaml")); err == nil {
		t.Fatal("un fichero inexistente debería fallar")
	}
}

func TestSlogLevel(t *testing.T) {
	cases := map[string]slog.Level{
		"debug":       slog.LevelDebug,
		"info":        slog.LevelInfo,
		"warn":        slog.LevelWarn,
		"warning":     slog.LevelWarn,
		"error":       slog.LevelError,
		"desconocido": slog.LevelInfo, // fallback
	}
	for in, want := range cases {
		if got := (System{LogLevel: in}).SlogLevel(); got != want {
			t.Errorf("SlogLevel(%q) = %v, esperaba %v", in, got, want)
		}
	}
}

func TestDevicesRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.yaml")
	devs := []Device{
		{ID: "proy", Driver: "pjlink", Network: Network{Host: "1.2.3.4", Port: 4352}, Commands: map[string]string{"on": "POWR 1"}},
		{ID: "luz", Driver: "dali-load", Gateway: "gw1", Dali: &DaliSpec{Address: intp(5)}, Commands: map[string]string{"on": "max"}},
	}
	if err := SaveDevices(path, devs); err != nil {
		t.Fatalf("SaveDevices falló: %v", err)
	}
	got, err := LoadDevices(path)
	if err != nil {
		t.Fatalf("LoadDevices falló: %v", err)
	}
	if len(got) != 2 || got[0].ID != "proy" || got[1].ID != "luz" {
		t.Fatalf("roundtrip no preserva los equipos: %+v", got)
	}
	if got[1].Dali == nil || got[1].Dali.Address == nil || *got[1].Dali.Address != 5 {
		t.Fatalf("roundtrip no preserva la dirección DALI: %+v", got[1].Dali)
	}
}

func TestValidateSerialDevices(t *testing.T) {
	base := func(n Network) []Device {
		return []Device{{ID: "matriz", Driver: "generic-serial", Network: n, Commands: map[string]string{"route": "SW"}}}
	}
	// Válido: puerto + baudios; host/port no se exigen.
	if err := ValidateDevices(base(Network{Transport: "serial", SerialPort: "/dev/ttyUSB0", Baud: 9600})); err != nil {
		t.Fatalf("equipo serie válido rechazado: %v", err)
	}
	// Falta el puerto.
	if err := ValidateDevices(base(Network{Transport: "serial", Baud: 9600})); err == nil {
		t.Fatal("serie sin serial_port debería fallar")
	}
	// Falta baud.
	if err := ValidateDevices(base(Network{Transport: "serial", SerialPort: "/dev/ttyUSB0"})); err == nil {
		t.Fatal("serie sin baud debería fallar")
	}
	// Paridad inválida.
	if err := ValidateDevices(base(Network{Transport: "serial", SerialPort: "/dev/ttyUSB0", Baud: 9600, Parity: "mark"})); err == nil {
		t.Fatal("paridad inválida debería fallar")
	}
	// Dos equipos reclamando el mismo puerto serie.
	dup := []Device{
		{ID: "a", Driver: "generic-serial", Network: Network{Transport: "serial", SerialPort: "/dev/ttyUSB0", Baud: 9600}, Commands: map[string]string{"x": "y"}},
		{ID: "b", Driver: "generic-serial", Network: Network{Transport: "serial", SerialPort: "/dev/ttyUSB0", Baud: 9600}, Commands: map[string]string{"x": "y"}},
	}
	if err := ValidateDevices(dup); err == nil {
		t.Fatal("puerto serie duplicado debería fallar")
	}
}

func TestSaveDevicesRejectsInvalid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.yaml")
	// Equipo sin comandos → SaveDevices debe rechazar antes de escribir.
	bad := []Device{{ID: "x", Driver: "generic-tcp", Network: Network{Host: "h", Port: 1}}}
	if err := SaveDevices(path, bad); err == nil {
		t.Fatal("SaveDevices con equipo inválido debería fallar")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("un SaveDevices fallido no debe dejar el fichero escrito")
	}
}

func TestGatewaysRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gateways.yaml")
	gws := []Gateway{{ID: "gw1", Driver: "lunatone-dali2", Network: Network{Host: "1.2.3.4", Port: 80}}}
	if err := SaveGateways(path, gws); err != nil {
		t.Fatalf("SaveGateways falló: %v", err)
	}
	got, err := LoadGateways(path)
	if err != nil {
		t.Fatalf("LoadGateways falló: %v", err)
	}
	if len(got) != 1 || got[0].ID != "gw1" {
		t.Fatalf("roundtrip no preserva las pasarelas: %+v", got)
	}
}

func TestLoadGatewaysMissingFileIsEmpty(t *testing.T) {
	// Las pasarelas son opcionales: un fichero inexistente devuelve lista vacía.
	got, err := LoadGateways(filepath.Join(t.TempDir(), "no-existe.yaml"))
	if err != nil {
		t.Fatalf("un gateways.yaml inexistente no debería fallar: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("esperaba lista vacía, obtuve %+v", got)
	}
}

// --- Credenciales ${VAR}: el literal no debe llegar nunca a disco ---

// TestLoadDevicesKeepsSecretLiteral: cargar NO expande la credencial. Si lo
// hiciera, cualquier guardado posterior (editar en la UI, copia de seguridad)
// escribiría el secreto en claro.
func TestLoadDevicesKeepsSecretLiteral(t *testing.T) {
	t.Setenv("JASO_TEST_PW", "s3cr3t")
	path := writeFile(t, "devices.yaml", "devices:\n  - id: proy\n    driver: pjlink\n"+
		"    network: { host: 10.0.0.1, port: 4352, password: \"${JASO_TEST_PW}\" }\n"+
		"    commands: { on: POWR 1 }\n")

	devs, err := LoadDevices(path)
	if err != nil {
		t.Fatalf("LoadDevices falló: %v", err)
	}
	if got := devs[0].Network.Password; got != "${JASO_TEST_PW}" {
		t.Fatalf("password en memoria = %q, esperaba el literal ${JASO_TEST_PW}", got)
	}
}

// TestSaveDevicesDoesNotLeakSecret: el round-trip load→save deja el fichero con
// el literal, no con el secreto expandido.
func TestSaveDevicesDoesNotLeakSecret(t *testing.T) {
	t.Setenv("JASO_TEST_PW", "s3cr3t")
	path := writeFile(t, "devices.yaml", "devices:\n  - id: proy\n    driver: pjlink\n"+
		"    network: { host: 10.0.0.1, port: 4352, password: \"${JASO_TEST_PW}\" }\n"+
		"    commands: { on: POWR 1 }\n")

	devs, err := LoadDevices(path)
	if err != nil {
		t.Fatalf("LoadDevices falló: %v", err)
	}
	if err := SaveDevices(path, devs); err != nil {
		t.Fatalf("SaveDevices falló: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("no se pudo releer: %v", err)
	}
	if strings.Contains(string(raw), "s3cr3t") {
		t.Fatalf("¡el secreto expandido acabó en disco!\n%s", raw)
	}
	if !strings.Contains(string(raw), "${JASO_TEST_PW}") {
		t.Fatalf("se perdió el literal ${JASO_TEST_PW} al guardar\n%s", raw)
	}
}

// TestLoadGatewaysKeepsSecretLiteral: mismo contrato para las pasarelas.
func TestLoadGatewaysKeepsSecretLiteral(t *testing.T) {
	t.Setenv("JASO_TEST_PW", "s3cr3t")
	path := writeFile(t, "gateways.yaml", "gateways:\n  - id: gw1\n    driver: lunatone-dali2\n"+
		"    network: { host: 10.0.0.9, port: 80, password: \"${JASO_TEST_PW}\" }\n")

	gws, err := LoadGateways(path)
	if err != nil {
		t.Fatalf("LoadGateways falló: %v", err)
	}
	if got := gws[0].Network.Password; got != "${JASO_TEST_PW}" {
		t.Fatalf("password en memoria = %q, esperaba el literal", got)
	}
}

func TestExpandSecret(t *testing.T) {
	t.Setenv("JASO_TEST_PW", "s3cr3t")
	if got := ExpandSecret("${JASO_TEST_PW}"); got != "s3cr3t" {
		t.Fatalf("ExpandSecret = %q, esperaba s3cr3t", got)
	}
	// Una contraseña literal (sin ${}) pasa tal cual.
	if got := ExpandSecret("hunter2"); got != "hunter2" {
		t.Fatalf("ExpandSecret alteró una credencial literal: %q", got)
	}
	// Una variable sin definir se resuelve a vacío (el driver decidirá).
	if got := ExpandSecret("${JASO_TEST_NO_DEFINIDA}"); got != "" {
		t.Fatalf("variable sin definir = %q, esperaba vacío", got)
	}
}
