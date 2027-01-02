package drivers

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Un equipo no se describe con una lista de comandos de su protocolo: se dice qué elementos tiene
// (los canales de una mesa, las entradas de un proyector, los grupos de luces), y al darlo de alta
// se eligen los que se van a manejar y se les pone nombre.

// PointGroup es una familia de elementos. O bien son iguales y van numerados de From a To (con los
// dos a cero es uno solo, sin número: el máster), o bien están en Fixed.
type PointGroup struct {
	ID    string // prefijo del id de cada elemento: "ch" → ch1, ch2…
	Label string // la familia: "Canales"
	Item  string // un elemento: "Canal"
	From  int
	To    int
	// Commands son los de cada elemento. En Name y Value, {n}, {nn} y {nnn} son su número.
	Commands []CommandSpec
	// NameQuery es lo que hay que preguntar al equipo para saber cómo se llama. Vacío: no lo dice.
	NameQuery string
	Fixed     []Point
	// Auto marca los que el equipo dice que tiene al leerlos, aunque ya haya otros elegidos.
	Auto bool
	// HoldSaves: mantener pulsado el botón lo graba sin tener que activarlo (los presets de una cámara).
	HoldSaves bool
	// Unnamed: no llevan nombre propio.
	Unnamed bool
}

// Point es un elemento concreto. Si es un solo comando, su ID es el nombre del comando.
type Point struct {
	ID       string
	Number   string // vacío si no va numerado
	Label    string // "Canal 5"
	Commands map[string]string
	Query    string
}

// Func es un elemento de los que no se numeran: su nombre y sus comandos, por parejas nombre-valor.
func Func(id, label string, commands ...string) Point {
	p := Point{ID: id, Label: label, Commands: map[string]string{}}
	for i := 0; i+1 < len(commands); i += 2 {
		p.Commands[commands[i]] = commands[i+1]
	}
	return p
}

// Input es una entrada: un solo comando.
func Input(id, label, value string) Point { return Func(id, label, id, value) }

// Pointer lo implementan los drivers con elementos conocidos de antemano.
type Pointer interface{ Points() []PointGroup }

// Namer pregunta al equipo qué elementos tiene y cómo se llaman, por id. Uno que existe pero no
// tiene nombre viene vacío.
type Namer interface {
	PointNames(ctx context.Context, cfg DeviceConfig) (map[string]string, error)
}

// FoundGroup es una familia de elementos encontrados en el equipo.
type FoundGroup struct {
	Label  string
	Points []Point
}

// Finder lo implementan los equipos cuyos elementos los decide el proyecto de cada sala (un DSP):
// hay que preguntárselos. Sus comandos se llaman <id>_fader, <id>_mute_on y <id>_mute_off.
type Finder interface {
	Find(ctx context.Context, cfg DeviceConfig) ([]FoundGroup, error)
	// Owns dice si un comando lo ha puesto Find, para no enseñarlo como texto.
	Owns(value string) bool
}

// Crosser lo implementan las matrices: se eligen entradas ("in3") y salidas ("out1"), y los comandos
// son sus cruces, que se llaman out1_in3.
type Crosser interface {
	Cross(in, out int) string
}

// Level es el recorrido de un comando que recibe un valor.
type Level struct {
	Min, Max, Step float64
	Display        string // "db", o vacío: tanto por ciento
	Reported       bool   // el estado dice en qué posición está, con el nombre del comando
}

// Leveler dice qué comandos de un driver son un nivel.
type Leveler interface {
	Level(value string) (Level, bool)
}

// Reporter dice qué botones salen en el estado, con el nombre del comando: verdadero si es lo que
// está puesto (la entrada activa).
type Reporter interface{ Reports(value string) bool }

// Hinter da la nota que hace falta para que el equipo se deje controlar.
type Hinter interface{ Hint() string }

// Slug hace de un nombre cualquiera el principio de un comando: «Sala Norte» → sala_norte.
func Slug(s string) string {
	var b strings.Builder
	for _, c := range strings.ToLower(s) {
		switch {
		case c >= 'a' && c <= 'z' || c >= '0' && c <= '9':
			b.WriteRune(c)
		case strings.ContainsRune("áàäâ", c):
			b.WriteByte('a')
		case strings.ContainsRune("éèëê", c):
			b.WriteByte('e')
		case strings.ContainsRune("íìïî", c):
			b.WriteByte('i')
		case strings.ContainsRune("óòöô", c):
			b.WriteByte('o')
		case strings.ContainsRune("úùüû", c):
			b.WriteByte('u')
		case c == 'ñ':
			b.WriteByte('n')
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

// As devuelve el driver visto como T, si lo es.
func As[T any](driver string) (T, bool) {
	var nada T
	d, err := Get(driver)
	if err != nil {
		return nada, false
	}
	t, ok := d.(T)
	return t, ok
}

// Points devuelve las familias de elementos de un driver, o nil.
func Points(driver string) []PointGroup {
	if p, ok := As[Pointer](driver); ok {
		return p.Points()
	}
	return nil
}

// PointNames pregunta los nombres a un equipo que puede no estar dado de alta todavía.
func PointNames(ctx context.Context, cfg DeviceConfig) (map[string]string, error) {
	if n, ok := As[Namer](cfg.Driver); ok {
		return n.PointNames(ctx, cfg)
	}
	return nil, fmt.Errorf("el driver %q no sabe leer nombres", cfg.Driver)
}

// Active añade al estado qué comandos, de los que el equipo sabe decirlo, coinciden con cómo está.
func Active(status map[string]any, commands map[string]string, is func(value string) (known, on bool)) {
	for name, value := range commands {
		if known, on := is(value); known {
			status[name] = on
		}
	}
}

// List enumera los elementos de la familia.
func (g PointGroup) List() []Point {
	if g.Fixed != nil {
		return g.Fixed
	}
	unico := g.From == 0 && g.To == 0
	lista := make([]Point, 0, g.To-g.From+1)
	for n := g.From; n <= g.To; n++ {
		p := Point{ID: g.ID, Label: g.Item, Commands: make(map[string]string, len(g.Commands))}
		if !unico {
			p.Number = strconv.Itoa(n)
			p.ID += p.Number
			p.Label += " " + p.Number
		}
		r := strings.NewReplacer("{n}", strconv.Itoa(n), "{nn}", fmt.Sprintf("%02d", n), "{nnn}", fmt.Sprintf("%03d", n))
		for _, c := range g.Commands {
			p.Commands[r.Replace(c.Name)] = r.Replace(c.Value)
		}
		p.Query = r.Replace(g.NameQuery)
		lista = append(lista, p)
	}
	return lista
}

// Found rehace los elementos que encontró Find a partir de los comandos guardados.
func Found(f Finder, commands, labels map[string]string) []Point {
	por := map[string]*Point{}
	ids := []string{}
	for n, v := range commands {
		if !f.Owns(v) {
			continue
		}
		id := n
		for _, fin := range []string{"_fader", "_mute_on", "_mute_off"} {
			id = strings.TrimSuffix(id, fin)
		}
		// Grabar una escena va con cargarla.
		if base, graba := strings.CutSuffix(n, "_save"); graba && commands[base] != "" {
			id = base
		}
		if por[id] == nil {
			etiqueta := labels[id]
			if etiqueta == "" {
				etiqueta = id
			}
			por[id] = &Point{ID: id, Label: etiqueta, Commands: map[string]string{}}
			ids = append(ids, id)
		}
		por[id].Commands[n] = v
	}
	slices.Sort(ids)
	lista := make([]Point, 0, len(ids))
	for _, id := range ids {
		lista = append(lista, *por[id])
	}
	return lista
}
