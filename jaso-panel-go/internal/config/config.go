// Package config carga la configuración del servidor del panel desde el entorno.
//
// Espejo de `apps/server/src/config.ts` (proyecto jaso-panel en TypeScript): mismos
// nombres de variable, mismos valores por defecto y mismos topes. Cualquier cambio
// aquí debe replicarse allí mientras las dos implementaciones convivan (fase 7 del
// puerto: paridad de contrato).
package config

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// MinPollInterval es el suelo del ciclo de sondeo. No es arbitrario: es el timeout
// del propio `status` de jaso-rc (5 s). Se aplica en el borde, no en el motor: un
// administrador con prisa que ponga 1 s no puede convertir una sala de veinte
// equipos en una tormenta de peticiones contra jaso-rc.
const MinPollInterval = 5 * time.Second

// Getenv permite inyectar el entorno en los tests.
type Getenv func(string) string

// Config es la configuración resuelta y validada del servidor.
type Config struct {
	Host string
	Port int

	DataDir string
	DBPath  string

	// Caducidad ABSOLUTA de la sesión del editor (no deslizante).
	SessionTTL time.Duration

	// Secret cifra en reposo los tokens de jaso-rc. Sin él el servidor NO arranca:
	// mejor caído que guardando credenciales de cliente en claro.
	Secret []byte

	// SecureCookies marca la cookie de sesión como Secure. Debe estar activo si se
	// sirve por HTTPS.
	SecureCookies bool

	// StatusPollInterval es cada cuánto se relee el estado de un equipo que alguien
	// está mirando. Un equipo que nadie mira no se sondea.
	StatusPollInterval time.Duration

	// SinEditor apaga el editor en el aparato que se entrega al cliente: no se sirve
	// su interfaz ni sus rutas de administración, y solo quedan el runtime de la
	// tablet y la API que este necesita. Se expresa en negativo («sin editor») para
	// que el valor cero —una Config construida a mano— deje el editor ENCENDIDO:
	// olvidarse de un campo nunca debe abrir ni cerrar puertas por sorpresa.
	SinEditor bool

	// ControlURL y ControlToken unen este panel con el jaso-rc del mismo equipo: se da de alta
	// solo, y su interfaz de administración se sirve desde aquí, con la sesión del editor.
	// Vacíos, el panel funciona suelto y los servidores se dan de alta a mano.
	ControlURL *url.URL
	// AppPath es la aplicación de Android que se da a las tablets. Vacío: no se ofrece.
	AppPath      string
	ControlToken string

	// LocalToken lo comparten este servidor y el icono de Regidor en el escritorio: quien está
	// delante del equipo entra con él, sin contraseña (ver api/local.go).
	LocalToken string
}

// FromOS carga la configuración del entorno real del proceso.
func FromOS() (Config, error) { return Load(os.Getenv) }

// Load lee la configuración de `getenv`, crea el directorio de datos y valida lo
// que no puede quedar mal. Falla con un mensaje claro, sin arrancar a medias.
func Load(getenv Getenv) (Config, error) {
	host := strings.TrimSpace(getenv("JASO_PANEL_HOST"))
	if host == "" {
		host = "127.0.0.1"
	}

	port, err := readPort(getenv("JASO_PANEL_PORT"))
	if err != nil {
		return Config{}, err
	}

	dataDir, err := ensureDataDir(getenv("JASO_PANEL_DATA_DIR"))
	if err != nil {
		return Config{}, err
	}

	secret, err := readSecret(getenv("JASO_PANEL_SECRET"))
	if err != nil {
		return Config{}, err
	}

	control, tokenControl, err := readControl(getenv("JASO_PANEL_CONTROL_URL"), getenv("JASO_PANEL_CONTROL_TOKEN"))
	if err != nil {
		return Config{}, err
	}

	return Config{
		ControlURL:         control,
		ControlToken:       tokenControl,
		AppPath:            strings.TrimSpace(getenv("JASO_PANEL_APP")),
		LocalToken:         strings.TrimSpace(getenv("JASO_PANEL_LOCAL_TOKEN")),
		Host:               host,
		Port:               port,
		DataDir:            dataDir,
		DBPath:             filepath.Join(dataDir, "jaso-panel.db"),
		SessionTTL:         readSessionTTL(getenv("JASO_PANEL_SESSION_TTL_HOURS")),
		Secret:             secret,
		SecureCookies:      getenv("JASO_PANEL_SECURE_COOKIES") == "true",
		StatusPollInterval: readPollInterval(getenv("JASO_PANEL_POLL_SECONDS")),
		SinEditor:          strings.EqualFold(strings.TrimSpace(getenv("JASO_PANEL_EDITOR")), "false"),
	}, nil
}

// LogLevel devuelve el nivel de log pedido en el entorno ("info" por defecto).
func LogLevel(getenv Getenv) string {
	level := strings.TrimSpace(getenv("JASO_PANEL_LOG_LEVEL"))
	if level == "" {
		return "info"
	}
	return level
}

// readControl exige las dos cosas o ninguna: con una sola, el equipo no aparecería y no se sabría por qué.
func readControl(direccion, token string) (*url.URL, string, error) {
	direccion, token = strings.TrimSpace(direccion), strings.TrimSpace(token)
	if direccion == "" && token == "" {
		return nil, "", nil
	}
	if direccion == "" || token == "" {
		return nil, "", fmt.Errorf("JASO_PANEL_CONTROL_URL y JASO_PANEL_CONTROL_TOKEN van juntas")
	}
	u, err := url.Parse(direccion)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, "", fmt.Errorf("JASO_PANEL_CONTROL_URL no es una dirección http:// o https://: %q", direccion)
	}
	return u, token, nil
}

// ensureDataDir resuelve la ruta y la crea con permisos de dueño (0700): dentro van
// la base de datos, las imágenes subidas y las sesiones.
func ensureDataDir(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		raw = "./data"
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", fmt.Errorf("ruta de datos inválida %q: %w", raw, err)
	}
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return "", fmt.Errorf("no se pudo crear el directorio de datos %s: %w", abs, err)
	}
	return abs, nil
}

// readPort valida el puerto en vez de dejar pasar un valor roto hasta el listen:
// en un aparato que se vende, un error de configuración debe verse al arrancar y
// con un mensaje que diga qué variable está mal.
func readPort(raw string) (int, error) {
	if strings.TrimSpace(raw) == "" {
		return 8090, nil
	}
	port, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("JASO_PANEL_PORT debe ser un puerto entre 1 y 65535, no %q", raw)
	}
	return port, nil
}

func readSessionTTL(raw string) time.Duration {
	hours := 12.0
	if strings.TrimSpace(raw) != "" {
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(raw), 64); err == nil {
			hours = parsed
		}
	}
	return time.Duration(hours * float64(time.Hour))
}

// readPollInterval aplica el suelo de 5 s (ver MinPollInterval).
func readPollInterval(raw string) time.Duration {
	if strings.TrimSpace(raw) == "" {
		return MinPollInterval
	}
	seconds, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil {
		return MinPollInterval
	}
	interval := time.Duration(seconds * float64(time.Second))
	if interval < MinPollInterval {
		return MinPollInterval
	}
	return interval
}

// readSecret exige una clave de exactamente 32 bytes en base64 (AES-256).
func readSecret(raw string) ([]byte, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, fmt.Errorf(
			"falta JASO_PANEL_SECRET. Genera una con: jaso-panel -gen-secret")
	}
	secret, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("JASO_PANEL_SECRET no es base64 válido: %w", err)
	}
	if len(secret) != 32 {
		return nil, fmt.Errorf(
			"JASO_PANEL_SECRET debe ser 32 bytes en base64, tiene %d", len(secret))
	}
	return secret, nil
}
