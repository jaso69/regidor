// Package midasx32 implementa un driver para las mesas de mezcla digitales de la
// familia Midas M32 / Behringer X32 (Standard, Rack, Compact, Producer, Core),
// que se controlan por OSC (Open Sound Control) sobre UDP, puerto 10023 por
// defecto.
//
// A diferencia de los displays SICP o los proyectores PJLink, aquí el transporte
// es UDP y el protocolo es OSC: cada comando es un mensaje formado por una
// dirección (p. ej. "/ch/01/mix/fader"), una cadena de "type tags" (",f") y sus
// argumentos, todo en big-endian y alineado a 4 bytes.
//
// En la configuración, el valor de cada comando es la dirección OSC seguida,
// opcionalmente, de sus argumentos separados por espacios. Cada argumento lleva
// un prefijo de tipo:
//
//	i:<n>   entero  (int32)      p. ej.  i:1
//	f:<x>   float   (0.0–1.0)    p. ej.  f:0.75
//	s:<txt> cadena               p. ej.  s:scene
//
// Un argumento sin prefijo se infiere (entero → float → cadena). El valor
// especial "%v" (solo con prefijo de tipo, p. ej. "f:%v") es un hueco que se
// rellena en tiempo de ejecución con el parámetro "value" de la petición, lo que
// permite exponer un fader o un envío como un único endpoint parametrizable
// (p. ej. .../commands/main_fader?value=0.5).
//
// Ejemplos de valor de comando en la config:
//
//	/main/st/mix/on i:0        → silenciar el máster (mix/on = OFF)
//	/main/st/mix/fader f:%v    → fijar el fader del máster al valor recibido
//	/ch/01/mix/on i:1          → desmutear el canal 1
//	/load s:scene i:%v         → cargar la escena indicada por 'value'
//	/info                      → consulta (sin argumentos): devuelve la respuesta
//
// Los comandos con argumentos se envían "a ciegas" (la consola no confirma los
// "set"); los comandos sin argumentos se tratan como consultas y el driver
// espera y devuelve la respuesta OSC de la consola.
package midasx32

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"net"
	"strconv"
	"strings"
	"time"

	"jaso-rc/internal/drivers"
)

// Name es el nombre bajo el que se registra el driver.
const Name = "midas-x32"

// defaultPort es el puerto UDP OSC estándar del X32/M32.
const defaultPort = 10023

func init() {
	drivers.Register(Name, Driver{})
}

// Driver crea conexiones a mesas Midas M32 / Behringer X32.
type Driver struct{}

// Catalog publica comandos OSC habituales para que la UI los ofrezca. Son
// ejemplos representativos y editables: la mesa tiene cientos de parámetros
// (32 canales, 16 buses, 6 matrices, DCAs, efectos…) siguiendo el mismo patrón.
func (Driver) Catalog() []drivers.CommandSpec {
	return []drivers.CommandSpec{
		{Name: "main_mute_on", Value: "/main/st/mix/on i:0", Description: "Silenciar el máster L/R"},
		{Name: "main_mute_off", Value: "/main/st/mix/on i:1", Description: "Quitar silencio del máster L/R"},
		{Name: "main_fader", Value: "/main/st/mix/fader f:%v", Description: "Fader del máster L/R (value: 0.0–1.0)"},
		{Name: "ch1_mute_on", Value: "/ch/01/mix/on i:0", Description: "Silenciar el canal 1"},
		{Name: "ch1_mute_off", Value: "/ch/01/mix/on i:1", Description: "Quitar silencio del canal 1"},
		{Name: "ch1_fader", Value: "/ch/01/mix/fader f:%v", Description: "Fader del canal 1 (value: 0.0–1.0)"},
		{Name: "dca1_fader", Value: "/dca/1/fader f:%v", Description: "Fader del DCA 1 (value: 0.0–1.0)"},
		{Name: "scene_recall", Value: "/load s:scene i:%v", Description: "Cargar una escena (value: 0–99)"},
		{Name: "mute_group1_on", Value: "/config/mute/1 i:1", Description: "Activar el grupo de mute 1"},
		{Name: "mute_group1_off", Value: "/config/mute/1 i:0", Description: "Desactivar el grupo de mute 1"},
		{Name: "info", Value: "/info", Description: "Información de la consola (modelo y firmware)"},
	}
}

// Connect valida la configuración (incluida la sintaxis OSC de cada comando) y
// devuelve una Conn lista para usar. La conexión UDP es efímera por comando.
func (Driver) Connect(_ context.Context, cfg drivers.DeviceConfig) (drivers.Conn, error) {
	if cfg.Transport != "" && cfg.Transport != "udp" {
		return nil, fmt.Errorf("midas-x32 solo soporta transport udp, recibido %q", cfg.Transport)
	}
	if cfg.Host == "" {
		return nil, fmt.Errorf("midas-x32 requiere host")
	}
	// Valida por adelantado que todos los comandos tengan sintaxis OSC correcta.
	for name, spec := range cfg.Commands {
		if _, err := parseCommand(spec); err != nil {
			return nil, fmt.Errorf("midas-x32: comando %q inválido: %w", name, err)
		}
	}

	port := cfg.Port
	if port == 0 {
		port = defaultPort
	}
	timeout := time.Duration(cfg.TimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	return &conn{
		cfg:     cfg,
		addr:    net.JoinHostPort(cfg.Host, strconv.Itoa(port)),
		timeout: timeout,
	}, nil
}

// conn representa una mesa X32/M32 concreta controlada por OSC/UDP.
type conn struct {
	cfg     drivers.DeviceConfig
	addr    string
	timeout time.Duration
}

// Do monta el mensaje OSC del comando configurado y lo envía. Si el comando no
// lleva argumentos se trata como consulta y se devuelve la respuesta de la
// consola; si lleva argumentos es un "set" que la consola no confirma y se
// devuelve "OK" tras enviarlo.
func (c *conn) Do(ctx context.Context, command string, params map[string]any) (drivers.Result, error) {
	spec, ok := c.cfg.Commands[command]
	if !ok {
		return drivers.Result{}, fmt.Errorf("comando %q no configurado para el equipo %q", command, c.cfg.ID)
	}
	cmd, err := parseCommand(spec)
	if err != nil {
		return drivers.Result{}, err
	}
	packet, err := cmd.encode(params)
	if err != nil {
		return drivers.Result{}, err
	}

	// Consulta (sin argumentos): esperamos respuesta. "Set" (con argumentos):
	// disparo a ciegas, la consola no responde.
	wantReply := len(cmd.args) == 0
	resp, err := c.send(ctx, packet, wantReply)
	if err != nil {
		return drivers.Result{}, err
	}
	if !wantReply || len(resp) == 0 {
		return drivers.Result{Raw: "OK"}, nil
	}
	addr, args, err := parseMessage(resp)
	if err != nil {
		return drivers.Result{Raw: fmt.Sprintf("% X", resp)}, nil
	}
	return drivers.Result{Raw: strings.TrimSpace(addr + " " + formatArgs(args))}, nil
}

// Status consulta "/info" para reportar alcanzabilidad y, si responde, el modelo
// y la versión de firmware de la consola.
func (c *conn) Status(ctx context.Context) (map[string]any, error) {
	packet, _ := oscCommand{address: "/info"}.encode(nil)
	resp, err := c.send(ctx, packet, true)
	if err != nil {
		return map[string]any{"reachable": false, "error": err.Error()}, nil
	}
	if len(resp) == 0 {
		return map[string]any{"reachable": false, "error": "sin respuesta"}, nil
	}
	st := map[string]any{"reachable": true}
	// /info ,ssss <server_version> <server_name> <console_model> <console_version>
	if _, args, err := parseMessage(resp); err == nil && len(args) >= 4 {
		st["model"] = fmt.Sprint(args[2])
		st["firmware"] = fmt.Sprint(args[3])
	}
	return st, nil
}

// Close no hace nada: la conexión UDP es efímera por comando.
func (c *conn) Close() error { return nil }

// send transmite un paquete OSC por UDP y, si wantReply es true, espera y
// devuelve la primera respuesta (o nil si vence el timeout sin recibirla).
func (c *conn) send(ctx context.Context, packet []byte, wantReply bool) ([]byte, error) {
	d := net.Dialer{Timeout: c.timeout}
	nc, err := d.DialContext(ctx, "udp", c.addr)
	if err != nil {
		return nil, fmt.Errorf("conectando a %s: %w", c.addr, err)
	}
	defer nc.Close()

	_ = nc.SetWriteDeadline(time.Now().Add(c.timeout))
	if _, err := nc.Write(packet); err != nil {
		return nil, fmt.Errorf("enviando comando: %w", err)
	}
	if !wantReply {
		return nil, nil
	}
	_ = nc.SetReadDeadline(time.Now().Add(c.timeout))
	buf := make([]byte, 1024)
	n, err := nc.Read(buf)
	if err != nil {
		// Timeout sin respuesta: no es un fallo duro (la consola puede no
		// responder a ciertos mensajes). Devolvemos vacío.
		return nil, nil
	}
	return buf[:n], nil
}

// oscArg es un argumento tipado de un mensaje OSC. Si placeholder es true, su
// valor se toma en tiempo de ejecución del parámetro "value".
type oscArg struct {
	typ         byte // 'i', 'f' o 's'
	ival        int32
	fval        float32
	sval        string
	placeholder bool
}

// oscCommand es un comando OSC ya parseado: una dirección y sus argumentos.
type oscCommand struct {
	address string
	args    []oscArg
}

// parseCommand interpreta el valor de un comando de la config ("/addr i:1 f:%v")
// en una oscCommand.
func parseCommand(spec string) (oscCommand, error) {
	fields := strings.Fields(spec)
	if len(fields) == 0 {
		return oscCommand{}, fmt.Errorf("comando vacío")
	}
	address := fields[0]
	if !strings.HasPrefix(address, "/") {
		return oscCommand{}, fmt.Errorf("la dirección OSC debe empezar por '/': %q", address)
	}
	cmd := oscCommand{address: address}
	for _, tok := range fields[1:] {
		arg, err := parseArg(tok)
		if err != nil {
			return oscCommand{}, err
		}
		cmd.args = append(cmd.args, arg)
	}
	return cmd, nil
}

// parseArg interpreta un token de argumento con o sin prefijo de tipo.
func parseArg(tok string) (oscArg, error) {
	typ := byte(0)
	val := tok
	// Prefijo de tipo explícito "x:...".
	if len(tok) >= 2 && tok[1] == ':' {
		switch tok[0] {
		case 'i', 'f', 's':
			typ = tok[0]
			val = tok[2:]
		default:
			return oscArg{}, fmt.Errorf("prefijo de tipo desconocido en %q (usa i:, f: o s:)", tok)
		}
	}

	if val == "%v" {
		if typ == 0 {
			return oscArg{}, fmt.Errorf("el hueco %%v necesita prefijo de tipo (p. ej. f:%%v)")
		}
		return oscArg{typ: typ, placeholder: true}, nil
	}

	// Sin prefijo: inferir el tipo del literal.
	if typ == 0 {
		if n, err := strconv.ParseInt(val, 10, 32); err == nil {
			return oscArg{typ: 'i', ival: int32(n)}, nil
		}
		if x, err := strconv.ParseFloat(val, 32); err == nil {
			return oscArg{typ: 'f', fval: float32(x)}, nil
		}
		return oscArg{typ: 's', sval: val}, nil
	}

	// Con prefijo: convertir el literal al tipo declarado.
	switch typ {
	case 'i':
		n, err := strconv.ParseInt(val, 10, 32)
		if err != nil {
			return oscArg{}, fmt.Errorf("entero inválido %q: %w", val, err)
		}
		return oscArg{typ: 'i', ival: int32(n)}, nil
	case 'f':
		x, err := strconv.ParseFloat(val, 32)
		if err != nil {
			return oscArg{}, fmt.Errorf("float inválido %q: %w", val, err)
		}
		return oscArg{typ: 'f', fval: float32(x)}, nil
	default: // 's'
		return oscArg{typ: 's', sval: val}, nil
	}
}

// encode serializa el comando a un paquete OSC, resolviendo los huecos %v con el
// parámetro "value".
func (c oscCommand) encode(params map[string]any) ([]byte, error) {
	buf := appendOSCString(nil, c.address)

	tags := []byte{','}
	for _, a := range c.args {
		tags = append(tags, a.typ)
	}
	buf = appendOSCString(buf, string(tags))

	for _, a := range c.args {
		if a.placeholder {
			resolved, err := resolveArg(a.typ, params)
			if err != nil {
				return nil, err
			}
			a = resolved
		}
		switch a.typ {
		case 'i':
			buf = appendInt32(buf, a.ival)
		case 'f':
			buf = appendFloat32(buf, a.fval)
		case 's':
			buf = appendOSCString(buf, a.sval)
		}
	}
	return buf, nil
}

// resolveArg toma el parámetro "value" de la petición y lo convierte al tipo del
// argumento declarado con hueco %v.
func resolveArg(typ byte, params map[string]any) (oscArg, error) {
	raw, ok := params["value"]
	if !ok {
		return oscArg{}, fmt.Errorf("este comando requiere el parámetro 'value'")
	}
	s := fmt.Sprint(raw)
	switch typ {
	case 'i':
		n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 32)
		if err != nil {
			return oscArg{}, fmt.Errorf("'value' debe ser entero: %q", s)
		}
		return oscArg{typ: 'i', ival: int32(n)}, nil
	case 'f':
		x, err := strconv.ParseFloat(strings.TrimSpace(s), 32)
		if err != nil {
			return oscArg{}, fmt.Errorf("'value' debe ser un número: %q", s)
		}
		return oscArg{typ: 'f', fval: float32(x)}, nil
	default: // 's'
		return oscArg{typ: 's', sval: s}, nil
	}
}

// --- Codificación / decodificación OSC (big-endian, alineado a 4 bytes) ---

// appendOSCString añade una cadena OSC: los bytes, un terminador null y relleno
// con nulls hasta múltiplo de 4.
func appendOSCString(buf []byte, s string) []byte {
	buf = append(buf, s...)
	buf = append(buf, 0)
	for len(buf)%4 != 0 {
		buf = append(buf, 0)
	}
	return buf
}

func appendInt32(buf []byte, v int32) []byte {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], uint32(v))
	return append(buf, b[:]...)
}

func appendFloat32(buf []byte, v float32) []byte {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], math.Float32bits(v))
	return append(buf, b[:]...)
}

// parseMessage decodifica un mensaje OSC en su dirección y sus argumentos.
func parseMessage(b []byte) (string, []any, error) {
	addr, off, err := readOSCString(b, 0)
	if err != nil {
		return "", nil, fmt.Errorf("dirección OSC: %w", err)
	}
	tags, off, err := readOSCString(b, off)
	if err != nil {
		return addr, nil, nil // mensaje sin type tags: solo dirección
	}
	if !strings.HasPrefix(tags, ",") {
		return addr, nil, fmt.Errorf("type tags no empiezan por ','")
	}
	var args []any
	for _, t := range []byte(tags[1:]) {
		switch t {
		case 's':
			s, next, err := readOSCString(b, off)
			if err != nil {
				return addr, args, err
			}
			args = append(args, s)
			off = next
		case 'i':
			if off+4 > len(b) {
				return addr, args, fmt.Errorf("int truncado")
			}
			args = append(args, int32(binary.BigEndian.Uint32(b[off:off+4])))
			off += 4
		case 'f':
			if off+4 > len(b) {
				return addr, args, fmt.Errorf("float truncado")
			}
			args = append(args, math.Float32frombits(binary.BigEndian.Uint32(b[off:off+4])))
			off += 4
		default:
			// Tipo no soportado: dejamos de parsear argumentos.
			return addr, args, nil
		}
	}
	return addr, args, nil
}

// readOSCString lee una cadena OSC terminada en null a partir de off y devuelve
// la cadena y el offset del siguiente campo (alineado a 4 bytes).
func readOSCString(b []byte, off int) (string, int, error) {
	if off >= len(b) {
		return "", off, fmt.Errorf("fin de datos inesperado")
	}
	end := off
	for end < len(b) && b[end] != 0 {
		end++
	}
	if end >= len(b) {
		return "", off, fmt.Errorf("cadena sin terminador null")
	}
	s := string(b[off:end])
	next := end + 1
	for next%4 != 0 {
		next++
	}
	return s, next, nil
}

// formatArgs representa los argumentos de una respuesta OSC de forma legible.
func formatArgs(args []any) string {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = fmt.Sprint(a)
	}
	return strings.Join(parts, " ")
}
