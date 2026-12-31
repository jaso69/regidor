// Package novastar controla los procesadores LED NovaStar VX400, VX600 y VX1000 por TCP (5200).
//
// El protocolo es binario. Cada petición, y su respuesta con la cabecera al revés:
//
//	55 AA 00 n FE | destino (5) | 0=leer 1=escribir 00 | dirección (4, LE) | largo (2, LE) | datos | suma (2, LE)
//
// La suma es la de todos los bytes tras la cabecera más 0x5555. Los VX Pro hablan otro protocolo.
//
// Valores de los comandos: «brightness %v» (0–100), «mode normal|freeze|black», «preset 1»…«preset 10»
// e «input <capa 1-3> <conector 0-7>».
package novastar

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"jaso-rc/internal/drivers"
)

// Name es el nombre del driver.
const Name = "novastar-vx"

const (
	dirModelo = 0x00000002
	dirBrillo = 0x02000001
	dirModo   = 0x13000004
	dirPreset = 0x13510100
	dirCapa   = 0x13020010 // más 0x30 por capa; el conector está 2 bytes después
)

var modos = map[string]byte{"normal": 3, "freeze": 4, "black": 5}

func init() { drivers.Register(Name, Driver{}) }

// Driver crea conexiones a procesadores VX.
type Driver struct{}

// Hint avisa de la familia que no vale.
func (Driver) Hint() string {
	return "Para VX400, VX600 y VX1000. Los VX Pro usan otro protocolo y no responden a este."
}

// Points son las funciones de la VX.
func (Driver) Points() []drivers.PointGroup {
	entradas := []drivers.Point{}
	for i, e := range []string{"HDMI 1", "HDMI 2", "DVI 1", "DVI 2", "SDI", "OPT 1", "OPT 2", "Mosaico"} {
		id := "input_" + strings.ToLower(strings.ReplaceAll(e, " ", ""))
		entradas = append(entradas, drivers.Input(id, e, fmt.Sprintf("input 1 %d", i)))
	}
	return []drivers.PointGroup{
		{ID: "f", Label: "Funciones", Fixed: []drivers.Point{
			drivers.Func("brightness", "Brillo", "brightness", "brightness %v"),
			drivers.Func("blackout", "Pantalla en negro", "blackout_on", "mode black", "blackout_off", "mode normal"),
			drivers.Func("freeze", "Congelar la imagen", "freeze_on", "mode freeze", "freeze_off", "mode normal"),
		}},
		{ID: "input", Label: "Entradas de la capa principal", Fixed: entradas},
		{ID: "preset_", Label: "Presets", Item: "Preset", From: 1, To: 10, Commands: []drivers.CommandSpec{{Name: "preset_{n}", Value: "preset {n}"}}},
	}
}

// Level: el brillo. La VX no documenta cómo leerlo.
func (Driver) Level(v string) (drivers.Level, bool) {
	return drivers.Level{Max: 100, Step: 1}, v == "brightness %v"
}

// Reports: la entrada de cada capa se puede leer.
func (Driver) Reports(v string) bool { return strings.HasPrefix(v, "input ") }

// Connect comprueba los comandos.
func (Driver) Connect(_ context.Context, cfg drivers.DeviceConfig) (drivers.Conn, error) {
	if cfg.Host == "" {
		return nil, fmt.Errorf("%s requiere host", Name)
	}
	for n, v := range cfg.Commands {
		if _, err := trama(v, "50"); err != nil {
			return nil, fmt.Errorf("%s: comando %q: %w", Name, n, err)
		}
	}
	if cfg.Port == 0 {
		cfg.Port = 5200
	}
	t := time.Duration(cfg.TimeoutMS) * time.Millisecond
	if t <= 0 {
		t = 2 * time.Second
	}
	return &conn{cfg: cfg, timeout: t, addr: net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))}, nil
}

type conn struct {
	cfg     drivers.DeviceConfig
	addr    string
	timeout time.Duration
}

func (c *conn) Close() error { return nil }

// Do manda el comando y espera a que la VX lo confirme.
func (c *conn) Do(ctx context.Context, command string, params map[string]any) (drivers.Result, error) {
	v, ok := c.cfg.Commands[command]
	if !ok {
		return drivers.Result{}, fmt.Errorf("comando %q no configurado para el equipo %q", command, c.cfg.ID)
	}
	t, err := trama(v, fmt.Sprint(params["value"]))
	if err != nil {
		return drivers.Result{}, err
	}
	if _, err := c.cambiar(ctx, t); err != nil {
		return drivers.Result{}, err
	}
	return drivers.Result{Raw: "OK"}, nil
}

// Status lee el modelo y, si hay entradas elegidas, cuál está puesta en cada capa.
func (c *conn) Status(ctx context.Context) (map[string]any, error) {
	r, err := c.cambiar(ctx, [][]byte{montar(false, dirModelo, nil, 2)})
	if err != nil {
		return map[string]any{"reachable": false, "error": err.Error()}, nil
	}
	st := map[string]any{"reachable": true}
	if len(r[0]) == 2 {
		st["model"] = map[uint16]string{0x620C: "VX1000", 0x620E: "VX600", 0x6211: "VX400"}[binary.LittleEndian.Uint16(r[0])]
	}
	puestas := map[int]int{}
	for _, v := range c.cfg.Commands {
		var capa, conector int
		if n, _ := fmt.Sscanf(v, "input %d %d", &capa, &conector); n != 2 {
			continue
		}
		if _, ya := puestas[capa]; ya {
			continue
		}
		puestas[capa] = -1
		if b, err := c.cambiar(ctx, [][]byte{montar(false, dirCapa+uint32(capa-1)*0x30, nil, 48)}); err == nil && len(b[0]) == 48 {
			puestas[capa] = int(b[0][2])
		}
	}
	drivers.Active(st, c.cfg.Commands, func(v string) (bool, bool) {
		var capa, conector int
		n, _ := fmt.Sscanf(v, "input %d %d", &capa, &conector)
		puesta, sabida := puestas[capa]
		return n == 2 && sabida && puesta >= 0, puesta == conector
	})
	return st, nil
}

// cambiar manda las tramas por una conexión, de una en una, y devuelve los datos de cada respuesta.
func (c *conn) cambiar(ctx context.Context, tramas [][]byte) ([][]byte, error) {
	d := net.Dialer{Timeout: c.timeout}
	nc, err := d.DialContext(ctx, "tcp", c.addr)
	if err != nil {
		return nil, fmt.Errorf("conectando a %s: %w", c.addr, err)
	}
	defer nc.Close()
	br, datos := bufio.NewReader(nc), [][]byte{}
	for _, t := range tramas {
		_ = nc.SetDeadline(time.Now().Add(c.timeout))
		if _, err := nc.Write(t); err != nil {
			return nil, fmt.Errorf("enviando: %w", err)
		}
		cab := make([]byte, 18)
		if _, err := io.ReadFull(br, cab); err != nil {
			return nil, fmt.Errorf("el procesador no contesta: %w", err)
		}
		if cab[0] != 0xAA || cab[1] != 0x55 {
			return nil, fmt.Errorf("respuesta que no es de una VX: % X", cab)
		}
		resto := make([]byte, int(binary.LittleEndian.Uint16(cab[16:]))+2)
		if _, err := io.ReadFull(br, resto); err != nil {
			return nil, fmt.Errorf("respuesta incompleta: %w", err)
		}
		todo := append(cab, resto...)
		if suma(todo[2:len(todo)-2]) != binary.LittleEndian.Uint16(todo[len(todo)-2:]) {
			return nil, fmt.Errorf("respuesta con la suma mal: % X", todo)
		}
		datos = append(datos, resto[:len(resto)-2])
	}
	return datos, nil
}

func suma(b []byte) uint16 {
	s := uint16(0x5555)
	for _, x := range b {
		s += uint16(x)
	}
	return s
}

func montar(escribir bool, dir uint32, datos []byte, largo int) []byte {
	t := []byte{0x55, 0xAA, 0, 0, 0xFE, 0, 0, 0, 0, 0, 0, 0}
	if dir == dirBrillo { // el brillo va a las tarjetas receptoras, a todas
		copy(t[5:], []byte{0xFF, 1, 0xFF, 0xFF, 0xFF})
	}
	if escribir {
		t[10], largo = 1, len(datos)
	}
	t = binary.LittleEndian.AppendUint32(t, dir)
	t = binary.LittleEndian.AppendUint16(t, uint16(largo))
	t = append(t, datos...)
	return binary.LittleEndian.AppendUint16(t, suma(t[2:]))
}

func trama(v, valor string) ([][]byte, error) {
	f := strings.Fields(v)
	n := make([]int, 0, 2)
	for _, x := range f[min(1, len(f)):] {
		if x == "%v" {
			x = valor
		}
		if i, err := strconv.ParseFloat(x, 64); err == nil {
			n = append(n, int(i+0.5))
		}
	}
	uno := func(dir uint32, datos ...byte) ([][]byte, error) { return [][]byte{montar(true, dir, datos, 0)}, nil }
	switch {
	case len(f) == 2 && f[0] == "brightness" && len(n) == 1 && n[0] >= 0 && n[0] <= 100:
		return uno(dirBrillo, byte((n[0]*255+50)/100))
	case len(f) == 2 && f[0] == "mode" && modos[f[1]] != 0:
		return uno(dirModo, modos[f[1]], 0)
	case len(f) == 2 && f[0] == "preset" && len(n) == 1 && n[0] >= 1 && n[0] <= 10:
		return uno(dirPreset, byte(n[0]-1))
	case len(f) == 3 && f[0] == "input" && len(n) == 2 && n[0] >= 1 && n[0] <= 3 && n[1] >= 0 && n[1] <= 7:
		return uno(dirCapa+2+uint32(n[0]-1)*0x30, byte(n[1]), 0, 0)
	}
	return nil, fmt.Errorf("orden no válida: %q (valor %s)", v, valor)
}
