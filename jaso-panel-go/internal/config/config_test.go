package config

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// entorno construye un Getenv a partir de un mapa, para no tocar el proceso.
func entorno(vars map[string]string) Getenv {
	return func(k string) string { return vars[k] }
}

func secretoValido() string {
	return base64.StdEncoding.EncodeToString(make([]byte, 32))
}

func TestLoadDefaults(t *testing.T) {
	dir := t.TempDir()
	cfg, err := Load(entorno(map[string]string{
		"JASO_PANEL_DATA_DIR": dir,
		"JASO_PANEL_SECRET":   secretoValido(),
	}))
	if err != nil {
		t.Fatalf("Load devolvió error: %v", err)
	}

	if cfg.Host != "127.0.0.1" {
		t.Errorf("Host por defecto = %q, se esperaba 127.0.0.1", cfg.Host)
	}
	if cfg.Port != 8090 {
		t.Errorf("Port por defecto = %d, se esperaba 8090", cfg.Port)
	}
	if cfg.SessionTTL != 12*time.Hour {
		t.Errorf("SessionTTL por defecto = %v, se esperaba 12h", cfg.SessionTTL)
	}
	if cfg.StatusPollInterval != MinPollInterval {
		t.Errorf("StatusPollInterval por defecto = %v, se esperaba %v",
			cfg.StatusPollInterval, MinPollInterval)
	}
	if cfg.SecureCookies {
		t.Error("SecureCookies por defecto debería ser false")
	}
	if cfg.DBPath != filepath.Join(dir, "jaso-panel.db") {
		t.Errorf("DBPath = %q, se esperaba %q", cfg.DBPath, filepath.Join(dir, "jaso-panel.db"))
	}
	if len(cfg.Secret) != 32 {
		t.Errorf("Secret tiene %d bytes, se esperaban 32", len(cfg.Secret))
	}
}

func TestLoadCreaDataDirConPermisosDeDueño(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "datos", "jaso-panel")

	// Un directorio anidado que todavía no existe: debe crearlo.
	if _, err := Load(entorno(map[string]string{
		"JASO_PANEL_DATA_DIR": dir,
		"JASO_PANEL_SECRET":   secretoValido(),
	})); err != nil {
		t.Fatalf("Load devolvió error: %v", err)
	}

	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("no se creó el directorio de datos: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		t.Errorf("permisos del directorio de datos = %o, se esperaban 700", perm)
	}
}

func TestLoadSinSecretoFalla(t *testing.T) {
	_, err := Load(entorno(map[string]string{"JASO_PANEL_DATA_DIR": t.TempDir()}))
	if err == nil {
		t.Fatal("se esperaba error sin JASO_PANEL_SECRET")
	}
	if !strings.Contains(err.Error(), "JASO_PANEL_SECRET") {
		t.Errorf("el error debería nombrar la variable que falta, fue: %v", err)
	}
}

func TestLoadSecretoDeLongitudIncorrecta(t *testing.T) {
	casos := map[string]string{
		"16 bytes": base64.StdEncoding.EncodeToString(make([]byte, 16)),
		"31 bytes": base64.StdEncoding.EncodeToString(make([]byte, 31)),
		"33 bytes": base64.StdEncoding.EncodeToString(make([]byte, 33)),
		"no b64":   "esto-no-es-base64!!",
	}
	for nombre, secreto := range casos {
		t.Run(nombre, func(t *testing.T) {
			_, err := Load(entorno(map[string]string{
				"JASO_PANEL_DATA_DIR": t.TempDir(),
				"JASO_PANEL_SECRET":   secreto,
			}))
			if err == nil {
				t.Fatalf("se esperaba error con un secreto de %s", nombre)
			}
		})
	}
}

func TestLoadSueloDeSondeo(t *testing.T) {
	casos := []struct {
		crudo  string
		quiero time.Duration
	}{
		{"1", MinPollInterval},      // por debajo del suelo → suelo
		{"0", MinPollInterval},      // cero → suelo
		{"-3", MinPollInterval},     // negativo → suelo
		{"basura", MinPollInterval}, // no numérico → suelo
		{"5", MinPollInterval},      // justo el suelo
		{"30", 30 * time.Second},    // por encima → se respeta
		{"2.5", MinPollInterval},    // medio segundo de más no cuela
	}
	for _, caso := range casos {
		cfg, err := Load(entorno(map[string]string{
			"JASO_PANEL_DATA_DIR":     t.TempDir(),
			"JASO_PANEL_SECRET":       secretoValido(),
			"JASO_PANEL_POLL_SECONDS": caso.crudo,
		}))
		if err != nil {
			t.Fatalf("Load(%q) devolvió error: %v", caso.crudo, err)
		}
		if cfg.StatusPollInterval != caso.quiero {
			t.Errorf("POLL_SECONDS=%q → %v, se esperaba %v",
				caso.crudo, cfg.StatusPollInterval, caso.quiero)
		}
	}
}

func TestLoadPuertoInvalidoFalla(t *testing.T) {
	for _, crudo := range []string{"0", "-1", "70000", "ochenta", "80a"} {
		_, err := Load(entorno(map[string]string{
			"JASO_PANEL_DATA_DIR": t.TempDir(),
			"JASO_PANEL_SECRET":   secretoValido(),
			"JASO_PANEL_PORT":     crudo,
		}))
		if err == nil {
			t.Errorf("JASO_PANEL_PORT=%q debería fallar", crudo)
		}
	}
}

func TestLoadFlagsDeEntorno(t *testing.T) {
	cfg, err := Load(entorno(map[string]string{
		"JASO_PANEL_DATA_DIR":          t.TempDir(),
		"JASO_PANEL_SECRET":            secretoValido(),
		"JASO_PANEL_HOST":              "0.0.0.0",
		"JASO_PANEL_PORT":              "8443",
		"JASO_PANEL_SECURE_COOKIES":    "true",
		"JASO_PANEL_SESSION_TTL_HOURS": "2",
		"JASO_PANEL_POLL_SECONDS":      "15",
	}))
	if err != nil {
		t.Fatalf("Load devolvió error: %v", err)
	}
	if cfg.Host != "0.0.0.0" || cfg.Port != 8443 {
		t.Errorf("host/puerto = %s:%d, se esperaba 0.0.0.0:8443", cfg.Host, cfg.Port)
	}
	if !cfg.SecureCookies {
		t.Error("SecureCookies debería ser true con JASO_PANEL_SECURE_COOKIES=true")
	}
	if cfg.SessionTTL != 2*time.Hour {
		t.Errorf("SessionTTL = %v, se esperaba 2h", cfg.SessionTTL)
	}
	if cfg.StatusPollInterval != 15*time.Second {
		t.Errorf("StatusPollInterval = %v, se esperaba 15s", cfg.StatusPollInterval)
	}
}

func TestLogLevel(t *testing.T) {
	if got := LogLevel(entorno(nil)); got != "info" {
		t.Errorf("LogLevel por defecto = %q, se esperaba info", got)
	}
	if got := LogLevel(entorno(map[string]string{"JASO_PANEL_LOG_LEVEL": "debug"})); got != "debug" {
		t.Errorf("LogLevel = %q, se esperaba debug", got)
	}
}
