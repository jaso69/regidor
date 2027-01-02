// Package controls dice cómo se enseña cada comando a una persona: con qué nombre, y si es un
// botón, un nivel o algo que no pinta nada en un mando (una consulta, un restablecer de fábrica).
//
// Los comandos se siguen llamando igual en la configuración y en la API (power_on): esto es solo
// presentación. Un comando que no se reconoce es un botón con su nombre algo más legible.
package controls

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"jaso-rc/internal/drivers"
)

// Los tipos de control.
const (
	Button = "button"
	Slider = "slider"
)

// Control es un comando listo para ponerlo en un mando.
type Control struct {
	Command string `json:"command"`
	Label   string `json:"label"`
	Kind    string `json:"kind"`
	// Solo en los niveles. StatusKey es la clave del estado donde el equipo dice cómo está.
	Min  float64 `json:"min,omitempty"`
	Max  float64 `json:"max,omitempty"`
	Step float64 `json:"step,omitempty"`
	// Display es "db" en los faders de una mesa. Vacío: tanto por ciento.
	Display string `json:"display,omitempty"`
	// Mute es el silencio que acompaña a un fader.
	Mute      *Mute  `json:"mute,omitempty"`
	StatusKey string `json:"statusKey,omitempty"`
	// Group es la salida de una matriz a la que lleva este botón: va con los de la misma.
	Group string `json:"group,omitempty"`
	// Release es lo que se manda al soltar (la cámara se para) y Hold, al mantener pulsado (guarda el preset).
	Release string `json:"release,omitempty"`
	Hold    string `json:"hold,omitempty"`
	// Save es lo que graba encima de un preset o de una escena en lo que no es una cámara. Borra el ajuste
	// de la sala, así que no va puesto: se activa botón a botón en el diseñador.
	Save string `json:"save,omitempty"`
	// Preset: carga algo guardado en el equipo. Debajo de ellos, el mando dice si se pueden guardar.
	Preset bool `json:"preset,omitempty"`
}

// Mute son los comandos de silenciar y volver a oír, y la clave del estado que dice si está callado.
type Mute struct {
	On        string `json:"on"`
	Off       string `json:"off"`
	StatusKey string `json:"statusKey"`
	// Light: no calla un sonido, apaga una luz.
	Light bool `json:"light,omitempty"`
}

var exactos = map[string]string{
	"on": "Encender", "power_on": "Encender",
	"off": "Apagar", "power_off": "Apagar",
	"dim": "Intensidad", "level": "Intensidad",
	"up": "Subir", "down": "Bajar", "stop": "Parar",

	"volume_set": "Volumen", "main_fader": "Volumen general",
	"level_up": "Subir volumen", "level_down": "Bajar volumen",
	"mute_on": "Silenciar", "mute_off": "Quitar silencio", "mute_toggle": "Silencio sí/no",
	"volume_mute_on": "Silenciar", "volume_mute_off": "Quitar silencio",
	"main_mute_on": "Silenciar todo", "main_mute_off": "Quitar silencio",
	"mute_av_on": "Tapar imagen y sonido", "mute_av_off": "Mostrar imagen y sonido",
	"mute_video_on": "Tapar imagen", "mute_video_off": "Mostrar imagen",
	"mute_audio_on": "Silenciar", "mute_audio_off": "Quitar silencio",
	"backlight_off": "Tapar imagen", "backlight_on": "Mostrar imagen",
	"blackout_on": "Pantalla en negro", "blackout_off": "Quitar el negro",
	"display_off": "Tapar imagen",

	"preset_recall": "Cargar preset", "scene_recall": "Cargar escena", "snapshot_load": "Cargar ajuste",
	"start_audio": "Activar audio", "factory_reset": "Restablecer de fábrica", "reset": "Reiniciar",
	"brightness": "Brillo", "freeze_on": "Congelar la imagen", "freeze_off": "Descongelar",
	"ptz_up": "Arriba", "ptz_down": "Abajo", "ptz_left": "Izquierda", "ptz_right": "Derecha", "ptz_home": "Centro",
	"zoom_in": "Zoom +", "zoom_out": "Zoom −", "ptz_speed": "Velocidad", "focus_once": "Enfocar",
	"tracking_on": "Seguir", "tracking_off": "No seguir",
	"input_ops": "OPS", "input_magicinfo": "MagicInfo", "input_mosaico": "Mosaico",
	"input_dp": "DisplayPort", "input_vga": "VGA", "input_mediaplayer": "Reproductor", "input_browser": "Navegador",
}

// numerados son las familias que llevan número. El número, si está, se añade detrás.
var numerados = []struct {
	exp      *regexp.Regexp
	etiqueta string
}{
	{regexp.MustCompile(`^input_hdmi(\d*)$`), "HDMI"},
	{regexp.MustCompile(`^input_displayport(\d*)$`), "DisplayPort"},
	{regexp.MustCompile(`^input_dvi(\d*)$`), "DVI"},
	{regexp.MustCompile(`^input_usb(\d*)$`), "USB"},
	{regexp.MustCompile(`^input_sdi(\d*)$`), "SDI"},
	{regexp.MustCompile(`^input_opt(\d*)$`), "OPT"},
	{regexp.MustCompile(`^input_rgb(\d*)$`), "VGA"},
	{regexp.MustCompile(`^input_video(\d*)$`), "Vídeo"},
	{regexp.MustCompile(`^input_digital(\d*)$`), "Digital"},
	{regexp.MustCompile(`^input_network(\d*)$`), "Red"},
	{regexp.MustCompile(`^ch(\d+)_fader$`), "Canal"},
	{regexp.MustCompile(`^ch(\d+)_mute_on$`), "Silenciar canal"},
	{regexp.MustCompile(`^ch(\d+)_mute_off$`), "Activar canal"},
	{regexp.MustCompile(`^dca(\d+)_fader$`), "DCA"},
	{regexp.MustCompile(`^mute_group(\d+)_on$`), "Silenciar grupo"},
	{regexp.MustCompile(`^mute_group(\d+)_off$`), "Activar grupo"},
	{regexp.MustCompile(`^(?:scene|escena)_?(\d+)$`), "Escena"},
	{regexp.MustCompile(`^preset_?(\d+)$`), "Preset"},
}

// Label es el nombre de un comando para una persona.
func Label(command string) string {
	if e, ok := exactos[command]; ok {
		return e
	}
	for _, n := range numerados {
		if m := n.exp.FindStringSubmatch(command); m != nil {
			return strings.TrimSpace(n.etiqueta + " " + m[1])
		}
	}
	t := []rune(strings.TrimSpace(strings.ReplaceAll(command, "_", " ")))
	if len(t) == 0 {
		return command
	}
	return strings.ToUpper(string(t[:1])) + string(t[1:])
}

// etiquetaDe afina Label según el equipo: el «mute» de un proyector PJLink también tapa la imagen.
func etiquetaDe(driver, command string) string {
	if driver == "pjlink" {
		switch command {
		case "mute_on":
			return exactos["mute_av_on"]
		case "mute_off":
			return exactos["mute_av_off"]
		}
	}
	return Label(command)
}

var internos = regexp.MustCompile(`(^|_)(query|get|info|status)(_|$)|^(keepalive|manufacturer|reset|factory_reset)$`)

// Internal indica que el comando no es para quien usa la sala: una consulta, cuya respuesta no se
// ve en un mando, o un restablecer. Ni se pone solo en un equipo ni en un mando.
func Internal(command string) bool { return internos.MatchString(command) }

// nivel dice el rango de un comando que recibe un valor, cuando se conoce con seguridad. En los
// genéricos no se sabe qué espera el equipo (LG lo quiere en hexadecimal), así que no se inventa.
func nivel(driver, command, value string) (Control, bool) {
	if driver == "dali-load" && strings.TrimSpace(value) == "level" {
		return Control{Max: 254, Step: 1, StatusKey: "level"}, true
	}
	if command == "volume_set" && strings.Contains(value, "%x") {
		return Control{Max: 100, Step: 1}, true // el volumen de LG por serie, en hexadecimal
	}
	d, ok := drivers.As[drivers.Leveler](driver)
	if !ok {
		return Control{}, false
	}
	l, ok := d.Level(strings.TrimSpace(value))
	if !ok {
		return Control{}, false
	}
	c := Control{Min: l.Min, Max: l.Max, Step: l.Step, Display: l.Display}
	if l.Reported {
		c.StatusKey = command
	}
	return c, true
}

// Of devuelve los controles de un equipo, en el orden en que se buscan: encender y apagar, las
// entradas, el sonido y la imagen, las escenas y lo demás.
//
// labels son los nombres que se han puesto a los elementos (config.Device.Labels).
func Of(driver string, commands, labels map[string]string) []Control {
	lista, deElementos := elementos(driver, commands, labels)
	primero := len(lista)
	informa, sabe := drivers.As[drivers.Reporter](driver)
	for command, value := range commands {
		if deElementos[command] || Internal(command) {
			continue
		}
		c, esNivel := nivel(driver, command, value)
		switch {
		case esNivel:
			c.Kind = Slider
		case strings.Contains(value, "%v") || strings.Contains(value, "%x") || (driver == "pjlink" && strings.Contains(value, "?")):
			// Pide un valor que un botón no da, o es una consulta con otro nombre.
			continue
		default:
			c.Kind = Button
		}
		if c.Kind == Button && sabe && informa.Reports(value) {
			c.StatusKey = command
		}
		c.Command, c.Label = command, cmp.Or(labels[command], etiquetaDe(driver, command))
		lista = append(lista, c)
	}
	resto := lista[primero:]
	slices.SortFunc(resto, func(a, b Control) int {
		return cmp.Or(cmp.Compare(puesto(a.Command), puesto(b.Command)), cmp.Compare(sinPar(a.Command), sinPar(b.Command)),
			cmp.Compare(b.Command, a.Command)) // «on» antes que «off»
	})
	return gestos(driver, lista, commands)
}

// esCamara: su driver guarda los presets al mantener pulsado, o es una dada de alta a mano, que se mueve.
func esCamara(driver string, commands map[string]string) bool {
	if slices.ContainsFunc(drivers.Points(driver), func(g drivers.PointGroup) bool { return g.HoldSaves }) {
		return true
	}
	for c := range commands {
		if strings.HasPrefix(c, "ptz_") {
			return true
		}
	}
	return false
}

var (
	numerado = regexp.MustCompile(`^(?:preset|scene|escena|snapshot)_?\d+$`)
	// Los snapshots de Q-SYS llevan el nombre que les puso quien hizo el diseño.
	cargaQSys = regexp.MustCompile(`^set "[^"]+" "load\.\d+" true$`)
)

// gestos junta con su botón lo que se manda al soltarlo o al mantenerlo. En una cámara, primero moverla.
func gestos(driver string, lista []Control, commands map[string]string) []Control {
	graba := esCamara(driver, commands)
	for i, c := range lista {
		lista[i].Preset = c.Kind == Button && (numerado.MatchString(c.Command) || commands[c.Command+"_save"] != "" || cargaQSys.MatchString(commands[c.Command]))
	}
	camara := false
	lista = slices.DeleteFunc(lista, func(c Control) bool {
		base, guarda := strings.CutSuffix(c.Command, "_save")
		return c.Command == "ptz_stop" || c.Command == "zoom_stop" || guarda && commands[base] != ""
	})
	for i, c := range lista {
		parar := ""
		switch c.Command {
		case "ptz_up", "ptz_down", "ptz_left", "ptz_right":
			parar = "ptz_stop"
		case "zoom_in", "zoom_out":
			parar = "zoom_stop"
		}
		if commands[parar] != "" {
			lista[i].Release, camara = parar, true
		}
		if commands[c.Command+"_save"] != "" {
			if graba {
				lista[i].Hold, camara = c.Command+"_save", true
			} else {
				lista[i].Save = c.Command + "_save"
			}
		}
	}
	if camara {
		orden := func(c Control) int {
			return slices.IndexFunc([]string{"ptz_up", "ptz_left", "ptz_home", "ptz_right", "ptz_down", "zoom_", "preset_", "ptz_speed", "focus_", "tracking_", ""},
				func(p string) bool { return strings.HasPrefix(c.Command, p) })
		}
		slices.SortStableFunc(lista, func(a, b Control) int { return cmp.Compare(orden(a), orden(b)) })
	}
	return lista
}

// elementos son los controles de los canales, buses… elegidos, en el orden de la mesa. Un fader y su
// silencio son un solo control. Devuelve también los comandos que ya están en ellos.
func elementos(driver string, commands, labels map[string]string) ([]Control, map[string]bool) {
	lista, usados := []Control{}, map[string]bool{}
	informa, sabe := drivers.As[drivers.Reporter](driver)
	if _, ok := drivers.As[drivers.Crosser](driver); ok {
		lista = cruces(commands, labels, usados)
	}
	for _, g := range append(drivers.Points(driver), encontrados(driver, commands, labels)) {
		if g.Fixed != nil && g.ID != encontradosID {
			continue // no son muchos iguales: van con su nombre y en su orden
		}
		for _, p := range g.List() {
			nombre := cmp.Or(labels[p.ID], p.Label)
			grupo := ""
			if g.ID == "blank" { // va con los botones de su salida
				grupo = cmp.Or(labels["out"+p.Number], "Salida "+p.Number)
			}
			puestos := []string{}
			for c := range p.Commands {
				if _, ok := commands[c]; ok {
					puestos = append(puestos, c)
				}
			}
			slices.SortFunc(puestos, func(a, b string) int { return cmp.Compare(b, a) })
			fader, on, off := p.ID+"_fader", p.ID+"_mute_on", p.ID+"_mute_off"
			if c, ok := nivel(driver, fader, commands[fader]); ok {
				c.Command, c.Label, c.Kind = fader, nombre, Slider
				usados[fader] = true
				if commands[on] != "" && commands[off] != "" {
					c.Mute = &Mute{On: on, Off: off, StatusKey: p.ID + "_mute"}
					usados[on], usados[off] = true, true
				} else if si, no := p.ID+"_on", p.ID+"_off"; commands[si] != "" && commands[no] != "" {
					c.Mute = &Mute{On: no, Off: si, StatusKey: no, Light: true}
					usados[si], usados[no] = true, true
				}
				lista = append(lista, c)
			}
			for _, c := range puestos {
				if usados[c] || strings.Contains(commands[c], "%v") {
					continue
				}
				etiqueta := nombre
				switch {
				case grupo != "" && strings.HasSuffix(c, "_on"):
					etiqueta = "Tapar imagen"
				case grupo != "":
					etiqueta = "Mostrar imagen"
				case strings.HasSuffix(c, "_on"):
					etiqueta = "Silenciar " + minuscula(nombre, labels[p.ID] == "")
				case strings.HasSuffix(c, "_off"):
					etiqueta = "Activar " + minuscula(nombre, labels[p.ID] == "")
				}
				usados[c] = true
				b := Control{Command: c, Label: etiqueta, Kind: Button, Group: grupo}
				if sabe && informa.Reports(commands[c]) {
					b.StatusKey = c
				}
				lista = append(lista, b)
			}
		}
	}
	return lista, usados
}

const encontradosID = "encontrados"

// encontrados rehace, desde los comandos, los elementos que dijo un DSP al darlo de alta.
func encontrados(driver string, commands, labels map[string]string) drivers.PointGroup {
	g := drivers.PointGroup{ID: encontradosID, Fixed: []drivers.Point{}}
	d, ok := drivers.As[drivers.Finder](driver)
	if !ok {
		return g
	}
	g.Fixed = drivers.Found(d, commands, labels)
	return g
}

var cruce = regexp.MustCompile(`^out(\d+)_in(\d+)$`)

// cruces son los botones de una matriz: por cada salida, sus entradas.
func cruces(commands, labels map[string]string, usados map[string]bool) []Control {
	lista := []Control{}
	for c := range commands {
		if m := cruce.FindStringSubmatch(c); m != nil {
			usados[c] = true
			lista = append(lista, Control{Command: c, Kind: Button, StatusKey: c,
				Label: cmp.Or(labels["in"+m[2]], "Entrada "+m[2]), Group: cmp.Or(labels["out"+m[1]], "Salida "+m[1])})
		}
	}
	numero := func(c Control) (n [2]int) {
		m := cruce.FindStringSubmatch(c.Command)
		n[0], _ = strconv.Atoi(m[1])
		n[1], _ = strconv.Atoi(m[2])
		return n
	}
	slices.SortFunc(lista, func(a, b Control) int {
		x, y := numero(a), numero(b)
		return cmp.Or(cmp.Compare(x[0], y[0]), cmp.Compare(x[1], y[1]))
	})
	return lista
}

// minuscula para seguir una frase: «Silenciar canal 5», pero «Silenciar DCA 1».
func minuscula(s string, si bool) string {
	if !si || len(s) < 2 || s[1] < 'a' {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

func puesto(c string) int {
	switch {
	case c == "on" || c == "power_on":
		return 0
	case c == "off" || c == "power_off":
		return 1
	case c == "up":
		return 2
	case c == "stop":
		return 3
	case c == "down":
		return 4
	case strings.HasPrefix(c, "input_"):
		return 5
	case strings.HasPrefix(c, "main_"), strings.HasPrefix(c, "volume_"), strings.HasPrefix(c, "level"), strings.HasPrefix(c, "mute_"), c == "dim":
		return 6
	case strings.HasPrefix(c, "backlight_"), strings.HasPrefix(c, "blackout_"), strings.HasPrefix(c, "freeze_"), c == "brightness":
		return 7
	case strings.HasPrefix(c, "scene"), strings.HasPrefix(c, "escena"), strings.HasPrefix(c, "preset"):
		return 8
	}
	return 9
}

// sinPar quita el on/off del final, para que cada pareja salga junta.
func sinPar(c string) string {
	return strings.TrimSuffix(strings.TrimSuffix(c, "_on"), "_off")
}
