// Package philipssicp implementa un driver para displays profesionales Philips
// que hablan SICP (Serial/Ethernet Interface Communication Protocol) sobre TCP,
// puerto 5000 por defecto.
//
// Cada comando SICP viaja en un paquete con la forma:
//
//		| MsgSize | Control | Group | Data[0..N] | Checksum |
//
//	  - MsgSize  = número total de bytes del paquete (Control..Checksum incluidos).
//	  - Control  = Monitor ID (dirección del equipo; 1 por defecto, 0 = broadcast).
//	  - Group    = Group ID; aquí siempre 0x00 (control por Monitor ID).
//	  - Data     = cuerpo del comando: código de comando + sus parámetros.
//	  - Checksum = XOR de todos los bytes anteriores.
//
// En la configuración, el valor de cada comando es justamente ese cuerpo (Data)
// en hexadecimal: el código de comando seguido de sus parámetros. Por ejemplo
// "18 02" (encender) o "AC 0D" (fuente HDMI 1). El driver se encarga de montar
// el marco, calcular el checksum y de interpretar la respuesta del display
// (ACK 0x06 / NACK 0x15 / NAV 0x18).
package philipssicp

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
const Name = "philips-sicp"

// defaultPort es el puerto TCP estándar de SICP.
const defaultPort = 5000

// defaultMonitorID es la dirección usada si la configuración no la fija.
const defaultMonitorID = 1

// Códigos de respuesta del report de control de comunicación (Data[0]=0x00).
const (
	respACK  = 0x06 // comando ejecutado correctamente
	respNACK = 0x15 // comando corrupto / error de transmisión
	respNAV  = 0x18 // válido pero no disponible / no aplicable
)

func init() {
	drivers.Register(Name, Driver{})
}

// Driver crea conexiones a displays Philips SICP.
type Driver struct{}

// Catalog publica los comandos SICP más habituales para que la UI los ofrezca.
// El valor es el cuerpo del comando (código + datos) en hexadecimal.
func (Driver) Catalog() []drivers.CommandSpec {
	return []drivers.CommandSpec{
		{Name: "power_on", Value: "18 02", Description: "Encender el display"},
		{Name: "power_off", Value: "18 01", Description: "Apagar el display (standby)"},
		{Name: "input_hdmi1", Value: "AC 0D", Description: "Fuente HDMI 1"},
		{Name: "input_hdmi2", Value: "AC 06", Description: "Fuente HDMI 2"},
		{Name: "input_hdmi3", Value: "AC 0F", Description: "Fuente HDMI 3"},
		{Name: "input_displayport1", Value: "AC 0A", Description: "Fuente DisplayPort 1"},
		{Name: "input_vga", Value: "AC 05", Description: "Fuente VGA"},
		{Name: "input_mediaplayer", Value: "AC 16", Description: "Fuente Media Player"},
		{Name: "input_browser", Value: "AC 10", Description: "Fuente Browser"},
		{Name: "volume_mute_on", Value: "47 01", Description: "Silenciar audio"},
		{Name: "volume_mute_off", Value: "47 00", Description: "Quitar silencio"},
		{Name: "backlight_on", Value: "72 00", Description: "Encender backlight (mostrar imagen)"},
		{Name: "backlight_off", Value: "72 01", Description: "Apagar backlight (picture mute)"},
		{Name: "factory_reset", Value: "56", Description: "Restablecer valores de fábrica"},
	}
}

// Points son las funciones y las entradas del display.
func (Driver) Points() []drivers.PointGroup {
	return []drivers.PointGroup{
		{ID: "f", Label: "Funciones", Fixed: []drivers.Point{
			drivers.Func("power", "Encender y apagar", "power_on", "18 02", "power_off", "18 01"),
			drivers.Func("volume_set", "Volumen", "volume_set", "44 %v"),
			drivers.Func("mute", "Silenciar", "volume_mute_on", "47 01", "volume_mute_off", "47 00"),
			drivers.Func("backlight", "Tapar la imagen", "backlight_off", "72 01", "backlight_on", "72 00"),
		}},
		{ID: "input", Label: "Entradas", Fixed: []drivers.Point{
			drivers.Input("input_hdmi1", "HDMI 1", "AC 0D"), drivers.Input("input_hdmi2", "HDMI 2", "AC 06"),
			drivers.Input("input_hdmi3", "HDMI 3", "AC 0F"), drivers.Input("input_hdmi4", "HDMI 4", "AC 19"),
			drivers.Input("input_displayport1", "DisplayPort 1", "AC 0A"), drivers.Input("input_displayport2", "DisplayPort 2", "AC 07"),
			drivers.Input("input_dvi1", "DVI", "AC 0E"), drivers.Input("input_vga", "VGA", "AC 05"), drivers.Input("input_ops", "OPS (PC interno)", "AC 0B"),
			drivers.Input("input_mediaplayer", "Reproductor", "AC 16"), drivers.Input("input_browser", "Navegador", "AC 10"),
		}},
	}
}

// Level: el volumen.
func (Driver) Level(v string) (drivers.Level, bool) {
	return drivers.Level{Max: 100, Step: 1, Reported: true}, v == "44 %v"
}

// Reports: si está encendido y qué entrada tiene.
func (Driver) Reports(v string) bool { return v == "18 02" || strings.HasPrefix(v, "AC ") }

// Connect valida la configuración (incluidos los cuerpos hex de cada comando) y
// devuelve una Conn lista para usar. La conexión es efímera por comando.
func (Driver) Connect(_ context.Context, cfg drivers.DeviceConfig) (drivers.Conn, error) {
	if cfg.Transport != "" && cfg.Transport != "tcp" {
		return nil, fmt.Errorf("philips-sicp solo soporta transport tcp, recibido %q", cfg.Transport)
	}
	if cfg.Host == "" {
		return nil, fmt.Errorf("philips-sicp requiere host")
	}
	// Valida por adelantado que todos los cuerpos de comando sean hex correcto.
	for name, body := range cfg.Commands {
		if _, err := parseBody(strings.ReplaceAll(body, "%v", "00")); err != nil {
			return nil, fmt.Errorf("philips-sicp: comando %q inválido: %w", name, err)
		}
	}

	port := cfg.Port
	if port == 0 {
		port = defaultPort
	}
	monitorID := cfg.MonitorID
	if monitorID == 0 {
		monitorID = defaultMonitorID
	}
	if monitorID < 0 || monitorID > 255 {
		return nil, fmt.Errorf("philips-sicp: monitor_id fuera de rango (0-255): %d", monitorID)
	}
	timeout := time.Duration(cfg.TimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	return &conn{
		cfg:       cfg,
		addr:      net.JoinHostPort(cfg.Host, fmt.Sprint(port)),
		monitorID: byte(monitorID),
		timeout:   timeout,
	}, nil
}

// conn representa un display Philips concreto controlado por SICP.
type conn struct {
	cfg       drivers.DeviceConfig
	addr      string
	monitorID byte
	timeout   time.Duration
}

// Do monta el paquete del comando configurado, lo envía y comprueba la respuesta.
func (c *conn) Do(ctx context.Context, command string, params map[string]any) (drivers.Result, error) {
	body, ok := c.cfg.Commands[command]
	if !ok {
		return drivers.Result{}, fmt.Errorf("comando %q no configurado para el equipo %q", command, c.cfg.ID)
	}
	n := 0
	if strings.Contains(body, "%v") {
		f, err := strconv.ParseFloat(fmt.Sprint(params["value"]), 64)
		if err != nil || f < 0 || f > 100 {
			return drivers.Result{}, fmt.Errorf("el valor va de 0 a 100: %v", params["value"])
		}
		n = int(f + 0.5)
	}
	data, err := parseBody(strings.ReplaceAll(body, "%v", fmt.Sprintf("%02X", n)))
	if err != nil {
		return drivers.Result{}, err
	}
	// El volumen lleva dos datos, altavoces y salida de audio. Los modelos antiguos solo quieren uno y
	// rechazan los dos.
	if body == "44 %v" {
		if resp, err := c.send(ctx, append(data, data[1])); err == nil {
			if code, ok := controlReport(resp); ok && code == respACK {
				return drivers.Result{Raw: "ACK"}, nil
			}
		}
	}
	resp, err := c.send(ctx, data)
	if err != nil {
		return drivers.Result{}, err
	}
	// Interpreta el report: si es un report de control (Data[0]=0x00), el
	// código en Data[1] indica ACK/NACK/NAV.
	if code, ok := controlReport(resp); ok {
		switch code {
		case respACK:
			return drivers.Result{Raw: "ACK"}, nil
		case respNACK:
			return drivers.Result{Raw: hexStr(resp)}, fmt.Errorf("el display rechazó el comando (NACK)")
		case respNAV:
			return drivers.Result{Raw: hexStr(resp)}, fmt.Errorf("comando no disponible en este display (NAV)")
		}
	}
	// Otro tipo de respuesta (get-report u otros): la devolvemos en hex.
	return drivers.Result{Raw: hexStr(resp)}, nil
}

// Status consulta el estado de encendido (comando Get power state 0x19) para
// reportar alcanzabilidad y, si es posible, el estado de energía.
func (c *conn) Status(ctx context.Context) (map[string]any, error) {
	resp, err := c.send(ctx, []byte{0x19})
	if err != nil {
		return map[string]any{"reachable": false, "error": err.Error()}, nil
	}
	st := map[string]any{"reachable": true}
	// Report de power state: | Size | Ctrl | Group | 0x19 | valor | cksum |
	if len(resp) >= 6 && resp[3] == 0x19 {
		switch resp[4] {
		case 0x01:
			st["power"] = "off"
		case 0x02:
			st["power"] = "on"
		}
	}
	// Apagado no hay más que preguntar, y tardaría en no contestar.
	entrada := -1
	if st["power"] == "on" {
		if v, ok := c.leer(ctx, 0xAD); ok {
			entrada = int(v)
		}
		for n, v := range c.cfg.Commands {
			switch v {
			case "44 %v":
				if x, ok := c.leer(ctx, 0x45); ok {
					st[n] = int(x)
				}
			case "47 01":
				if x, ok := c.leer(ctx, 0x46); ok {
					st["mute"] = x == 1
				}
			}
		}
	}
	drivers.Active(st, c.cfg.Commands, func(v string) (bool, bool) {
		if v == "18 02" {
			return st["power"] != nil, st["power"] == "on"
		}
		b, err := parseBody(strings.ReplaceAll(v, "%v", "00"))
		return err == nil && len(b) >= 2 && b[0] == 0xAC && entrada >= 0, len(b) >= 2 && int(b[1]) == entrada
	})
	return st, nil
}

// leer pide un valor y devuelve su primer dato.
func (c *conn) leer(ctx context.Context, codigo byte) (byte, bool) {
	resp, err := c.send(ctx, []byte{codigo})
	if err != nil || len(resp) < 6 || resp[3] != codigo {
		return 0, false
	}
	return resp[4], true
}

// Close no hace nada: la conexión es efímera por comando.
func (c *conn) Close() error { return nil }

// send monta el marco SICP para un cuerpo de datos, lo transmite y devuelve la
// respuesta cruda del display.
func (c *conn) send(ctx context.Context, data []byte) ([]byte, error) {
	frame := buildFrame(c.monitorID, data)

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
	n, _ := nc.Read(buf) // best-effort: algunos comandos/monitores no responden
	return buf[:n], nil
}

// buildFrame construye el paquete SICP completo (con checksum) para un cuerpo de
// datos, un Monitor ID dado y Group 0x00.
func buildFrame(monitorID byte, data []byte) []byte {
	size := byte(len(data) + 4) // Size + Control + Group + Data... + Checksum
	frame := make([]byte, 0, int(size))
	frame = append(frame, size, monitorID, 0x00)
	frame = append(frame, data...)
	frame = append(frame, checksum(frame))
	return frame
}

// checksum es el XOR de todos los bytes dados.
func checksum(b []byte) byte {
	var x byte
	for _, v := range b {
		x ^= v
	}
	return x
}

// controlReport indica si la respuesta es un report de control de comunicación
// (Data[0]=0x00) y, en tal caso, devuelve el código de Data[1].
func controlReport(resp []byte) (byte, bool) {
	// | Size | Control | Group | 0x00 | code | Checksum |
	if len(resp) >= 6 && resp[3] == 0x00 {
		return resp[4], true
	}
	return 0, false
}

// parseBody convierte el cuerpo hexadecimal de un comando ("18 02", "ac0d"…) en
// bytes. Ignora espacios y no distingue mayúsculas/minúsculas.
func parseBody(body string) ([]byte, error) {
	cleaned := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, body)
	if cleaned == "" {
		return nil, fmt.Errorf("cuerpo vacío")
	}
	b, err := hex.DecodeString(cleaned)
	if err != nil {
		return nil, fmt.Errorf("hex inválido %q: %w", body, err)
	}
	return b, nil
}

// hexStr formatea bytes como pares hex separados por espacio, para diagnósticos.
func hexStr(b []byte) string {
	parts := make([]string, len(b))
	for i, v := range b {
		parts[i] = fmt.Sprintf("%02X", v)
	}
	return strings.Join(parts, " ")
}
