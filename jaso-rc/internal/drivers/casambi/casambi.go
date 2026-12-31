// Package casambi controla luces Casambi a través de una pasarela Lithernet en modo «UDP Casambi
// Command», con los datos en «Hex with dot».
//
// Cada mensaje son bytes en hexadecimal separados por puntos y acabados en CR LF:
//
//	red . 72 . largo . orden . argumentos
//
// La red 255 (ff) vale para cualquier pasarela. La pasarela contesta a su mismo puerto, así que hay que
// escuchar en él: el puerto se comparte entre todos los equipos Casambi (ver enchufe).
//
// Valores de los comandos: «all|group <n>|unit <n>|scene <n>» seguido de «level» (0–255, del parámetro),
// «on» u «off».
package casambi

import (
	"context"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"jaso-rc/internal/drivers"
)

// Name es el nombre del driver.
const Name = "casambi-lithernet"

const (
	puerto  = 10009
	seguido = 600 * time.Millisecond
)

func init() { drivers.Register(Name, Driver{}) }

// Driver crea conexiones a pasarelas Lithernet.
type Driver struct{}

// Hint dice cómo tiene que estar la pasarela.
func (Driver) Hint() string {
	return "Es para la pasarela Lithernet. En su página web elige el modo «UDP Casambi Command», los datos en «Hex with dot» y el mismo puerto que aquí. Los números de escena y de grupo son los de la app Casambi."
}

func luz(id, destino string) []drivers.CommandSpec {
	return []drivers.CommandSpec{{Name: id + "_fader", Value: destino + " level"}, {Name: id + "_on", Value: destino + " on"}, {Name: id + "_off", Value: destino + " off"}}
}

// Points son las escenas, los grupos y las luminarias. La pasarela no dice sus nombres.
func (Driver) Points() []drivers.PointGroup {
	return []drivers.PointGroup{
		{ID: "all", Label: "Todas", Item: "Todas las luces", Commands: luz("all", "all")},
		{ID: "scene_", Label: "Escenas", Item: "Escena", From: 1, To: 64, Commands: []drivers.CommandSpec{{Name: "scene_{n}", Value: "scene {n} on"}}},
		{ID: "group", Label: "Grupos", Item: "Grupo", From: 1, To: 32, Commands: luz("group{n}", "group {n}")},
		{ID: "unit", Label: "Luminarias", Item: "Luminaria", From: 1, To: 64, Commands: luz("unit{n}", "unit {n}")},
	}
}

var valor = regexp.MustCompile(`^(all|group (\d+)|unit (\d+)|scene (\d+)) (level|on|off)$`)

// Level: la intensidad.
func (Driver) Level(v string) (drivers.Level, bool) {
	return drivers.Level{Max: 255, Step: 1, Reported: true}, valor.MatchString(v) && strings.HasSuffix(v, " level")
}

// Reports: la escena activa.
func (Driver) Reports(v string) bool {
	return strings.HasPrefix(v, "scene ") && strings.HasSuffix(v, " on")
}

// destino traduce el valor a tipo y número de destino de Casambi: 0 todas, 1 luminaria, 2 grupo, 4 escena.
func destino(v string) (tipo, n byte, verbo string, err error) {
	m := valor.FindStringSubmatch(v)
	if m == nil {
		return 0, 0, "", fmt.Errorf("orden no válida: %q", v)
	}
	num, t := 0, byte(0)
	for i, tt := range map[int]byte{2: 2, 3: 1, 4: 4} {
		if m[i] != "" {
			num, _ = strconv.Atoi(m[i])
			t = tt
			if num < 1 || num > 255 {
				return 0, 0, "", fmt.Errorf("número fuera de rango (1-255): %d", num)
			}
		}
	}
	return t, byte(num), m[5], nil
}

// Connect comprueba los comandos y abre el puerto.
func (Driver) Connect(_ context.Context, cfg drivers.DeviceConfig) (drivers.Conn, error) {
	if cfg.Host == "" {
		return nil, fmt.Errorf("%s requiere host", Name)
	}
	for n, v := range cfg.Commands {
		if _, _, _, err := destino(v); err != nil {
			return nil, fmt.Errorf("%s: comando %q: %w", Name, n, err)
		}
	}
	if cfg.Port == 0 {
		cfg.Port = puerto
	}
	t := time.Duration(cfg.TimeoutMS) * time.Millisecond
	if t <= 0 {
		t = 2 * time.Second
	}
	dir, err := net.ResolveUDPAddr("udp4", net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)))
	if err != nil {
		return nil, fmt.Errorf("dirección de la pasarela: %w", err)
	}
	return &conn{cfg: cfg, dir: dir, timeout: t, enchufe: tomar(cfg.Port)}, nil
}

// enchufe es el puerto UDP de este equipo, compartido. Al guardar la configuración los equipos nuevos se
// abren antes de cerrar los viejos: por eso se cuentan.
type enchufe struct {
	puerto int
	usos   int
	pc     *net.UDPConn
	fallo  error
	mu     sync.Mutex
	oyen   map[chan []byte]string // quién espera respuesta, y de qué pasarela
}

var (
	escucha    net.IP // en qué dirección; vacía, en todas
	muEnchufes sync.Mutex
	enchufes   = map[int]*enchufe{}
)

func tomar(p int) *enchufe {
	muEnchufes.Lock()
	defer muEnchufes.Unlock()
	e := enchufes[p]
	if e == nil {
		e = &enchufe{puerto: p, oyen: map[chan []byte]string{}}
		e.pc, e.fallo = net.ListenUDP("udp4", &net.UDPAddr{IP: escucha, Port: p})
		if e.fallo != nil { // ocupado por otro programa: se manda igual, aunque no se oiga
			e.pc, _ = net.ListenUDP("udp4", nil)
		}
		enchufes[p] = e
		if e.pc != nil {
			go e.escuchar(e.pc)
		}
	}
	e.usos++
	return e
}

func (e *enchufe) soltar() {
	muEnchufes.Lock()
	defer muEnchufes.Unlock()
	if e.usos--; e.usos == 0 {
		delete(enchufes, e.puerto)
		if e.pc != nil {
			_ = e.pc.Close()
		}
	}
}

func (e *enchufe) escuchar(pc *net.UDPConn) {
	b := make([]byte, 2048)
	for {
		n, de, err := pc.ReadFromUDP(b)
		if err != nil {
			return
		}
		for _, l := range strings.FieldsFunc(string(b[:n]), func(r rune) bool { return r == '\r' || r == '\n' }) {
			if d := leer(l); d != nil {
				e.mu.Lock()
				for c, host := range e.oyen {
					if host == de.IP.String() {
						select {
						case c <- d:
						default:
						}
					}
				}
				e.mu.Unlock()
			}
		}
	}
}

// leer saca la orden y sus argumentos de un mensaje que viene de Casambi (70), o nil.
func leer(l string) []byte {
	b := []byte{}
	for _, x := range strings.Split(strings.TrimSpace(l), ".") {
		n, err := strconv.ParseUint(x, 16, 8)
		if err != nil {
			break // la coletilla ACK
		}
		b = append(b, byte(n))
	}
	if len(b) < 4 || b[1] != 0x70 || len(b) < 3+int(b[2]) || b[2] == 0 {
		return nil
	}
	return b[3 : 3+int(b[2])]
}

func mensaje(datos ...byte) []byte {
	var s strings.Builder
	fmt.Fprintf(&s, "ff.72.%x", len(datos))
	for _, d := range datos {
		fmt.Fprintf(&s, ".%x", d)
	}
	return []byte(s.String() + "\r\n")
}

type conn struct {
	cfg     drivers.DeviceConfig
	dir     *net.UDPAddr
	timeout time.Duration
	enchufe *enchufe
	una     sync.Once
}

func (c *conn) Close() error {
	c.una.Do(c.enchufe.soltar)
	return nil
}

func (c *conn) mandar(datos ...byte) error {
	if c.enchufe.pc == nil {
		return fmt.Errorf("no se puede abrir la red: %w", c.enchufe.fallo)
	}
	if _, err := c.enchufe.pc.WriteToUDP(mensaje(datos...), c.dir); err != nil {
		return fmt.Errorf("enviando a la pasarela: %w", err)
	}
	return nil
}

func (c *conn) Do(_ context.Context, command string, params map[string]any) (drivers.Result, error) {
	v, ok := c.cfg.Commands[command]
	if !ok {
		return drivers.Result{}, fmt.Errorf("comando %q no configurado para el equipo %q", command, c.cfg.ID)
	}
	tipo, n, verbo, err := destino(v)
	if err != nil {
		return drivers.Result{}, err
	}
	nivel := map[string]byte{"on": 255, "off": 0}[verbo]
	if verbo == "level" {
		f, err := strconv.ParseFloat(fmt.Sprint(params["value"]), 64)
		if err != nil || f < 0 || f > 255 {
			return drivers.Result{}, fmt.Errorf("la intensidad va de 0 a 255: %v", params["value"])
		}
		nivel = byte(f + 0.5)
	}
	if tipo == 4 {
		return drivers.Result{Raw: "enviado"}, c.mandar(0x1E, n, nivel)
	}
	// Poner el nivel de un destino, sin tiempo: con el fundido que tenga en la app.
	return drivers.Result{Raw: "enviado"}, c.mandar(0x20, nivel, tipo, n)
}

// Status pregunta la hora, que contestan todas las pasarelas, y el estado de lo elegido, que solo
// contestan las redes con firmware Evolution.
func (c *conn) Status(ctx context.Context) (map[string]any, error) {
	if c.enchufe.fallo != nil {
		return map[string]any{"reachable": false, "error": fmt.Sprintf("el puerto UDP %d está ocupado en este equipo", c.cfg.Port)}, nil
	}
	oido := make(chan []byte, 256)
	c.enchufe.mu.Lock()
	c.enchufe.oyen[oido] = c.dir.IP.String()
	c.enchufe.mu.Unlock()
	defer func() {
		c.enchufe.mu.Lock()
		delete(c.enchufe.oyen, oido)
		c.enchufe.mu.Unlock()
	}()

	type clave struct{ tipo, n byte }
	falta := map[clave]bool{}
	for _, v := range c.cfg.Commands {
		if t, n, _, err := destino(v); err == nil {
			falta[clave{t, n}] = true
		}
	}
	if err := c.mandar(0x28); err != nil {
		return map[string]any{"reachable": false, "error": err.Error()}, nil
	}
	for k := range falta {
		if k.tipo == 4 {
			_ = c.mandar(0x45, k.n)
		} else {
			_ = c.mandar(0x46, k.n, k.tipo)
		}
		time.Sleep(15 * time.Millisecond) // la radio no admite ráfagas
	}
	niveles, activas := map[clave]byte{}, map[byte]bool{}
	oida := false
	limite := time.NewTimer(c.timeout)
	defer limite.Stop()
	for !oida || len(falta) > 0 {
		var d []byte
		select {
		case d = <-oido:
		case <-limite.C:
		case <-ctx.Done():
		}
		if d == nil {
			break
		}
		oida = true
		limite.Reset(seguido) // lo que no llega seguido es que esa red no lo contesta
		switch {
		case d[0] == 0x45 && len(d) >= 4:
			activas[d[1]] = d[2]&1 == 1
			delete(falta, clave{4, d[1]})
		case d[0] == 0x46 && len(d) >= 6:
			niveles[clave{d[5], d[1]}] = d[2]
			delete(falta, clave{d[5], d[1]})
		}
	}
	if !oida {
		return map[string]any{"reachable": false, "error": "la pasarela no contesta: comprueba el modo, el puerto y que envía a la dirección de este equipo"}, nil
	}
	st := map[string]any{"reachable": true}
	for nombre, v := range c.cfg.Commands {
		t, n, verbo, _ := destino(v)
		nivel, hay := niveles[clave{t, n}]
		switch {
		case t == 4:
			if a, hay := activas[n]; hay && verbo == "on" {
				st[nombre] = a
			}
		case hay && verbo == "level":
			st[nombre] = int(nivel)
		case hay && verbo == "off":
			st[nombre] = nivel == 0
		}
	}
	return st, nil
}
