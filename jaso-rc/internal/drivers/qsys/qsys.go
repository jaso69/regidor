// Package qsys controla un Core Q-SYS por QRC: JSON-RPC sobre TCP (1710), cada mensaje acabado en un
// byte cero.
//
// Los componentes los nombra quien hace el diseño de cada sala, y el Core dice cuáles son si tienen
// permitido el acceso externo. Valores de los comandos:
//
//	fader "Sala" "gain" -100 20      una ganancia, con su mínimo y su máximo
//	mute "Sala" "mute" on            silenciar (off: volver a oír)
//	set "Escenas" "load.1" true      cualquier control de un componente
//	{"method":…}                     JSON-RPC tal cual
package qsys

import (
	"bufio"
	"context"
	"encoding/json"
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

// Name es el nombre del driver.
const Name = "qsys-core"

func init() { drivers.Register(Name, Driver{}) }

// Driver crea conexiones a un Core.
type Driver struct{}

// Hint dice qué hay que tocar en el diseño.
func (Driver) Hint() string {
	return "En Q-SYS Designer, cada componente que se vaya a manejar tiene que tener «Script Access» en «External» o «All». Si el Core pide usuario, la contraseña se escribe usuario:PIN."
}

var (
	fader = regexp.MustCompile(`^fader "([^"]+)" "([^"]+)" (-?[\d.]+) (-?[\d.]+)$`)
	mute  = regexp.MustCompile(`^mute "([^"]+)" "([^"]+)" (on|off)$`)
	fijo  = regexp.MustCompile(`^set "([^"]+)" "([^"]+)" (.+)$`)
	carga = regexp.MustCompile(`^load\.(\d+)$`)
)

// Level: los faders.
func (Driver) Level(v string) (drivers.Level, bool) {
	return drivers.Level{Max: 1, Step: 0.005, Display: "db", Reported: true}, fader.MatchString(v)
}

// Owns reconoce los comandos de Find.
func (Driver) Owns(v string) bool {
	return fader.MatchString(v) || mute.MatchString(v) || fijo.MatchString(v)
}

// Connect prepara la sesión.
func (Driver) Connect(_ context.Context, cfg drivers.DeviceConfig) (drivers.Conn, error) {
	return abrir(cfg)
}

func abrir(cfg drivers.DeviceConfig) (*conn, error) {
	if cfg.Host == "" {
		return nil, fmt.Errorf("%s requiere host", Name)
	}
	if cfg.Port == 0 {
		cfg.Port = 1710
	}
	c := &conn{cfg: cfg}
	c.pers = drivers.NewPersistent("tcp", net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)), time.Duration(cfg.TimeoutMS)*time.Millisecond)
	c.pers.Hello = func(nc net.Conn, br *bufio.Reader) error {
		if cfg.Password == "" {
			return nil
		}
		usuario, clave, hay := strings.Cut(cfg.Password, ":")
		if !hay {
			return fmt.Errorf("la contraseña del Core se escribe como usuario:PIN")
		}
		_, err := c.llamar(nc, br, "Logon", map[string]string{"User": usuario, "Password": clave})
		return err
	}
	return c, nil
}

type control struct {
	Component string
	Name      string
	Type      string
	Value     any
	ValueMin  *float64
	ValueMax  *float64
}

// Find busca en el diseño las ganancias con su silencio y las escenas guardadas.
func (Driver) Find(ctx context.Context, cfg drivers.DeviceConfig) ([]drivers.FoundGroup, error) {
	c, err := abrir(cfg)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	var partes []struct{ Name string }
	if err := c.pedir(ctx, "Component.GetComponents", "regidor", &partes); err != nil {
		return nil, err
	}
	niveles, escenas := drivers.FoundGroup{Label: "Niveles del diseño"}, drivers.FoundGroup{Label: "Escenas (snapshots)"}
	for _, parte := range partes {
		if strings.Contains(parte.Name, `"`) {
			continue
		}
		var r struct{ Controls []control }
		if err := c.pedir(ctx, "Component.GetControls", map[string]string{"Name": parte.Name}, &r); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		id := drivers.Slug(parte.Name)
		p := drivers.Point{ID: id, Label: parte.Name, Commands: map[string]string{}}
		for _, k := range r.Controls {
			switch {
			case k.Name == "gain":
				lo, hi := -100.0, 20.0
				if k.ValueMin != nil && k.ValueMax != nil {
					lo, hi = *k.ValueMin, *k.ValueMax
				}
				p.Commands[id+"_fader"] = fmt.Sprintf(`fader "%s" "gain" %g %g`, parte.Name, lo, hi)
			case k.Name == "mute":
				p.Commands[id+"_mute_on"] = fmt.Sprintf(`mute "%s" "mute" on`, parte.Name)
				p.Commands[id+"_mute_off"] = fmt.Sprintf(`mute "%s" "mute" off`, parte.Name)
			case carga.MatchString(k.Name):
				n := carga.FindStringSubmatch(k.Name)[1]
				eid := id + "_" + n
				escena := drivers.Input(eid, parte.Name+" "+n, fmt.Sprintf(`set "%s" "%s" true`, parte.Name, k.Name))
				if slices.ContainsFunc(r.Controls, func(o control) bool { return o.Name == "save."+n }) {
					escena.Commands[eid+"_save"] = fmt.Sprintf(`set "%s" "save.%s" true`, parte.Name, n)
				}
				escenas.Points = append(escenas.Points, escena)
			}
		}
		if len(p.Commands) > 0 {
			niveles.Points = append(niveles.Points, p)
		}
	}
	return []drivers.FoundGroup{niveles, escenas}, nil
}

type conn struct {
	cfg  drivers.DeviceConfig
	pers *drivers.Persistent
	id   int
}

func (c *conn) Close() error { return c.pers.Close() }

// rechazo es un error que da el Core, no la red.
type rechazo struct{ motivo string }

func (r rechazo) Error() string { return "el Core lo rechaza: " + r.motivo }

// llamar manda una petición y espera la suya: el Core intercala avisos de estado.
func (c *conn) llamar(nc net.Conn, br *bufio.Reader, metodo string, params any) (json.RawMessage, error) {
	c.id++
	b, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": metodo, "params": params, "id": c.id})
	if err != nil {
		return nil, err
	}
	_ = nc.SetDeadline(time.Now().Add(c.pers.Timeout()))
	if _, err := nc.Write(append(b, 0)); err != nil {
		return nil, fmt.Errorf("enviando: %w", err)
	}
	for {
		l, err := br.ReadBytes(0)
		if err != nil {
			return nil, fmt.Errorf("sin respuesta: %w", err)
		}
		var r struct {
			ID     *int
			Result json.RawMessage
			Error  *struct{ Message string }
		}
		if json.Unmarshal(l[:len(l)-1], &r) != nil || r.ID == nil || *r.ID != c.id {
			continue
		}
		if r.Error != nil {
			return nil, rechazo{r.Error.Message}
		}
		return r.Result, nil
	}
}

func (c *conn) pedir(ctx context.Context, metodo string, params, out any) error {
	var r json.RawMessage
	var no error
	err := c.pers.Exchange(ctx, func(nc net.Conn, br *bufio.Reader) error {
		var err error
		r, err = c.llamar(nc, br, metodo, params)
		if _, es := err.(rechazo); es {
			no, err = err, nil // la conexión está bien: no hay que repetirlo
		}
		return err
	})
	if err != nil {
		return err
	}
	if no != nil {
		return no
	}
	if out != nil {
		return json.Unmarshal(r, out)
	}
	return nil
}

func (c *conn) poner(ctx context.Context, parte, nombre string, valor any) error {
	return c.pedir(ctx, "Component.Set", map[string]any{"Name": parte, "Controls": []map[string]any{{"Name": nombre, "Value": valor}}}, nil)
}

func (c *conn) Do(ctx context.Context, command string, params map[string]any) (drivers.Result, error) {
	v, ok := c.cfg.Commands[command]
	if !ok {
		return drivers.Result{}, fmt.Errorf("comando %q no configurado para el equipo %q", command, c.cfg.ID)
	}
	bien := drivers.Result{Raw: "OK"}
	if m := fader.FindStringSubmatch(v); m != nil {
		f, err := strconv.ParseFloat(fmt.Sprint(params["value"]), 64)
		if err != nil || f < 0 || f > 1 {
			return drivers.Result{}, fmt.Errorf("el nivel va de 0 a 1: %v", params["value"])
		}
		lo, _ := strconv.ParseFloat(m[3], 64)
		hi, _ := strconv.ParseFloat(m[4], 64)
		return bien, c.poner(ctx, m[1], m[2], math.Round(100*math.Max(lo, math.Min(hi, drivers.FaderToDB(f))))/100)
	}
	if m := mute.FindStringSubmatch(v); m != nil {
		return bien, c.poner(ctx, m[1], m[2], m[3] == "on")
	}
	if m := fijo.FindStringSubmatch(v); m != nil {
		var valor any = m[3]
		_ = json.Unmarshal([]byte(m[3]), &valor)
		return bien, c.poner(ctx, m[1], m[2], valor)
	}
	texto, err := drivers.RenderPayload(v, params)
	if err != nil {
		return drivers.Result{}, err
	}
	var p struct {
		Method string
		Params json.RawMessage
	}
	if err := json.Unmarshal([]byte(strings.TrimRight(texto, "\x00")), &p); err != nil || p.Method == "" {
		return drivers.Result{}, fmt.Errorf("orden de Q-SYS no válida: %q", v)
	}
	var r json.RawMessage
	err = c.pedir(ctx, p.Method, p.Params, &r)
	return drivers.Result{Raw: string(r)}, err
}

// Status lee la posición y el silencio de lo elegido, componente a componente.
func (c *conn) Status(ctx context.Context) (map[string]any, error) {
	var core struct{ State, DesignName string }
	if err := c.pedir(ctx, "StatusGet", 0, &core); err != nil {
		return map[string]any{"reachable": false, "error": err.Error()}, nil
	}
	st := map[string]any{"reachable": true, "design": core.DesignName}
	type clave struct{ parte, nombre string }
	leer := map[clave]string{}
	partes := map[string][]map[string]string{}
	for n, v := range c.cfg.Commands {
		m := fader.FindStringSubmatch(v)
		if m == nil {
			if m = mute.FindStringSubmatch(v); m == nil || m[3] != "on" {
				continue
			}
			n = strings.TrimSuffix(n, "_on")
		}
		leer[clave{m[1], m[2]}] = n
		partes[m[1]] = append(partes[m[1]], map[string]string{"Name": m[2]})
	}
	for parte, controles := range partes {
		slices.SortFunc(controles, func(a, b map[string]string) int { return strings.Compare(a["Name"], b["Name"]) })
		var r struct{ Controls []control }
		if err := c.pedir(ctx, "Component.Get", map[string]any{"Name": parte, "Controls": controles}, &r); err != nil {
			continue
		}
		for _, k := range r.Controls {
			switch x := k.Value.(type) {
			case float64:
				st[leer[clave{parte, k.Name}]] = drivers.DBToFader(x)
			case bool:
				st[leer[clave{parte, k.Name}]] = x
			}
		}
	}
	return st, nil
}
