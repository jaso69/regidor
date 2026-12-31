// Package config carga y valida la configuración del sistema (system.yaml) y de
// los equipos (devices.yaml). La configuración soporta variables de entorno con
// la sintaxis ${VAR} para no dejar credenciales en claro en disco.
//
// Dónde se resuelve ${VAR} importa, y no es igual en todos los ficheros:
//
//   - system.yaml se expande al cargarlo: nunca se reescribe desde la UI, así
//     que el valor expandido no puede volver a disco.
//   - devices.yaml y gateways.yaml NO se expanden al cargarlos. La config vive en
//     memoria con el literal "${VAR}", y solo se resuelve en el último momento,
//     al entregar la credencial al driver (ver ExpandSecret, usada por core).
//     Si se expandiera al cargar, cualquier guardado posterior (editar un equipo
//     en la UI, descargar una copia de seguridad) escribiría el secreto en claro.
package config

import (
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// System es la configuración de nuestro propio sistema.
type System struct {
	HTTP struct {
		Listen string `yaml:"listen"`
		Port   int    `yaml:"port"`
		// AllowCIDRs es la lista blanca de redes de origen (p. ej.
		// "192.168.1.0/24"). Se aplica a la API y a la UI. Vacía significa "sin
		// restricción": se acepta por compatibilidad, pero se avisa al arrancar.
		AllowCIDRs []string `yaml:"allow_cidrs"`
		// TLS, si se configura, hace que el binario sirva HTTPS en vez de HTTP.
		// No hay puerto en claro: o todo va cifrado, o nada.
		TLS TLS `yaml:"tls"`
	} `yaml:"http"`
	// API son los controles de acceso de /api.
	API struct {
		Tokens []Token `yaml:"tokens"`
	} `yaml:"api"`
	// UI son los controles de acceso de la interfaz de administración.
	UI UI `yaml:"ui"`

	LogLevel string `yaml:"log_level"`
}

// TLS apunta al par certificado/clave con el que servir HTTPS. Ambos campos van
// juntos: uno solo es siempre un error de configuración, no media configuración.
// Genera un par autofirmado con `jaso-rc -gen-cert`.
type TLS struct {
	CertFile string `yaml:"cert_file"`
	KeyFile  string `yaml:"key_file"`
}

// Enabled indica si hay que servir HTTPS.
func (t TLS) Enabled() bool { return t.CertFile != "" && t.KeyFile != "" }

// UI configura el acceso a la interfaz de administración.
type UI struct {
	// PasswordHash es el bcrypt de la contraseña de administrador, que genera
	// `jaso-rc -gen-password`. Vacío deshabilita el login: la UI queda abierta a
	// quien alcance el puerto, protegida solo por HTTP.AllowCIDRs, y se avisa al
	// arrancar. Admite ${VAR} como el resto de system.yaml.
	PasswordHash string `yaml:"password_hash"`
	// SessionTTL es lo que dura una sesión desde el login (caducidad absoluta, no
	// deslizante), en la sintaxis de time.ParseDuration ("12h", "30m"). Se guarda
	// como cadena porque yaml.v3 no sabe decodificar una duración; usa
	// SessionDuration() para leerla ya validada. Vacío = 12h.
	SessionTTL string `yaml:"session_ttl"`
	// Integrated sirve la UI dentro de otro programa (los paneles de Regidor), que ya ha
	// identificado a la persona: en vez de contraseña exige un token con Admin, y las páginas
	// salen sin la cabecera propia.
	Integrated bool `yaml:"integrated,omitempty"`
}

// defaultSessionTTL es lo que dura una sesión de la UI si no se configura otra cosa.
const defaultSessionTTL = 12 * time.Hour

// SessionDuration devuelve la duración de sesión configurada. Asume que ya pasó por
// ValidateSystem; ante un valor inesperado usa el de por defecto.
func (u UI) SessionDuration() time.Duration {
	if u.SessionTTL == "" {
		return defaultSessionTTL
	}
	d, err := time.ParseDuration(u.SessionTTL)
	if err != nil || d <= 0 {
		return defaultSessionTTL
	}
	return d
}

// Token es una credencial de la API. Del token solo se guarda su SHA-256 en
// hexadecimal, nunca el valor en claro: quien lea system.yaml no obtiene acceso.
// El precio es que un token perdido no se puede consultar, hay que generar otro
// (jaso-rc -gen-token). Name existe para poder revocar un panel concreto sin
// tocar los demás.
type Token struct {
	Name   string `yaml:"name"`
	SHA256 string `yaml:"sha256"`
	// ReadOnly limita el token a consultar equipos y estado: no puede ejecutar
	// comandos. Para paneles que solo muestran información.
	ReadOnly bool `yaml:"readonly,omitempty"`
	// Admin da acceso también a la interfaz de administración, si es UI.Integrated.
	Admin bool `yaml:"admin,omitempty"`
}

// SlogLevel traduce el log_level de la configuración al nivel de slog. Asume que
// LogLevel ya está validado (ValidateSystem); ante un valor inesperado usa Info.
func (s System) SlogLevel() slog.Level {
	switch strings.ToLower(s.LogLevel) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// Network describe cómo alcanzar un equipo.
type Network struct {
	Host      string `yaml:"host"`
	Port      int    `yaml:"port"`
	Transport string `yaml:"transport"`
	TimeoutMS int    `yaml:"timeout_ms"`
	// Password es la credencial opcional de acceso al equipo (p. ej. la
	// contraseña de autenticación de PJLink). Suele inyectarse con ${VAR} para
	// no dejarla en claro en disco: en ese caso este campo guarda el literal
	// "${VAR}", no el secreto, y quien lo consume lo resuelve con ExpandSecret.
	Password string `yaml:"password"`
	// MonitorID es la dirección del equipo en protocolos que la usan (p. ej. el
	// Monitor ID de Philips SICP). Opcional; el driver aplica su valor por
	// defecto (1) si se deja a 0.
	MonitorID int `yaml:"monitor_id,omitempty"`
	// Persistent pide al driver mantener el socket abierto entre comandos (con
	// reconexión automática) en vez de abrir/cerrar por comando. Solo lo
	// aprovechan los drivers cuyos equipos soportan sesión persistente (p. ej.
	// generic-tcp); PJLink y SICP la ignoran por cerrar tras cada respuesta.
	Persistent bool `yaml:"persistent,omitempty"`

	// Parámetros de línea serie (RS-232). Solo aplican cuando Transport es
	// "serial". SerialPort es la ruta del dispositivo (p. ej. /dev/ttyUSB0);
	// Baud, DataBits, Parity y StopBits describen el modo de la línea (el clásico
	// "9600 8N1"). DataBits/Parity/StopBits son opcionales: el driver aplica los
	// valores por defecto habituales (8 / none / 1) si se dejan a cero/vacío.
	SerialPort string `yaml:"serial_port,omitempty"`
	Baud       int    `yaml:"baud,omitempty"`
	DataBits   int    `yaml:"data_bits,omitempty"`
	Parity     string `yaml:"parity,omitempty"` // none | even | odd
	StopBits   int    `yaml:"stop_bits,omitempty"`
}

// Device es un equipo configurado: una instancia de un driver con su red y sus
// comandos expuestos.
//
// Hay dos tipos de equipo:
//   - Equipo de red directo (el habitual): tiene su propia Network (host/port) y
//     el driver abre su conexión. Gateway y Dali van vacíos.
//   - Carga DALI: no tiene red propia; referencia una pasarela compartida con
//     Gateway y apunta a un elemento del bus con Dali. Su "conexión" multiplexa
//     sobre el socket de la pasarela.
type Device struct {
	ID       string            `yaml:"id"`
	Driver   string            `yaml:"driver"`
	Network  Network           `yaml:"network"`
	Commands map[string]string `yaml:"commands"`
	// Labels son los nombres de los elementos elegidos (drivers.Point), por id: ch5 → «Atril».
	Labels map[string]string `yaml:"labels,omitempty"`
	// Gateway, si no está vacío, es el id de la pasarela (ver Gateway) sobre la
	// que vive esta carga. Cuando se fija, Network deja de ser obligatoria.
	Gateway string `yaml:"gateway,omitempty"`
	// Dali describe a qué elemento del bus apunta la carga. Obligatorio cuando
	// Gateway está fijado; prohibido en caso contrario.
	Dali *DaliSpec `yaml:"dali,omitempty"`
}

// DaliSpec direcciona un elemento del bus DALI. Debe fijarse exactamente uno de
// Address (dirección corta 0–63), Group (grupo 0–15) o Broadcast (todo el bus).
// Address y Group son punteros para distinguir "no fijado" de la dirección 0,
// que es válida.
type DaliSpec struct {
	Address   *int `yaml:"address,omitempty"`
	Group     *int `yaml:"group,omitempty"`
	Broadcast bool `yaml:"broadcast,omitempty"`
}

// validate comprueba que la dirección DALI sea coherente y esté en rango.
func (s *DaliSpec) validate() error {
	n := 0
	if s.Address != nil {
		n++
	}
	if s.Group != nil {
		n++
	}
	if s.Broadcast {
		n++
	}
	if n != 1 {
		return fmt.Errorf("'dali' debe fijar exactamente uno de address/group/broadcast")
	}
	if s.Address != nil && (*s.Address < 0 || *s.Address > 63) {
		return fmt.Errorf("dali.address fuera de rango (0-63): %d", *s.Address)
	}
	if s.Group != nil && (*s.Group < 0 || *s.Group > 15) {
		return fmt.Errorf("dali.group fuera de rango (0-15): %d", *s.Group)
	}
	return nil
}

// Gateway es una pasarela compartida (p. ej. TCP↔DALI) que da acceso a un bus
// con muchas cargas. Varias Device con Gateway apuntando a su ID reutilizan la
// misma conexión. A diferencia de un equipo, no expone comandos propios: solo
// dice cómo alcanzar la pasarela y con qué driver hablarla.
type Gateway struct {
	ID      string  `yaml:"id"`
	Driver  string  `yaml:"driver"`
	Network Network `yaml:"network"`
}

// systemFile, devicesFile y gatewaysFile son los envoltorios de nivel superior
// de cada YAML.
type systemFile struct {
	System System `yaml:"system"`
}

type devicesFile struct {
	Devices []Device `yaml:"devices"`
}

type gatewaysFile struct {
	Gateways []Gateway `yaml:"gateways"`
}

var envVarRE = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// expandEnv sustituye ${VAR} por el valor de la variable de entorno.
func expandEnv(b []byte) []byte {
	return envVarRE.ReplaceAllFunc(b, func(m []byte) []byte {
		name := envVarRE.FindSubmatch(m)[1]
		return []byte(os.Getenv(string(name)))
	})
}

// ExpandSecret resuelve ${VAR} en un valor suelto (una credencial). Se aplica al
// entregar la credencial al driver, no al cargar la configuración, para que el
// literal "${VAR}" sea lo único que llegue a disco cuando se reescriban
// devices.yaml/gateways.yaml o se descargue una copia de seguridad.
func ExpandSecret(s string) string {
	return string(expandEnv([]byte(s)))
}

// LoadSystem lee y valida system.yaml, aplicando valores por defecto.
func LoadSystem(path string) (System, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return System{}, fmt.Errorf("leyendo %s: %w", path, err)
	}
	var f systemFile
	if err := yaml.Unmarshal(expandEnv(raw), &f); err != nil {
		return System{}, fmt.Errorf("parseando %s: %w", path, err)
	}
	s := f.System
	if s.HTTP.Listen == "" {
		s.HTTP.Listen = "0.0.0.0"
	}
	if s.HTTP.Port == 0 {
		s.HTTP.Port = 8080
	}
	if s.LogLevel == "" {
		s.LogLevel = "info"
	}
	if err := ValidateSystem(s); err != nil {
		return System{}, err
	}
	return s, nil
}

// validLogLevels son los niveles admitidos para system.log_level.
var validLogLevels = map[string]bool{"debug": true, "info": true, "warn": true, "warning": true, "error": true}

// ValidateSystem comprueba la configuración del sistema tras aplicar los valores
// por defecto: puerto en rango, nivel de log conocido, redes permitidas bien
// escritas y tokens coherentes. Falla rápido con un mensaje claro para no
// arrancar con una configuración inservible.
func ValidateSystem(s System) error {
	if s.HTTP.Port < 1 || s.HTTP.Port > 65535 {
		return fmt.Errorf("system.http.port fuera de rango (1-65535): %d", s.HTTP.Port)
	}
	if !validLogLevels[strings.ToLower(s.LogLevel)] {
		return fmt.Errorf("system.log_level no válido: %q (usa debug|info|warn|error)", s.LogLevel)
	}
	for _, c := range s.HTTP.AllowCIDRs {
		if _, err := netip.ParsePrefix(strings.TrimSpace(c)); err != nil {
			return fmt.Errorf("system.http.allow_cidrs: red no válida %q (usa notación CIDR, p. ej. 192.168.1.0/24)", c)
		}
	}
	seen := map[string]bool{}
	admin := false
	for i, t := range s.API.Tokens {
		admin = admin || t.Admin
		switch {
		case t.Name == "":
			return fmt.Errorf("system.api.tokens #%d: falta 'name'", i+1)
		case seen[t.Name]:
			return fmt.Errorf("system.api.tokens: nombre duplicado %q", t.Name)
		}
		raw, err := hex.DecodeString(t.SHA256)
		if err != nil || len(raw) != 32 {
			return fmt.Errorf("system.api.tokens %q: 'sha256' debe ser un SHA-256 en hexadecimal de 64 caracteres (genéralo con: jaso-rc -gen-token)", t.Name)
		}
		seen[t.Name] = true
	}
	if s.UI.Integrated && !admin {
		return fmt.Errorf("system.ui.integrated necesita un token con 'admin: true': sin él no entraría nadie")
	}
	// cert_file y key_file van siempre juntos: tener solo uno es un despiste, y
	// arrancar en claro por ello sería justo lo contrario de lo que se pedía. Que
	// los ficheros existan y se puedan leer se comprueba al arrancar, donde hay
	// acceso al disco.
	if (s.HTTP.TLS.CertFile == "") != (s.HTTP.TLS.KeyFile == "") {
		return fmt.Errorf("system.http.tls: cert_file y key_file van juntos (falta %s)",
			map[bool]string{true: "key_file", false: "cert_file"}[s.HTTP.TLS.KeyFile == ""])
	}
	// El formato del hash de la UI lo valida httpsec.NewUIAuth, que es quien conoce
	// bcrypt; aquí solo la duración de sesión.
	if s.UI.SessionTTL != "" {
		d, err := time.ParseDuration(s.UI.SessionTTL)
		if err != nil {
			return fmt.Errorf("system.ui.session_ttl no válido: %q (usa p. ej. 12h, 30m)", s.UI.SessionTTL)
		}
		if d <= 0 {
			return fmt.Errorf("system.ui.session_ttl debe ser positivo: %q", s.UI.SessionTTL)
		}
	}
	return nil
}

// LoadDevices lee y valida devices.yaml. Falla rápido (fail-fast) con mensajes
// claros ante configuraciones incorrectas.
func LoadDevices(path string) ([]Device, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("leyendo %s: %w", path, err)
	}
	var f devicesFile
	// Sin expandir: las credenciales ${VAR} se resuelven al conectar (ExpandSecret),
	// para que el secreto no acabe en disco al guardar desde la UI.
	if err := yaml.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("parseando %s: %w", path, err)
	}
	if err := ValidateDevices(f.Devices); err != nil {
		return nil, err
	}
	return f.Devices, nil
}

// ValidateDevices comprueba la coherencia de un conjunto de equipos (de forma
// aislada, sin cruzar con las pasarelas: para eso está ValidateBundle). Se
// reutiliza tanto al cargar de disco como al guardar cambios desde la UI.
func ValidateDevices(devs []Device) error {
	seen := map[string]bool{}
	// endpoints mapea "host:port" -> id del equipo que ya lo usa, para detectar
	// IPs repetidas entre equipos de red directos. Las cargas DALI se excluyen:
	// comparten la IP de su pasarela a propósito y se distinguen por dirección DALI.
	endpoints := map[string]string{}
	for i, d := range devs {
		switch {
		case d.ID == "":
			return fmt.Errorf("device #%d: falta 'id'", i+1)
		case seen[d.ID]:
			return fmt.Errorf("device %q: id duplicado", d.ID)
		case d.Driver == "":
			return fmt.Errorf("device %q: falta 'driver'", d.ID)
		case len(d.Commands) == 0:
			return fmt.Errorf("device %q: no tiene comandos definidos", d.ID)
		}
		if d.Gateway != "" {
			// Carga DALI: red opcional (vive en la pasarela), pero necesita
			// una dirección DALI válida.
			if d.Dali == nil {
				return fmt.Errorf("device %q: usa 'gateway' pero le falta 'dali'", d.ID)
			}
			if err := d.Dali.validate(); err != nil {
				return fmt.Errorf("device %q: %w", d.ID, err)
			}
		} else if d.Network.Transport == "serial" {
			// Equipo serie (RS-232): puerto y baudios obligatorios; sin host/port
			// ni 'dali'. Se comprueba que dos equipos no reclamen el mismo puerto
			// (es exclusivo: solo un proceso lo abre).
			switch {
			case d.Dali != nil:
				return fmt.Errorf("device %q: 'dali' solo aplica a cargas con 'gateway'", d.ID)
			case d.Network.SerialPort == "":
				return fmt.Errorf("device %q: falta 'network.serial_port'", d.ID)
			case d.Network.Baud <= 0:
				return fmt.Errorf("device %q: falta 'network.baud' (velocidad en baudios)", d.ID)
			}
			switch d.Network.Parity {
			case "", "none", "even", "odd":
			default:
				return fmt.Errorf("device %q: network.parity no válido: %q (usa none|even|odd)", d.ID, d.Network.Parity)
			}
			if s := d.Network.StopBits; s != 0 && s != 1 && s != 2 {
				return fmt.Errorf("device %q: network.stop_bits no válido: %d (usa 1|2)", d.ID, s)
			}
			endpoint := "serial:" + d.Network.SerialPort
			if owner, dup := endpoints[endpoint]; dup {
				return fmt.Errorf("device %q: el puerto serie %s ya lo usa el equipo %q", d.ID, d.Network.SerialPort, owner)
			}
			endpoints[endpoint] = d.ID
		} else {
			// Equipo de red directo: host/port obligatorios; 'dali' no aplica.
			switch {
			case d.Dali != nil:
				return fmt.Errorf("device %q: 'dali' solo aplica a cargas con 'gateway'", d.ID)
			case d.Network.Host == "":
				return fmt.Errorf("device %q: falta 'network.host'", d.ID)
			case d.Network.Port == 0:
				return fmt.Errorf("device %q: falta 'network.port'", d.ID)
			}
			endpoint := fmt.Sprintf("%s:%d", d.Network.Host, d.Network.Port)
			if owner, dup := endpoints[endpoint]; dup {
				return fmt.Errorf("device %q: la dirección %s ya la usa el equipo %q", d.ID, endpoint, owner)
			}
			endpoints[endpoint] = d.ID
		}
		seen[d.ID] = true
	}
	return nil
}

// ValidateGateways comprueba la coherencia de un conjunto de pasarelas.
func ValidateGateways(gws []Gateway) error {
	seen := map[string]bool{}
	for i, g := range gws {
		switch {
		case g.ID == "":
			return fmt.Errorf("gateway #%d: falta 'id'", i+1)
		case seen[g.ID]:
			return fmt.Errorf("gateway %q: id duplicado", g.ID)
		case g.Driver == "":
			return fmt.Errorf("gateway %q: falta 'driver'", g.ID)
		case g.Network.Host == "":
			return fmt.Errorf("gateway %q: falta 'network.host'", g.ID)
		case g.Network.Port == 0:
			return fmt.Errorf("gateway %q: falta 'network.port'", g.ID)
		}
		seen[g.ID] = true
	}
	return nil
}

// ValidateBundle valida pasarelas y equipos juntos y cruza las referencias: toda
// carga DALI (Device con Gateway) debe apuntar a una pasarela existente. Es la
// validación completa que usa el núcleo al construir el registro.
func ValidateBundle(gws []Gateway, devs []Device) error {
	if err := ValidateGateways(gws); err != nil {
		return err
	}
	if err := ValidateDevices(devs); err != nil {
		return err
	}
	known := make(map[string]bool, len(gws))
	for _, g := range gws {
		known[g.ID] = true
	}
	for _, d := range devs {
		if d.Gateway != "" && !known[d.Gateway] {
			return fmt.Errorf("device %q: referencia la pasarela %q, que no existe", d.ID, d.Gateway)
		}
	}
	return nil
}

// LoadGateways lee y valida gateways.yaml. Si el fichero no existe, devuelve una
// lista vacía (las pasarelas son opcionales). Falla rápido ante config inválida.
func LoadGateways(path string) ([]Gateway, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("leyendo %s: %w", path, err)
	}
	var f gatewaysFile
	// Sin expandir, por el mismo motivo que en LoadDevices.
	if err := yaml.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("parseando %s: %w", path, err)
	}
	if err := ValidateGateways(f.Gateways); err != nil {
		return nil, err
	}
	return f.Gateways, nil
}

// SaveGateways valida y escribe gateways.yaml de forma atómica (temporal + rename).
func SaveGateways(path string, gws []Gateway) error {
	if err := ValidateGateways(gws); err != nil {
		return err
	}
	out, err := yaml.Marshal(gatewaysFile{Gateways: gws})
	if err != nil {
		return fmt.Errorf("serializando gateways: %w", err)
	}
	header := []byte("# Pasarelas compartidas (p. ej. TCP↔DALI). Gestionado por jaso-rc.\n")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(header, out...), 0o644); err != nil {
		return fmt.Errorf("escribiendo %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("renombrando a %s: %w", path, err)
	}
	return nil
}

// SaveDevices valida y escribe devices.yaml de forma atómica (fichero temporal
// + rename) para no dejar el fichero a medias si algo falla.
func SaveDevices(path string, devs []Device) error {
	if err := ValidateDevices(devs); err != nil {
		return err
	}
	out, err := yaml.Marshal(devicesFile{Devices: devs})
	if err != nil {
		return fmt.Errorf("serializando devices: %w", err)
	}
	header := []byte("# Equipos a controlar. Gestionado por jaso-rc (UI de administración).\n")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(header, out...), 0o644); err != nil {
		return fmt.Errorf("escribiendo %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("renombrando a %s: %w", path, err)
	}
	return nil
}
