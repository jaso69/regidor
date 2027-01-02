// Package tesira controla DSP Biamp Tesira por TTP sobre Telnet (23).
//
// Los bloques los nombra quien hace el proyecto de cada sala, así que se preguntan al equipo. Valores:
//
//	fader "Level1" 1 -100 12    el nivel del canal 1, con el mínimo y el máximo del bloque
//	mute "Level1" 1 on          silenciar (off: volver a oír)
//	preset 1001                 cargar un preset
//	save 1001                   grabarlo con lo que hay ahora
//	cualquier otra cosa         se manda tal cual, en TTP
package tesira

import (
	"bufio"
	"context"
	"fmt"
	"math"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"jaso-rc/internal/drivers"
)

// Name es el nombre del driver.
const Name = "biamp-tesira"

func init() { drivers.Register(Name, Driver{}) }

// Driver crea conexiones a Tesira.
type Driver struct{}

// Hint dice qué hay que activar.
func (Driver) Hint() string {
	return "En el Tesira tiene que estar activado Telnet (Biamp lo trae desactivado en algunas versiones)."
}

// Points son los presets, que no dicen su nombre. Lo demás lo encuentra Find.
func (Driver) Points() []drivers.PointGroup {
	return []drivers.PointGroup{{ID: "preset_", Label: "Presets", Item: "Preset", From: 1001, To: 1016, Commands: []drivers.CommandSpec{{Name: "preset_{n}", Value: "preset {n}"}, {Name: "preset_{n}_save", Value: "save {n}"}}}}
}

var (
	fader  = regexp.MustCompile(`^fader "([^"]+)" (\d+) (-?[\d.]+) (-?[\d.]+)$`)
	mute   = regexp.MustCompile(`^mute "([^"]+)" (\d+) (on|off)$`)
	preset = regexp.MustCompile(`^(preset|save) (\d+)$`)
)

// Level: los faders.
func (Driver) Level(v string) (drivers.Level, bool) {
	return drivers.Level{Max: 1, Step: 0.005, Display: "db", Reported: true}, fader.MatchString(v)
}

// Owns reconoce los comandos de Find.
func (Driver) Owns(v string) bool { return fader.MatchString(v) || mute.MatchString(v) }

// Reports: nada más que los faders.
func (Driver) Reports(string) bool { return false }

// Connect prepara la sesión.
func (Driver) Connect(_ context.Context, cfg drivers.DeviceConfig) (drivers.Conn, error) {
	return abrir(cfg)
}

func abrir(cfg drivers.DeviceConfig) (*conn, error) {
	if cfg.Host == "" {
		return nil, fmt.Errorf("%s requiere host", Name)
	}
	if cfg.Port == 0 {
		cfg.Port = 23
	}
	c := &conn{cfg: cfg}
	c.pers = drivers.NewPersistent("tcp", net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)), time.Duration(cfg.TimeoutMS)*time.Millisecond)
	c.pers.Hello = c.saludo
	return c, nil
}

// Find pregunta los bloques del proyecto y se queda con los que tienen nivel o silencio por canal.
func (Driver) Find(ctx context.Context, cfg drivers.DeviceConfig) ([]drivers.FoundGroup, error) {
	c, err := abrir(cfg)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	r, err := c.pedir(ctx, "SESSION get aliases")
	if err != nil {
		return nil, err
	}
	g := drivers.FoundGroup{Label: "Niveles y silencios del proyecto"}
	for _, bloque := range entreComillas(r) {
		if bloque == "DEVICE" || strings.ContainsAny(bloque, "\r\n") {
			continue
		}
		q := `"` + bloque + `"`
		canales := 1
		if n, err := c.pedir(ctx, q+" get numChannels"); err == nil {
			canales, _ = strconv.Atoi(n)
		} else if ctx.Err() != nil {
			return nil, ctx.Err()
		} else {
			continue // un medidor, una entrada… no tiene canales que subir y bajar
		}
		for n := 1; n <= min(canales, 32); n++ {
			id := fmt.Sprintf("%s_%d", drivers.Slug(bloque), n)
			p := drivers.Point{ID: id, Label: bloque, Commands: map[string]string{}}
			if canales > 1 {
				p.Label = fmt.Sprintf("%s %d", bloque, n)
			}
			if t, err := c.pedir(ctx, fmt.Sprintf("%s get label %d", q, n)); err == nil && strings.Trim(t, `" `) != "" {
				p.Label = strings.Trim(t, `" `)
			}
			if _, err := c.numero(ctx, fmt.Sprintf("%s get level %d", q, n)); err == nil {
				lo, e1 := c.numero(ctx, fmt.Sprintf("%s get minLevel %d", q, n))
				hi, e2 := c.numero(ctx, fmt.Sprintf("%s get maxLevel %d", q, n))
				if e1 != nil || e2 != nil {
					lo, hi = -100, 12
				}
				p.Commands[id+"_fader"] = fmt.Sprintf("fader %s %d %g %g", q, n, lo, hi)
			}
			if m, err := c.pedir(ctx, fmt.Sprintf("%s get mute %d", q, n)); err == nil && (m == "true" || m == "false") {
				p.Commands[id+"_mute_on"] = fmt.Sprintf("mute %s %d on", q, n)
				p.Commands[id+"_mute_off"] = fmt.Sprintf("mute %s %d off", q, n)
			}
			if len(p.Commands) == 0 {
				break
			}
			g.Points = append(g.Points, p)
		}
	}
	return []drivers.FoundGroup{g}, nil
}

func entreComillas(s string) (l []string) {
	for i, t := range strings.Split(s, `"`) {
		if i%2 == 1 {
			l = append(l, t)
		}
	}
	return l
}

type conn struct {
	cfg  drivers.DeviceConfig
	pers *drivers.Persistent
}

func (c *conn) Close() error { return c.pers.Close() }

// saludo contesta a la negociación Telnet —que no a todo— y espera la bienvenida.
func (c *conn) saludo(nc net.Conn, br *bufio.Reader) error {
	espera := 1500 * time.Millisecond
	for i := 0; i < 4096; i++ {
		_ = nc.SetReadDeadline(time.Now().Add(espera))
		b, err := br.ReadByte()
		if err != nil {
			break
		}
		espera = 400 * time.Millisecond
		if b != 0xFF {
			continue
		}
		orden, err := br.ReadByte()
		if err != nil {
			break
		}
		if orden < 0xFB || orden == 0xFF {
			continue
		}
		opcion, err := br.ReadByte()
		if err != nil {
			break
		}
		// WILL → DONT, DO → WONT; a WONT y DONT no se contesta.
		if r := map[byte]byte{0xFB: 0xFE, 0xFD: 0xFC}[orden]; r != 0 {
			if _, err := nc.Write([]byte{0xFF, r, opcion}); err != nil {
				return err
			}
		}
	}
	// Las respuestas, sin adornos.
	_ = nc.SetDeadline(time.Now().Add(c.pers.Timeout()))
	if _, err := nc.Write([]byte("SESSION set verbose false\n")); err != nil {
		return err
	}
	_, err := respuesta(br)
	return err
}

// respuesta espera la línea +OK o -ERR: antes puede venir el eco de la orden.
func respuesta(br *bufio.Reader) (string, error) {
	for {
		l, err := br.ReadString('\n')
		if err != nil {
			return "", fmt.Errorf("sin respuesta: %w", err)
		}
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "+OK") || strings.HasPrefix(l, "-") {
			return l, nil
		}
	}
}

func (c *conn) pedir(ctx context.Context, orden string) (string, error) {
	r := ""
	err := c.pers.Exchange(ctx, func(nc net.Conn, br *bufio.Reader) error {
		_, _ = br.Discard(br.Buffered())
		_ = nc.SetDeadline(time.Now().Add(c.pers.Timeout()))
		if _, err := nc.Write([]byte(strings.TrimRight(orden, "\r\n") + "\n")); err != nil {
			return fmt.Errorf("enviando: %w", err)
		}
		var err error
		r, err = respuesta(br)
		return err
	})
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(r, "+OK") {
		return r, fmt.Errorf("el Tesira lo rechaza: %s", r)
	}
	r = strings.TrimSpace(strings.TrimPrefix(r, "+OK"))
	// Por si no ha hecho caso a lo de sin adornos.
	return strings.TrimPrefix(strings.TrimPrefix(r, `"value":`), `"list":`), nil
}

func (c *conn) numero(ctx context.Context, orden string) (float64, error) {
	r, err := c.pedir(ctx, orden)
	if err != nil {
		return 0, err
	}
	return strconv.ParseFloat(r, 64)
}

func (c *conn) Do(ctx context.Context, command string, params map[string]any) (drivers.Result, error) {
	v, ok := c.cfg.Commands[command]
	if !ok {
		return drivers.Result{}, fmt.Errorf("comando %q no configurado para el equipo %q", command, c.cfg.ID)
	}
	orden := ""
	if m := fader.FindStringSubmatch(v); m != nil {
		f, err := strconv.ParseFloat(fmt.Sprint(params["value"]), 64)
		if err != nil || f < 0 || f > 1 {
			return drivers.Result{}, fmt.Errorf("el nivel va de 0 a 1: %v", params["value"])
		}
		lo, _ := strconv.ParseFloat(m[3], 64)
		hi, _ := strconv.ParseFloat(m[4], 64)
		orden = fmt.Sprintf(`"%s" set level %s %.2f`, m[1], m[2], math.Max(lo, math.Min(hi, drivers.FaderToDB(f))))
	} else if m := mute.FindStringSubmatch(v); m != nil {
		orden = fmt.Sprintf(`"%s" set mute %s %t`, m[1], m[2], m[3] == "on")
	} else if m := preset.FindStringSubmatch(v); m != nil {
		orden = "DEVICE recallPreset " + m[2]
		if m[1] == "save" {
			orden = "DEVICE savePreset " + m[2]
		}
	} else {
		var err error
		if orden, err = drivers.RenderPayload(v, params); err != nil {
			return drivers.Result{}, err
		}
	}
	r, err := c.pedir(ctx, orden)
	return drivers.Result{Raw: r}, err
}

// Status lee la posición y el silencio de lo elegido.
func (c *conn) Status(ctx context.Context) (map[string]any, error) {
	if _, err := c.pedir(ctx, "SESSION get verbose"); err != nil {
		return map[string]any{"reachable": false, "error": err.Error()}, nil
	}
	st := map[string]any{"reachable": true}
	for n, v := range c.cfg.Commands {
		if m := fader.FindStringSubmatch(v); m != nil {
			if db, err := c.numero(ctx, fmt.Sprintf(`"%s" get level %s`, m[1], m[2])); err == nil {
				lo, _ := strconv.ParseFloat(m[3], 64)
				if db <= lo {
					db = -100
				}
				st[n] = drivers.DBToFader(db)
			}
		} else if m := mute.FindStringSubmatch(v); m != nil && m[3] == "on" {
			if r, err := c.pedir(ctx, fmt.Sprintf(`"%s" get mute %s`, m[1], m[2])); err == nil {
				st[strings.TrimSuffix(n, "_on")] = r == "true"
			}
		}
	}
	return st, nil
}
