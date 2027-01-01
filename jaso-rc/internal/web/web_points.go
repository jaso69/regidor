package web

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"jaso-rc/internal/config"
	"jaso-rc/internal/drivers"

	"regidor-idioma"
)

// Los equipos con elementos —los canales de una mesa, las entradas y salidas de una matriz, las
// funciones de una pantalla— se dan de alta marcando lo que se va a manejar. Del formulario llegan los
// marcados y sus nombres; los comandos los pone el driver. Los de un DSP los dice el propio equipo, así
// que viajan en el formulario (point_def_<id>).

type pointView struct {
	ID, Number, Label, Name string
	Checked                 bool
	// NoName: no es un botón con nombre propio (encender y apagar, el volumen).
	NoName bool
	// Def son los comandos de un elemento encontrado, como texto.
	Def string
}

type pointGroupView struct {
	Label  string
	Points []pointView
	Open   bool
	Count  int
	// Single: un solo elemento, sin número.
	Single bool
}

// eleccion es lo que hay puesto en la cuadrícula.
type eleccion struct {
	marcados    map[string]bool
	nombres     map[string]string
	encontrados []drivers.FoundGroup
}

// conCuadricula dice si el driver se da de alta marcando elementos.
func conCuadricula(driver string) bool {
	_, busca := drivers.As[drivers.Finder](driver)
	return busca || drivers.Points(driver) != nil
}

// pointsData prepara la cuadrícula de un driver, o nil si no tiene elementos.
func pointsData(driver string, e eleccion, aviso, fallo string) map[string]any {
	if !conCuadricula(driver) {
		return nil
	}
	vista := []pointGroupView{}
	for _, g := range e.encontrados {
		v := pointGroupView{Label: g.Label, Open: true}
		for _, p := range g.Points {
			v.Points = append(v.Points, pointView{ID: p.ID, Label: p.Label, Name: cmp.Or(e.nombres[p.ID], p.Label), Checked: e.marcados[p.ID], Def: commandsToText(p.Commands)})
		}
		if len(v.Points) > 0 {
			vista = append(vista, v)
		}
	}
	for i, g := range drivers.Points(driver) {
		v := pointGroupView{Label: g.Label, Open: i < 2, Single: g.Fixed == nil && g.From == 0 && g.To == 0}
		for _, p := range g.List() {
			v.Points = append(v.Points, pointView{ID: p.ID, Number: p.Number, Label: p.Label, Name: e.nombres[p.ID], Checked: e.marcados[p.ID],
				NoName: g.Unnamed || g.Fixed != nil && (len(p.Commands) != 1 || esNivel(driver, p))})
		}
		vista = append(vista, v)
	}
	for i := range vista {
		for _, p := range vista[i].Points {
			if p.Checked {
				vista[i].Count++
			}
		}
		vista[i].Open = vista[i].Open || vista[i].Count > 0
	}
	_, lee := drivers.As[drivers.Namer](driver)
	_, busca := drivers.As[drivers.Finder](driver)
	_, cruza := drivers.As[drivers.Crosser](driver)
	nota := ""
	if h, ok := drivers.As[drivers.Hinter](driver); ok {
		nota = h.Hint()
	}
	return map[string]any{"Groups": vista, "Note": aviso, "Error": fallo, "CanRead": lee || busca, "Finds": busca, "Matrix": cruza, "Hint": nota}
}

func esNivel(driver string, p drivers.Point) bool {
	l, ok := drivers.As[drivers.Leveler](driver)
	if !ok {
		return false
	}
	for _, v := range p.Commands {
		if _, es := l.Level(v); es {
			return true
		}
	}
	return false
}

// catalogData es lo que pinta "driver-catalog": la cuadrícula o, si el driver no tiene elementos,
// sus comandos sueltos.
func catalogData(driver string, chips []drivers.CommandSpec, e eleccion) map[string]any {
	return map[string]any{"Catalog": chips, "Points": pointsData(driver, e, "", "")}
}

// deInicio es lo que viene marcado en un equipo nuevo: el general, o encender y apagar.
func deInicio(driver string) eleccion {
	e := eleccion{marcados: map[string]bool{}}
	if g := drivers.Points(driver); len(g) > 0 && (g[0].Fixed != nil || g[0].From == 0 && g[0].To == 0) {
		e.marcados[g[0].List()[0].ID] = true
	}
	return e
}

var cruceRE = regexp.MustCompile(`^out(\d+)_in(\d+)$`)

// separarElementos dice qué elementos hay en unos comandos y devuelve los demás, que se editan como
// texto. Un comando cambiado a mano no es el del elemento: se queda en el texto.
func separarElementos(driver string, comandos, nombres map[string]string) (eleccion, map[string]string) {
	e := eleccion{marcados: map[string]bool{}, nombres: nombres}
	if !conCuadricula(driver) {
		return e, comandos
	}
	resto := map[string]string{}
	for n, v := range comandos {
		resto[n] = v
	}
	for _, g := range drivers.Points(driver) {
		for _, p := range g.List() {
			for n, v := range p.Commands {
				if comandos[n] == v {
					e.marcados[p.ID] = true
					delete(resto, n)
				}
			}
		}
	}
	if x, ok := drivers.As[drivers.Crosser](driver); ok {
		for n, v := range comandos {
			if m := cruceRE.FindStringSubmatch(n); m != nil {
				out, _ := strconv.Atoi(m[1])
				in, _ := strconv.Atoi(m[2])
				if x.Cross(in, out) == v {
					e.marcados["in"+m[2]], e.marcados["out"+m[1]] = true, true
					delete(resto, n)
				}
			}
		}
	}
	if f, ok := drivers.As[drivers.Finder](driver); ok {
		g := drivers.FoundGroup{Label: "Elegidos", Points: drivers.Found(f, comandos, nombres)}
		for _, p := range g.Points {
			e.marcados[p.ID] = true
			for n := range p.Commands {
				delete(resto, n)
			}
		}
		e.encontrados = []drivers.FoundGroup{g}
	}
	return e, resto
}

// leerElementos recoge del formulario los marcados, todos los nombres escritos y los encontrados.
func leerElementos(r *http.Request) eleccion {
	e := eleccion{marcados: map[string]bool{}, nombres: map[string]string{}}
	for _, id := range r.Form["point"] {
		e.marcados[id] = true
	}
	g := drivers.FoundGroup{Label: "Encontrados"}
	for clave := range r.Form {
		if id, ok := strings.CutPrefix(clave, "point_name_"); ok {
			if n := strings.TrimSpace(r.FormValue(clave)); n != "" {
				e.nombres[id] = n
			}
		}
		if id, ok := strings.CutPrefix(clave, "point_def_"); ok {
			g.Points = append(g.Points, drivers.Point{ID: id, Label: id, Commands: parseCommands(r.FormValue(clave))})
		}
	}
	slices.SortFunc(g.Points, func(a, b drivers.Point) int { return cmp.Compare(a.ID, b.ID) })
	if len(g.Points) > 0 {
		e.encontrados = []drivers.FoundGroup{g}
	}
	return e
}

// ponerElementos añade al equipo los comandos y los nombres de los elementos marcados.
func ponerElementos(r *http.Request, d *config.Device) error {
	if !conCuadricula(d.Driver) {
		return nil
	}
	e := leerElementos(r)
	poner := func(p drivers.Point) {
		if !e.marcados[p.ID] {
			return
		}
		for n, v := range p.Commands {
			if _, aMano := d.Commands[n]; !aMano {
				d.Commands[n] = v
			}
		}
		if n := e.nombres[p.ID]; n != "" {
			if d.Labels == nil {
				d.Labels = map[string]string{}
			}
			d.Labels[p.ID] = n
		}
	}
	cruza, esMatriz := drivers.As[drivers.Crosser](d.Driver)
	entradas, salidas := []string{}, []string{}
	for _, g := range drivers.Points(d.Driver) {
		for _, p := range g.List() {
			poner(p)
			if esMatriz && e.marcados[p.ID] && g.ID == "in" {
				entradas = append(entradas, p.Number)
			} else if esMatriz && e.marcados[p.ID] && g.ID == "out" {
				salidas = append(salidas, p.Number)
			}
		}
	}
	for _, g := range e.encontrados {
		for _, p := range g.Points {
			poner(p)
		}
	}
	if (len(entradas) == 0) != (len(salidas) == 0) {
		return fmt.Errorf("marca al menos una entrada y una salida: los botones del mando son sus combinaciones")
	}
	for _, s := range salidas {
		for _, n := range entradas {
			out, _ := strconv.Atoi(s)
			in, _ := strconv.Atoi(n)
			if c := "out" + s + "_in" + n; d.Commands[c] == "" {
				d.Commands[c] = cruza.Cross(in, out)
			}
		}
	}
	return nil
}

// maxSolos es hasta cuántos se marcan de golpe: con más, es que hay que elegir.
const maxSolos = 16

// pointNames pregunta al equipo del formulario, sin guardarlo, qué tiene y cómo se llama. Los nombres
// escritos a mano mandan. En las familias en que aún no se ha elegido nada, marca lo que ha encontrado.
func (s *Server) pointNames(w http.ResponseWriter, r *http.Request) {
	form, _, err := parseDeviceForm(r)
	if err != nil && form.Driver == "" {
		http.Error(w, idioma.Para(w, err.Error()), http.StatusBadRequest)
		return
	}
	e := leerElementos(r)
	responder := func(aviso, fallo string) {
		s.partial(w, "driver-catalog", map[string]any{"Points": pointsData(form.Driver, e, aviso, fallo)})
	}
	if form.Network.Host == "" {
		responder("", "Escribe primero la dirección (Host) del equipo.")
		return
	}
	if prev, ok := s.findConfig(form.ID); ok && form.Network.Password == "" {
		form.Network.Password = prev.Network.Password
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	cfg := drivers.DeviceConfig{
		ID: "leer", Driver: form.Driver, Host: form.Network.Host, Port: form.Network.Port, MonitorID: form.Network.MonitorID,
		Transport: form.Network.Transport, TimeoutMS: form.Network.TimeoutMS, Password: config.ExpandSecret(form.Network.Password),
	}
	n, err := s.leerDelEquipo(ctx, cfg, &e)
	switch {
	case err != nil:
		s.log.Info("leer del equipo", "host", form.Network.Host, "error", err)
		responder("", "No se ha podido leer. Comprueba que está encendido, en la misma red, y que la dirección es la suya. ("+err.Error()+")")
	case n < 0:
		responder("Conectado. Son más de "+strconv.Itoa(maxSolos)+": marca los que quieras.", "")
	case n > 0:
		responder("Conectado. Se han marcado "+strconv.Itoa(n)+": quita lo que no quieras.", "")
	default:
		responder("Conectado. No hay nada nuevo que marcar.", "")
	}
}

// leerDelEquipo completa la elección. Devuelve cuántos ha marcado, o -1 si son demasiados para
// marcarlos todos.
func (s *Server) leerDelEquipo(ctx context.Context, cfg drivers.DeviceConfig, e *eleccion) (int, error) {
	marcados, demasiados := 0, false
	if f, ok := drivers.As[drivers.Finder](cfg.Driver); ok {
		grupos, err := f.Find(ctx, cfg)
		if err != nil {
			return 0, err
		}
		vistos, habia := map[string]bool{}, false
		for _, g := range grupos {
			for _, p := range g.Points {
				vistos[p.ID] = true
				habia = habia || e.marcados[p.ID]
			}
		}
		for _, g := range grupos {
			demasiados = demasiados || !habia && len(g.Points) > maxSolos
			for _, p := range g.Points {
				if !habia && len(g.Points) <= maxSolos {
					e.marcados[p.ID] = true
					marcados++
				}
			}
		}
		// Lo que estaba elegido y el equipo ya no tiene se sigue viendo, para poder quitarlo.
		for _, g := range e.encontrados {
			faltan := drivers.FoundGroup{Label: "Elegidos que el equipo ya no tiene"}
			for _, p := range g.Points {
				if !vistos[p.ID] && e.marcados[p.ID] {
					faltan.Points = append(faltan.Points, p)
				}
			}
			grupos = append(grupos, faltan)
		}
		e.encontrados = grupos
	}
	if _, ok := drivers.As[drivers.Namer](cfg.Driver); ok {
		leidos, err := drivers.PointNames(ctx, cfg)
		if err != nil {
			return 0, err
		}
		for id, nombre := range leidos {
			if e.nombres[id] == "" && nombre != "" {
				e.nombres[id] = nombre
			}
		}
		_, cruza := drivers.As[drivers.Crosser](cfg.Driver)
		for _, g := range drivers.Points(cfg.Driver) {
			lista := g.List()
			if !g.Auto && slices.ContainsFunc(lista, func(p drivers.Point) bool { return e.marcados[p.ID] }) {
				continue
			}
			for _, p := range lista {
				// De una mesa, solo lo que tiene nombre es lo que se usa.
				if nombre, hay := leidos[p.ID]; hay && (nombre != "" || g.Auto || cruza) && !e.marcados[p.ID] {
					e.marcados[p.ID] = true
					marcados++
				}
			}
		}
	}
	if marcados == 0 && demasiados {
		return -1, nil
	}
	return marcados, nil
}
