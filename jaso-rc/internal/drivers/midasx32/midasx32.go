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
	"regexp"
	"slices"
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

// strip son los comandos de un elemento con fader y silencio. En la mesa «on» es que suena.
func strip(id, fader, on string) []drivers.CommandSpec {
	return []drivers.CommandSpec{
		{Name: id + "_fader", Value: fader + " f:%v"},
		{Name: id + "_mute_on", Value: on + " i:0"},
		{Name: id + "_mute_off", Value: on + " i:1"},
	}
}

func mix(id, base string) []drivers.CommandSpec { return strip(id, base+"/mix/fader", base+"/mix/on") }

// Points son los elementos de la mesa, iguales en toda la familia M32/X32. Las direcciones están
// contrastadas con el emulador de X32 de P. Maillot (github.com/pmaillot/X32-Behringer).
func (Driver) Points() []drivers.PointGroup {
	return []drivers.PointGroup{
		{ID: "main", Label: "General", Item: "General", Commands: mix("main", "/main/st")},
		{ID: "ch", Label: "Canales", Item: "Canal", From: 1, To: 32, Commands: mix("ch{n}", "/ch/{nn}"), NameQuery: "/ch/{nn}/config/name"},
		{ID: "dca", Label: "DCA", Item: "DCA", From: 1, To: 8, Commands: strip("dca{n}", "/dca/{n}/fader", "/dca/{n}/on"), NameQuery: "/dca/{n}/config/name"},
		{ID: "bus", Label: "Buses (monitores y efectos)", Item: "Bus", From: 1, To: 16, Commands: mix("bus{n}", "/bus/{nn}"), NameQuery: "/bus/{nn}/config/name"},
		{ID: "aux", Label: "Entradas auxiliares y USB", Item: "Aux", From: 1, To: 8, Commands: mix("aux{n}", "/auxin/{nn}"), NameQuery: "/auxin/{nn}/config/name"},
		{ID: "fx", Label: "Retornos de efectos", Item: "Efecto", From: 1, To: 8, Commands: mix("fx{n}", "/fxrtn/{nn}"), NameQuery: "/fxrtn/{nn}/config/name"},
		{ID: "mtx", Label: "Matrices", Item: "Matriz", From: 1, To: 6, Commands: mix("mtx{n}", "/mtx/{nn}"), NameQuery: "/mtx/{nn}/config/name"},
		{ID: "mono", Label: "Mono / subgraves", Item: "Mono", Commands: mix("mono", "/main/m")},
		{ID: "mute_group", Label: "Grupos de silencio", Item: "Grupo", From: 1, To: 6, Commands: []drivers.CommandSpec{
			{Name: "mute_group{n}_on", Value: "/config/mute/{n} i:1"},
			{Name: "mute_group{n}_off", Value: "/config/mute/{n} i:0"},
		}},
		{ID: "scene_", Label: "Escenas", Item: "Escena", From: 0, To: 99, NameQuery: "/-show/showfile/scene/{nnn}/name", Commands: []drivers.CommandSpec{
			{Name: "scene_{n}", Value: "/load s:scene i:{n}"}, {Name: "scene_{n}_save", Value: "/save s:scene i:{n}"},
		}},
	}
}

// Level: los faders.
func (Driver) Level(v string) (drivers.Level, bool) {
	return drivers.Level{Max: 1, Step: 0.005, Display: "db", Reported: true}, strings.HasSuffix(v, "/fader f:%v")
}

// PointNames lee de la mesa los nombres que le ha puesto el técnico.
func (d Driver) PointNames(ctx context.Context, cfg drivers.DeviceConfig) (map[string]string, error) {
	cfg.Commands = nil
	nueva, err := d.Connect(ctx, cfg)
	if err != nil {
		return nil, err
	}
	c := nueva.(*conn)
	ids := map[string]string{} // dirección → id
	direcciones := []string{"/info"}
	for _, g := range d.Points() {
		for _, p := range g.List() {
			if p.Query != "" {
				ids[p.Query] = p.ID
				direcciones = append(direcciones, p.Query)
			}
		}
	}
	valores, err := c.preguntar(ctx, direcciones)
	if err != nil {
		return nil, err
	}
	if len(valores) == 0 {
		return nil, fmt.Errorf("la mesa no responde en %s", c.addr)
	}
	nombres := map[string]string{}
	for dir, v := range valores {
		if nombre, ok := v[0].(string); ok && ids[dir] != "" && strings.TrimSpace(nombre) != "" {
			nombres[ids[dir]] = strings.TrimSpace(nombre)
		}
	}
	return nombres, nil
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
	if m := grabar.FindStringSubmatch(spec); m != nil {
		n, err := strconv.Atoi(m[1])
		if err != nil || n > 99 {
			return drivers.Result{}, fmt.Errorf("las escenas van de la 0 a la 99: %s", m[1])
		}
		return c.grabarEscena(ctx, n)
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

var grabar = regexp.MustCompile(`^/save s:scene i:(\d+)$`)

// esperaGrabar es lo que se da a la mesa para escribir una escena en su memoria.
const esperaGrabar = 5 * time.Second

// grabarEscena guarda en una escena cómo está ahora la mesa. /save lleva también el nombre y la nota, y
// los cambia: se leen antes para dejarlos como estaban. Si no se pueden leer, no se graba.
func (c *conn) grabarEscena(ctx context.Context, n int) (drivers.Result, error) {
	base := fmt.Sprintf("/-show/showfile/scene/%03d/", n)
	antes, err := c.preguntar(ctx, []string{"/info", base + "name", base + "notes"})
	if err != nil {
		return drivers.Result{}, err
	}
	if len(antes) == 0 {
		return drivers.Result{}, fmt.Errorf("la mesa no responde en %s", c.addr)
	}
	textos := [2]string{}
	for i, campo := range []string{"name", "notes"} {
		v := antes[base+campo]
		if len(v) == 0 {
			return drivers.Result{}, fmt.Errorf("la mesa no dice cómo se llama la escena %d: no se ha grabado", n)
		}
		textos[i], _ = v[0].(string)
	}
	if strings.TrimSpace(textos[0]) == "" {
		textos[0] = fmt.Sprintf("Escena %d", n) // estaba vacía
	}
	paquete, err := oscCommand{address: "/save", args: []oscArg{{typ: 's', sval: "scene"}, {typ: 'i', ival: int32(n)},
		{typ: 's', sval: textos[0]}, {typ: 's', sval: textos[1]}}}.encode(nil)
	if err != nil {
		return drivers.Result{}, err
	}
	lenta := *c
	lenta.timeout = max(c.timeout, esperaGrabar)
	resp, err := lenta.send(ctx, paquete, true)
	if err != nil {
		return drivers.Result{}, err
	}
	// Contesta /save ,si scene 1 si ha podido, y 0 si no.
	dir, args, err := parseMessage(resp)
	if err != nil || dir != "/save" || len(args) == 0 {
		return drivers.Result{}, fmt.Errorf("la mesa no ha confirmado que haya grabado la escena %d", n)
	}
	if bien, ok := args[len(args)-1].(int32); !ok || bien != 1 {
		return drivers.Result{}, fmt.Errorf("la mesa no ha podido grabar la escena %d", n)
	}
	return drivers.Result{Raw: "OK"}, nil
}

// Status dice si la mesa responde y cómo están los faders y silencios configurados: un nivel con el
// nombre de su comando (ch5_fader: 0.75) y un silencio con el del elemento (ch5_mute: true).
func (c *conn) Status(ctx context.Context) (map[string]any, error) {
	type lectura struct {
		clave    string
		silencio bool
		// callado es el valor que significa silencio: 0 en un canal, 1 en un grupo de silencio.
		callado int32
	}
	leer := map[string][]lectura{}
	direcciones := []string{"/info"}
	for nombre, spec := range c.cfg.Commands {
		cmd, err := parseCommand(spec)
		if err != nil || len(cmd.args) != 1 {
			continue
		}
		var l lectura
		arg := cmd.args[0]
		if arg.placeholder && arg.typ == 'f' {
			l = lectura{clave: nombre}
		} else if base, ok := strings.CutSuffix(nombre, "_on"); ok && arg.typ == 'i' && !arg.placeholder {
			l = lectura{clave: base, silencio: true, callado: arg.ival}
		} else {
			continue
		}
		if leer[cmd.address] == nil {
			direcciones = append(direcciones, cmd.address)
		}
		leer[cmd.address] = append(leer[cmd.address], l)
	}
	valores, err := c.preguntar(ctx, direcciones)
	if err != nil {
		return map[string]any{"reachable": false, "error": err.Error()}, nil
	}
	if len(valores) == 0 {
		return map[string]any{"reachable": false, "error": "sin respuesta"}, nil
	}
	st := map[string]any{"reachable": true}
	// /info ,ssss <versión> <nombre del servidor> <modelo> <firmware>
	if info := valores["/info"]; len(info) >= 4 {
		st["model"], st["firmware"] = fmt.Sprint(info[2]), fmt.Sprint(info[3])
	}
	for dir, lecturas := range leer {
		if len(valores[dir]) == 0 {
			continue
		}
		for _, l := range lecturas {
			switch v := valores[dir][0].(type) {
			case float32:
				if !l.silencio {
					// Con tres decimales: la mesa tiene 1024 pasos.
					st[l.clave] = math.Round(float64(v)*1000) / 1000
				}
			case int32:
				if l.silencio {
					st[l.clave] = v == l.callado
				}
			}
		}
	}
	return st, nil
}

// preguntar consulta varias direcciones por un mismo socket y devuelve los argumentos de cada
// respuesta. Lo que no llega no viene: por UDP se pierden, y se insiste una vez.
func (c *conn) preguntar(ctx context.Context, direcciones []string) (map[string][]any, error) {
	d := net.Dialer{Timeout: c.timeout}
	nc, err := d.DialContext(ctx, "udp", c.addr)
	if err != nil {
		return nil, fmt.Errorf("conectando a %s: %w", c.addr, err)
	}
	defer nc.Close()
	valores := map[string][]any{}
	buf := make([]byte, 1024)
	for intento := 0; intento < 2; intento++ {
		var faltan []string
		for _, dir := range direcciones {
			if _, ok := valores[dir]; !ok {
				faltan = append(faltan, dir)
			}
		}
		// De pocas en pocas, para no desbordar a la mesa.
		for tanda := range slices.Chunk(faltan, 20) {
			pendientes := map[string]bool{}
			for _, dir := range tanda {
				paquete, _ := oscCommand{address: dir}.encode(nil)
				if _, err := nc.Write(paquete); err != nil {
					return nil, fmt.Errorf("enviando a %s: %w", c.addr, err)
				}
				pendientes[dir] = true
			}
			for len(pendientes) > 0 {
				// La primera respuesta puede tardar; en cuanto la mesa habla, las demás van seguidas.
				espera := c.timeout
				if len(valores) > 0 {
					espera = min(c.timeout, 250*time.Millisecond)
				}
				fin := time.Now().Add(espera)
				if limite, ok := ctx.Deadline(); ok && limite.Before(fin) {
					fin = limite
				}
				_ = nc.SetReadDeadline(fin)
				n, err := nc.Read(buf)
				if err != nil {
					break
				}
				if dir, args, err := parseMessage(buf[:n]); err == nil && pendientes[dir] && len(args) > 0 {
					valores[dir] = args
					delete(pendientes, dir)
				}
			}
			if len(valores) == 0 {
				break // no hay nadie: no se insiste con las demás tandas
			}
		}
		if ctx.Err() != nil {
			break
		}
	}
	return valores, nil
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
