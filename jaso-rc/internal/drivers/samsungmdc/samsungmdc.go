// Package samsungmdc implementa un driver para displays profesionales Samsung
// que hablan MDC (Multiple Display Control) sobre TCP, puerto 1515 por defecto.
//
// Cada comando MDC viaja en un paquete con la forma:
//
//		| 0xAA | Cmd | ID | Len | Data[0..N] | Checksum |
//
//	  - 0xAA     = cabecera fija de todas las tramas MDC.
//	  - Cmd      = código de comando (0x11 power, 0x12 volumen, 0x13 mute, 0x14 fuente).
//	  - ID       = Display ID (dirección del equipo). 0xFE = broadcast (todos).
//	  - Len      = número de bytes de Data. 0 = consulta (leer el valor actual).
//	  - Data     = parámetros del comando.
//	  - Checksum = suma de Cmd+ID+Len+Data módulo 256 (se descarta el acarreo).
//
// En la configuración, el valor de cada comando es el código de comando seguido
// de sus datos, en hexadecimal: "11 01" (encender), "14 21" (HDMI 1) o "11"
// (consultar el estado de encendido: sin datos). El driver monta el marco,
// calcula el checksum e interpreta la respuesta (ACK 'A' / NAK 'N').
//
// El hueco "%v" ocupa el lugar de un byte que llega en tiempo de ejecución con
// el parámetro 'value' de la petición, igual que en el driver midas-x32. Se usa
// para el volumen: "12 %v" con value=50 pone el volumen al 50 %. Ojo: 'value' es
// decimal (0–100), no hexadecimal.
package samsungmdc

import (
	"context"
	"encoding/hex"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"jaso-rc/internal/drivers"
)

// Name es el nombre bajo el que se registra el driver.
const Name = "samsung-mdc"

// defaultPort es el puerto TCP estándar de MDC.
const defaultPort = 1515

// defaultDisplayID es la dirección usada si la configuración no la fija. 0xFE es
// el broadcast de MDC: llega a cualquier display sea cual sea su ID, que es lo
// más útil en la instalación típica de un solo display por IP. En daisy-chain,
// fija el ID de cada equipo con network.monitor_id.
const defaultDisplayID = 0xFE

// header es la cabecera fija de toda trama MDC.
const header = 0xAA

// respHeader es el código de comando que Samsung usa en sus respuestas.
const respHeader = 0xFF

// Códigos de respuesta (primer byte de los datos de la respuesta).
const (
	respACK = 'A' // 0x41: comando aceptado
	respNAK = 'N' // 0x4E: comando rechazado
)

// Códigos de comando usados por el driver para Status y para los rangos.
const (
	cmdPower  = 0x11
	cmdVolume = 0x12
)

// holeMax acota el valor que admite el hueco "%v" de cada comando. El volumen
// MDC llega hasta 0x64 (100); un valor mayor es un error de quien llama, no algo
// que deba descubrir el display. Los comandos que no estén aquí admiten el rango
// completo de un byte.
var holeMax = map[byte]byte{
	cmdVolume: 0x64,
}

func init() {
	drivers.Register(Name, Driver{})
}

// Driver crea conexiones a displays Samsung MDC.
type Driver struct{}

// Catalog publica los comandos MDC más habituales para que la UI los ofrezca.
// El valor es el cuerpo del comando (código + datos) en hexadecimal: es también
// el sitio donde ampliar el juego de comandos, sin tocar el resto del driver.
func (Driver) Catalog() []drivers.CommandSpec {
	return []drivers.CommandSpec{
		{Name: "power_on", Value: "11 01", Description: "Encender el display"},
		{Name: "power_off", Value: "11 00", Description: "Apagar el display (standby)"},
		{Name: "power_query", Value: "11", Description: "Consultar el estado de encendido"},
		{Name: "mute_on", Value: "13 01", Description: "Silenciar audio"},
		{Name: "mute_off", Value: "13 00", Description: "Quitar silencio"},
		{Name: "volume_set", Value: "12 %v", Description: "Fijar volumen (value: 0–100)"},
		{Name: "volume_query", Value: "12", Description: "Consultar el volumen"},
		{Name: "input_hdmi1", Value: "14 21", Description: "Fuente HDMI 1"},
		{Name: "input_hdmi2", Value: "14 23", Description: "Fuente HDMI 2"},
	}
}

// Points son las funciones y las entradas del display.
func (Driver) Points() []drivers.PointGroup {
	return []drivers.PointGroup{
		{ID: "f", Label: "Funciones", Fixed: []drivers.Point{
			drivers.Func("power", "Encender y apagar", "power_on", "11 01", "power_off", "11 00"),
			drivers.Func("volume_set", "Volumen", "volume_set", "12 %v"),
			drivers.Func("mute", "Silenciar", "mute_on", "13 01", "mute_off", "13 00"),
		}},
		{ID: "input", Label: "Entradas", Fixed: []drivers.Point{
			drivers.Input("input_hdmi1", "HDMI 1", "14 21"), drivers.Input("input_hdmi2", "HDMI 2", "14 23"),
			drivers.Input("input_hdmi3", "HDMI 3", "14 31"), drivers.Input("input_hdmi4", "HDMI 4", "14 33"),
			drivers.Input("input_displayport1", "DisplayPort", "14 25"), drivers.Input("input_dvi1", "DVI", "14 18"),
			drivers.Input("input_vga", "PC (VGA)", "14 14"), drivers.Input("input_magicinfo", "MagicInfo", "14 60"),
		}},
	}
}

// Level: el volumen.
func (Driver) Level(v string) (drivers.Level, bool) {
	return drivers.Level{Max: 100, Step: 1, Reported: true}, v == "12 %v"
}

// Reports: si está encendido y qué entrada tiene.
func (Driver) Reports(v string) bool { return v == "11 01" || strings.HasPrefix(v, "14 ") }

// Connect valida la configuración (incluidos los cuerpos hex de cada comando) y
// devuelve una Conn lista para usar. La conexión es efímera por comando.
func (Driver) Connect(_ context.Context, cfg drivers.DeviceConfig) (drivers.Conn, error) {
	if cfg.Transport != "" && cfg.Transport != "tcp" {
		return nil, fmt.Errorf("samsung-mdc solo soporta transport tcp, recibido %q", cfg.Transport)
	}
	if cfg.Host == "" {
		return nil, fmt.Errorf("samsung-mdc requiere host")
	}
	// Valida por adelantado que todos los cuerpos sean correctos, para que un
	// comando mal escrito falle al dar de alta el equipo y no en la sala.
	for name, raw := range cfg.Commands {
		if _, err := parseBody(raw); err != nil {
			return nil, fmt.Errorf("samsung-mdc: comando %q inválido: %w", name, err)
		}
	}

	port := cfg.Port
	if port == 0 {
		port = defaultPort
	}
	displayID := cfg.MonitorID
	if displayID == 0 {
		displayID = defaultDisplayID
	}
	if displayID < 0 || displayID > 255 {
		return nil, fmt.Errorf("samsung-mdc: monitor_id fuera de rango (0-255): %d", displayID)
	}
	timeout := time.Duration(cfg.TimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	return &conn{
		cfg:       cfg,
		addr:      net.JoinHostPort(cfg.Host, fmt.Sprint(port)),
		displayID: byte(displayID),
		timeout:   timeout,
	}, nil
}

// conn representa un display Samsung concreto controlado por MDC.
type conn struct {
	cfg       drivers.DeviceConfig
	addr      string
	displayID byte
	timeout   time.Duration
}

// Do monta el paquete del comando configurado, lo envía y comprueba la respuesta.
func (c *conn) Do(ctx context.Context, command string, params map[string]any) (drivers.Result, error) {
	raw, ok := c.cfg.Commands[command]
	if !ok {
		return drivers.Result{}, fmt.Errorf("comando %q no configurado para el equipo %q", command, c.cfg.ID)
	}
	b, err := parseBody(raw)
	if err != nil {
		return drivers.Result{}, err
	}
	data, err := b.resolve(params)
	if err != nil {
		return drivers.Result{}, fmt.Errorf("comando %q: %w", command, err)
	}
	resp, err := c.send(ctx, b.cmd, data)
	if err != nil {
		return drivers.Result{}, err
	}
	// Best-effort, como el resto de drivers: si el display no contestó dentro del
	// timeout no lo damos por fallado, pero tampoco inventamos un ACK.
	if len(resp) == 0 {
		return drivers.Result{}, nil
	}
	r, err := parseResponse(resp)
	if err != nil {
		return drivers.Result{Raw: hexStr(resp)}, err
	}
	if !r.ack {
		return drivers.Result{Raw: hexStr(resp)}, fmt.Errorf("el display rechazó el comando (NAK)")
	}
	if len(r.val) > 0 {
		return drivers.Result{Raw: "ACK " + hexStr(r.val)}, nil
	}
	return drivers.Result{Raw: "ACK"}, nil
}

// Status consulta el estado de encendido (comando 0x11 sin datos) para reportar
// alcanzabilidad y, si el display lo dice, el estado de energía.
func (c *conn) Status(ctx context.Context) (map[string]any, error) {
	resp, err := c.send(ctx, cmdPower, nil)
	if err != nil {
		return map[string]any{"reachable": false, "error": err.Error()}, nil
	}
	st := map[string]any{"reachable": true}
	r, err := parseResponse(resp)
	if err != nil {
		return st, nil // alcanzable, pero no entendemos lo que dijo
	}
	if r.ack && r.cmd == cmdPower && len(r.val) > 0 {
		switch r.val[0] {
		case 0x00:
			st["power"] = "off"
		case 0x01:
			st["power"] = "on"
		}
	}
	if st["power"] != "on" {
		drivers.Active(st, c.cfg.Commands, func(v string) (bool, bool) { return v == "11 01" && st["power"] == "off", false })
		return st, nil
	}
	// El estado general (0x00): encendido, volumen, silencio, entrada…
	entrada := -1
	if resp, err := c.send(ctx, 0x00, nil); err == nil {
		if r, err := parseResponse(resp); err == nil && r.ack && r.cmd == 0x00 && len(r.val) >= 4 {
			for n, v := range c.cfg.Commands {
				if v == "12 %v" {
					st[n] = int(r.val[1])
				}
			}
			st["mute"] = r.val[2] == 1
			entrada = int(r.val[3])
		}
	}
	drivers.Active(st, c.cfg.Commands, func(v string) (bool, bool) {
		b, err := parseBody(v)
		if err != nil || len(b.data) != 1 {
			return false, false
		}
		if b.cmd == cmdPower {
			return b.data[0].val == 1, true
		}
		puesta := int(b.data[0].val)
		// HDMI 1 con un ordenador se anuncia como «HDMI1_PC» (22), y así las demás.
		return b.cmd == 0x14 && entrada >= 0, puesta == entrada || (puesta == 0x21 || puesta == 0x23 || puesta == 0x31 || puesta == 0x33) && puesta+1 == entrada
	})
	return st, nil
}

// Close no hace nada: la conexión es efímera por comando.
func (c *conn) Close() error { return nil }

// send monta el marco MDC para un comando y sus datos, lo transmite y devuelve
// la respuesta cruda del display.
func (c *conn) send(ctx context.Context, cmd byte, data []byte) ([]byte, error) {
	frame := buildFrame(cmd, c.displayID, data)

	d := net.Dialer{Timeout: c.timeout}
	nc, err := d.DialContext(ctx, "tcp", c.addr)
	if err != nil {
		return nil, fmt.Errorf("conectando a %s: %w", c.addr, err)
	}
	defer nc.Close()

	_ = nc.SetDeadline(time.Now().Add(c.timeout))
	if _, err := nc.Write(frame); err != nil {
		return nil, fmt.Errorf("enviando comando: %w", err)
	}
	buf := make([]byte, 128)
	n, _ := nc.Read(buf) // best-effort: no todos los comandos responden
	return buf[:n], nil
}

// buildFrame construye el paquete MDC completo (con checksum) para un comando,
// un Display ID y unos datos. Len es el número de bytes de datos: 0 = consulta.
func buildFrame(cmd, displayID byte, data []byte) []byte {
	frame := make([]byte, 0, len(data)+5)
	frame = append(frame, header, cmd, displayID, byte(len(data)))
	frame = append(frame, data...)
	// El checksum excluye la cabecera 0xAA.
	frame = append(frame, checksum(frame[1:]))
	return frame
}

// checksum es la suma de los bytes dados módulo 256: el acarreo se descarta, que
// es justo lo que hace la conversión a byte.
func checksum(b []byte) byte {
	var sum byte
	for _, v := range b {
		sum += v
	}
	return sum
}

// response es una respuesta MDC ya validada.
type response struct {
	ack bool   // 'A' = aceptado, 'N' = rechazado
	cmd byte   // comando al que responde
	val []byte // valor devuelto (vacío en un ACK sin datos)
}

// parseResponse valida una respuesta MDC y la descompone. Formato:
//
//	| 0xAA | 0xFF | ID | Len | 'A'|'N' | Cmd | Val… | Checksum |
//
// Len cuenta los bytes de datos ('A'/'N' + Cmd + Val), así que la trama completa
// mide Len+5 bytes.
func parseResponse(resp []byte) (response, error) {
	if len(resp) < 5 {
		return response{}, fmt.Errorf("respuesta MDC demasiado corta: % X", resp)
	}
	if resp[0] != header {
		return response{}, fmt.Errorf("respuesta MDC sin cabecera 0xAA: % X", resp)
	}
	if resp[1] != respHeader {
		return response{}, fmt.Errorf("respuesta MDC con cabecera inesperada %#x: % X", resp[1], resp)
	}
	length := int(resp[3])
	if length < 2 {
		return response{}, fmt.Errorf("respuesta MDC con longitud inválida %d: % X", length, resp)
	}
	if len(resp) < length+5 {
		return response{}, fmt.Errorf("respuesta MDC incompleta: % X", resp)
	}
	data := resp[4 : 4+length]
	if got, want := resp[4+length], checksum(resp[1:4+length]); got != want {
		return response{}, fmt.Errorf("checksum de la respuesta incorrecto (%#x, esperado %#x): % X", got, want, resp)
	}
	r := response{cmd: data[1], val: data[2:]}
	switch data[0] {
	case respACK:
		r.ack = true
	case respNAK:
		r.ack = false
	default:
		return response{}, fmt.Errorf("respuesta MDC sin ACK/NAK (%#x): % X", data[0], resp)
	}
	return r, nil
}

// dataByte es un byte del cuerpo de un comando: o un literal, o el hueco "%v"
// que se rellena en tiempo de ejecución con el parámetro 'value'.
type dataByte struct {
	val  byte
	hole bool
}

// body es un comando del catálogo ya interpretado: su código y sus datos.
type body struct {
	cmd  byte
	data []dataByte
}

// resolve devuelve los datos del comando con los huecos "%v" ya rellenados con
// el parámetro 'value' de la petición.
func (b body) resolve(params map[string]any) ([]byte, error) {
	out := make([]byte, len(b.data))
	for i, d := range b.data {
		if !d.hole {
			out[i] = d.val
			continue
		}
		v, err := resolveHole(b.cmd, params)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

// resolveHole toma el parámetro 'value' de la petición y lo convierte al byte
// que ocupa el hueco, comprobando el rango que admite el comando.
func resolveHole(cmd byte, params map[string]any) (byte, error) {
	raw, ok := params["value"]
	if !ok {
		return 0, fmt.Errorf("este comando requiere el parámetro 'value'")
	}
	s := strings.TrimSpace(fmt.Sprint(raw))
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("'value' debe ser un entero decimal: %q", s)
	}
	max := byte(0xFF)
	if m, ok := holeMax[cmd]; ok {
		max = m
	}
	if n < 0 || n > int(max) {
		return 0, fmt.Errorf("'value' fuera de rango (0-%d): %d", max, n)
	}
	return byte(n), nil
}

// parseBody interpreta el cuerpo de un comando del catálogo ("11 01", "14 21",
// "11", "12 %v") como el código de comando seguido de sus datos. Ignora espacios
// de más, no distingue mayúsculas de minúsculas y acepta los bytes pegados
// ("1101") o separados ("11 01").
func parseBody(raw string) (body, error) {
	var items []dataByte
	for _, field := range strings.Fields(raw) {
		if field == "%v" {
			items = append(items, dataByte{hole: true})
			continue
		}
		b, err := hex.DecodeString(field)
		if err != nil {
			return body{}, fmt.Errorf("hex inválido %q en %q: %w", field, raw, err)
		}
		for _, v := range b {
			items = append(items, dataByte{val: v})
		}
	}
	if len(items) == 0 {
		return body{}, fmt.Errorf("cuerpo vacío")
	}
	if items[0].hole {
		return body{}, fmt.Errorf("el hueco %%v no puede ser el código de comando en %q", raw)
	}
	return body{cmd: items[0].val, data: items[1:]}, nil
}

// hexStr formatea bytes como pares hex separados por espacio, para diagnósticos.
func hexStr(b []byte) string {
	parts := make([]string, len(b))
	for i, v := range b {
		parts[i] = fmt.Sprintf("%02X", v)
	}
	return strings.Join(parts, " ")
}
