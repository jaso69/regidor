// Package layout es el documento de panel: tipos, validación y los helpers que la
// autorización usa para saber qué equipos y comandos toca un layout.
//
// Espejo de `packages/shared/src/layout.ts` (que a su vez es el contrato entre editor,
// servidor y runtime). El original valida con Zod; aquí la validación es explícita, y es
// una frontera de seguridad: un documento que no pase por aquí no se guarda.
package layout

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// SchemaVersion es la versión del documento que este servidor entiende.
//
// v2: fondo de página, lienzo de posicionamiento libre, capa `z`, elementos nuevos
// (`label`/`image`/`icon`) y `action` opcional en cualquier elemento presentacional. Todos
// los cambios son aditivos: un layout de rejilla v1 sigue siendo válido tal cual.
const SchemaVersion = 2

// Ref apunta a un equipo concreto de una instancia concreta de jaso-rc.
type Ref struct {
	ServerID string `json:"serverId"`
	DeviceID string `json:"deviceId"`
}

// Key es la clave con la que se indexa un equipo. Mismo formato que el original.
func (r Ref) Key() string { return r.ServerID + " " + r.DeviceID }

// Params son los parámetros de un comando. jaso-rc los pasa al driver tal cual: en POST
// conservan su tipo JSON; en GET llegarían como string (por eso siempre se usa POST).
type Params map[string]any

// Action es el enlace de un elemento a una función de un equipo.
type Action struct {
	Ref     Ref    `json:"ref"`
	Command string `json:"command"`
	Params  Params `json:"params,omitempty"`
	Confirm string `json:"confirm,omitempty"`
}

// Trigger es el gesto con que la tablet dispara un elemento. `press` es el toque de siempre
// (y lo que se asume si la petición no dice nada); `hold` y `release` existen para los
// equipos que se manejan como con un mando físico:
//
//   - Mantener: los presets de una cámara se recuperan con un toque y se graban manteniendo
//     pulsado. Por protocolo son dos comandos distintos (VISCA: `3F 02` recupera, `3F 01`
//     graba); el gesto lo pone el panel, no la cámara.
//   - Soltar: el movimiento PTZ arranca al pulsar la flecha y se para al soltarla.
type Trigger string

// Gestos que entiende el runtime.
const (
	TriggerPress   Trigger = "press"
	TriggerHold    Trigger = "hold"
	TriggerRelease Trigger = "release"
	// Los del botón de silencio de un fader.
	TriggerMute   Trigger = "mute"
	TriggerUnmute Trigger = "unmute"
)

// Lo que dura «mantener pulsado»: por defecto, el gesto de los mandos; y un rango que impide
// que un roce grabe un preset o que haya que esperar un minuto.
const (
	HoldMsDefault = 2000
	HoldMsMin     = 300
	HoldMsMax     = 10_000

	// HoldMessageMax es el largo máximo del aviso: cabe en un diálogo de tablet.
	HoldMessageMax = 120
)

// Hold es la acción al mantener pulsado `Ms` milisegundos. Sustituye al toque: nunca se
// envían los dos.
//
// Message es el aviso que salta en la tablet al cumplirse el tiempo («Preset 1 guardado»):
// le dice a quien mantiene el dedo que ya puede soltar. Vacío = el texto por defecto del
// runtime.
type Hold struct {
	Ms      *int   `json:"ms,omitempty"`
	Message string `json:"message,omitempty"`
	// Ask: al cumplirse el tiempo la tablet pregunta, y solo se envía si se contesta que sí.
	Ask    bool   `json:"ask,omitempty"`
	Action Action `json:"action"`
}

// HoldMsOf es cuánto hay que mantener pulsado para que cuente como `hold`.
func HoldMsOf(h Hold) int {
	if h.Ms == nil {
		return HoldMsDefault
	}
	return *h.Ms
}

// Style es el estilo presentacional de un elemento. Todo opcional.
type Style struct {
	Color      string   `json:"color,omitempty"`
	Background string   `json:"background,omitempty"`
	FontSize   *float64 `json:"fontSize,omitempty"`
	FontWeight string   `json:"fontWeight,omitempty"`
	Align      string   `json:"align,omitempty"`
	Radius     *float64 `json:"radius,omitempty"`
	Opacity    *float64 `json:"opacity,omitempty"`
}

// Background es el fondo de una página: color, gradiente CSS o imagen subida.
type Background struct {
	Kind    string `json:"kind"`
	Color   string `json:"color,omitempty"`
	CSS     string `json:"css,omitempty"`
	AssetID string `json:"assetId,omitempty"`
	Fit     string `json:"fit,omitempty"`
}

// Canvas es el lienzo de diseño de una página en modo libre.
type Canvas struct {
	W int `json:"w"`
	H int `json:"h"`
}

// MacroStep es un paso de una macro.
type MacroStep struct {
	Ref     Ref    `json:"ref"`
	Command string `json:"command"`
	Params  Params `json:"params,omitempty"`
	// DelayMs es la espera ANTES de este paso. Los equipos AV son lentos.
	DelayMs *int `json:"delayMs,omitempty"`
}

// Mute es el botón de silencio de un fader: sus dos comandos, del mismo equipo, y la clave del
// estado que dice si está callado.
type Mute struct {
	On        string `json:"on"`
	Off       string `json:"off"`
	StatusKey string `json:"statusKey,omitempty"`
	// Light: no calla un sonido, apaga una luz.
	Light bool `json:"light,omitempty"`
}

// Point es una entrada («in3») o una salida («out1») de una matriz.
type Point struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// MatrixMax son las entradas o las salidas que admite una matriz.
const MatrixMax = 64

// Cross es un cruce de una matriz: el comando que lleva una entrada a una salida, o el que la tapa
// («blank1» con «on» u «off»).
type Cross struct{ Output, Input, Command string }

// CrossesOf son todos los cruces de una matriz; de lo demás, ninguno.
func CrossesOf(w Widget) []Cross {
	if w.Kind != KindMatrix {
		return nil
	}
	cruces := make([]Cross, 0, len(w.Outputs)*len(w.Inputs)+2*len(w.Covers))
	for _, o := range w.Outputs {
		for _, i := range w.Inputs {
			cruces = append(cruces, Cross{Output: o.Key, Input: i.Key, Command: o.Key + "_" + i.Key})
		}
	}
	for _, t := range w.Covers {
		for _, a := range []string{"on", "off"} {
			cruces = append(cruces, Cross{Output: t.Key, Input: a, Command: t.Key + "_" + a})
		}
	}
	return cruces
}

// Kind es el tipo de un widget o elemento.
type Kind string

// Tipos de elemento que entiende el runtime.
const (
	KindButton Kind = "button"
	KindSlider Kind = "slider"
	KindStatus Kind = "status"
	KindMacro  Kind = "macro"
	KindText   Kind = "text"
	KindSpacer Kind = "spacer"
	KindLabel  Kind = "label"
	KindImage  Kind = "image"
	KindIcon   Kind = "icon"
	KindMatrix Kind = "matrix"
)

// Widget es un elemento del panel.
//
// Es una estructura con todos los campos posibles y un discriminante `Kind`, en vez de una
// interfaz por tipo: el documento se guarda como JSON crudo (así que la forma exacta no se
// pierde) y lo que se necesita de él en Go es validarlo y saber qué equipos toca.
type Widget struct {
	ID   string `json:"id"`
	Kind Kind   `json:"kind"`

	X int  `json:"x"`
	Y int  `json:"y"`
	W int  `json:"w"`
	H int  `json:"h"`
	Z *int `json:"z,omitempty"`

	// Presentación
	Label string `json:"label,omitempty"`
	Icon  string `json:"icon,omitempty"`
	Text  string `json:"text,omitempty"`
	Size  string `json:"size,omitempty"`

	// Enlace directo (button, slider)
	Ref     *Ref   `json:"ref,omitempty"`
	Command string `json:"command,omitempty"`
	Params  Params `json:"params,omitempty"`
	Confirm string `json:"confirm,omitempty"`

	// slider
	Param     string   `json:"param,omitempty"`
	Min       *float64 `json:"min,omitempty"`
	Max       *float64 `json:"max,omitempty"`
	Step      *float64 `json:"step,omitempty"`
	Display   string   `json:"display,omitempty"`
	StatusKey string   `json:"statusKey,omitempty"`
	Mute      *Mute    `json:"mute,omitempty"`
	// Orientation es "vertical" u "horizontal" si se ha elegido; vacío, lo decide la pantalla.
	Orientation string `json:"orientation,omitempty"`

	// status
	Keys []string `json:"keys,omitempty"`

	// macro
	Steps []MacroStep `json:"steps,omitempty"`

	// matrix
	Inputs  []Point `json:"inputs,omitempty"`
	Outputs []Point `json:"outputs,omitempty"`
	// Covers son las salidas que se pueden tapar.
	Covers []Point `json:"covers,omitempty"`

	// image / icon
	AssetID string `json:"assetId,omitempty"`
	Fit     string `json:"fit,omitempty"`
	IconID  string `json:"iconId,omitempty"`

	// Presentacionales de v2
	Style  *Style  `json:"style,omitempty"`
	Action *Action `json:"action,omitempty"`

	// Gestos de los elementos que se pulsan (button, label, image, icon).
	Hold *Hold `json:"hold,omitempty"`
	// Preset: el botón carga algo guardado en el equipo. Debajo, la tablet dice cómo se usa.
	Preset  bool    `json:"preset,omitempty"`
	Release *Action `json:"release,omitempty"`
}

// Page es una página del panel. Con `Canvas` es de lienzo; sin él, de rejilla (`Columns`).
type Page struct {
	ID      string  `json:"id"`
	Title   string  `json:"title"`
	Columns int     `json:"columns,omitempty"`
	Canvas  *Canvas `json:"canvas,omitempty"`
	// Fixed enseña el lienzo tal como se dibujó, en vez de recolocarlo para cada pantalla.
	Fixed      bool        `json:"fixed,omitempty"`
	Background *Background `json:"background,omitempty"`
	Widgets    []Widget    `json:"widgets"`
}

// Layout es el documento completo de un panel.
type Layout struct {
	SchemaVersion int    `json:"schemaVersion"`
	Name          string `json:"name"`
	Pages         []Page `json:"pages"`
}

// ActionOf devuelve el `action` de un elemento, si lo tiene.
//
// Solo los elementos presentacionales de v2 (`label`/`image`/`icon`) lo llevan;
// `button`/`slider` guardan su enlace en campos planos. Centralizarlo evita que un
// elemento con binding se cuele sin que la autorización lo vea.
func ActionOf(w Widget) *Action { return w.Action }

// GestureActionsOf son las acciones de los gestos de un elemento (mantener, soltar), además
// de la del toque. Mismo motivo que ActionOf: un comando que se dispara al mantener pulsado
// tiene que pasar por la autorización igual que el del toque, o grabar un preset sería la
// puerta trasera.
func GestureActionsOf(w Widget) []Action {
	var acciones []Action
	if w.Hold != nil {
		acciones = append(acciones, w.Hold.Action)
	}
	if w.Release != nil {
		acciones = append(acciones, *w.Release)
	}
	// El silencio de un fader pasa por la misma autorización.
	if w.Mute != nil && w.Ref != nil {
		acciones = append(acciones, Action{Ref: *w.Ref, Command: w.Mute.On}, Action{Ref: *w.Ref, Command: w.Mute.Off})
	}
	// Y los cruces de una matriz.
	if w.Ref != nil {
		for _, c := range CrossesOf(w) {
			acciones = append(acciones, Action{Ref: *w.Ref, Command: c.Command})
		}
	}
	return acciones
}

// GestureActionOf es la acción de un gesto concreto que no es el toque, si el elemento la
// declara.
func GestureActionOf(w Widget, gesto Trigger) *Action {
	switch gesto {
	case TriggerHold:
		if w.Hold != nil {
			return &w.Hold.Action
		}
	case TriggerRelease:
		return w.Release
	case TriggerMute:
		if w.Mute != nil && w.Ref != nil {
			return &Action{Ref: *w.Ref, Command: w.Mute.On}
		}
	case TriggerUnmute:
		if w.Mute != nil && w.Ref != nil {
			return &Action{Ref: *w.Ref, Command: w.Mute.Off}
		}
	}
	return nil
}

// RefsOfWidget son los equipos que un widget toca: uno si es botón, slider o estado; uno
// por paso si es macro; ninguno si es texto o espaciador; y el suyo cualquier elemento
// con `action`. Copiar este `switch` a mano en cada sitio es justo cómo un widget nuevo se
// cuela sin que la autorización se entere.
func RefsOfWidget(w Widget) []Ref {
	if w.Kind == KindMatrix && w.Ref != nil {
		return []Ref{*w.Ref} // todos sus cruces son del mismo equipo
	}
	var refs []Ref
	switch w.Kind {
	case KindButton, KindSlider, KindStatus:
		if w.Ref != nil {
			refs = append(refs, *w.Ref)
		}
	case KindMacro:
		for _, paso := range w.Steps {
			refs = append(refs, paso.Ref)
		}
	}
	if w.Action != nil {
		refs = append(refs, w.Action.Ref)
	}
	for _, gesto := range GestureActionsOf(w) {
		refs = append(refs, gesto.Ref)
	}
	return refs
}

// FindWidget busca un widget por id en todas las páginas. La tablet solo puede nombrar los
// suyos: por eso la búsqueda es dentro de su layout.
func FindWidget(l Layout, widgetID string) (Widget, bool) {
	for _, pagina := range l.Pages {
		for _, w := range pagina.Widgets {
			if w.ID == widgetID {
				return w, true
			}
		}
	}
	return Widget{}, false
}

// DeviceRefsOf son todos los equipos que un layout necesita sondear. Alimenta el motor de
// estado, así que un ref repetido cuenta una sola vez.
func DeviceRefsOf(l Layout) []Ref {
	vistos := map[string]Ref{}
	var orden []string
	for _, pagina := range l.Pages {
		for _, w := range pagina.Widgets {
			for _, ref := range RefsOfWidget(w) {
				clave := ref.Key()
				if _, hay := vistos[clave]; hay {
					continue
				}
				vistos[clave] = ref
				orden = append(orden, clave)
			}
		}
	}
	salida := make([]Ref, 0, len(orden))
	for _, clave := range orden {
		salida = append(salida, vistos[clave])
	}
	return salida
}

// CommandRef es un par (equipo, comando) que un layout puede ejecutar.
type CommandRef struct {
	Ref     Ref    `json:"ref"`
	Command string `json:"command"`
}

// CommandRefsOf son todos los pares (equipo, comando) que un layout puede ejecutar.
//
// El servidor autoriza contra esto: un panel emparejado al Aula 3 no puede apagar el
// proyector del auditorio aunque manipule la petición. Por eso vive aquí y no en el
// editor: es una regla de seguridad, no de presentación.
func CommandRefsOf(l Layout) []CommandRef {
	vistos := map[string]CommandRef{}
	var orden []string
	añadir := func(ref Ref, command string) {
		clave := ref.Key() + " " + command
		if _, hay := vistos[clave]; hay {
			return
		}
		vistos[clave] = CommandRef{Ref: ref, Command: command}
		orden = append(orden, clave)
	}

	for _, pagina := range l.Pages {
		for _, w := range pagina.Widgets {
			switch w.Kind {
			case KindButton, KindSlider:
				if w.Ref != nil {
					añadir(*w.Ref, w.Command)
				}
			case KindMacro:
				for _, paso := range w.Steps {
					añadir(paso.Ref, paso.Command)
				}
			}
			if w.Action != nil {
				añadir(w.Action.Ref, w.Action.Command)
			}
			for _, gesto := range GestureActionsOf(w) {
				añadir(gesto.Ref, gesto.Command)
			}
		}
	}

	salida := make([]CommandRef, 0, len(orden))
	for _, clave := range orden {
		salida = append(salida, vistos[clave])
	}
	return salida
}

// AssetIDsOf son todos los assets (imágenes subidas) que un layout referencia: fondos de
// página de tipo imagen y elementos `image`. La recogida de huérfanos borra los que ya no
// aparezcan aquí, así que un asset nuevo que no pase por esta función se borraría por error.
func AssetIDsOf(l Layout) []string {
	vistos := map[string]bool{}
	var ids []string
	for _, pagina := range l.Pages {
		if pagina.Background != nil && pagina.Background.Kind == "image" && pagina.Background.AssetID != "" {
			if !vistos[pagina.Background.AssetID] {
				vistos[pagina.Background.AssetID] = true
				ids = append(ids, pagina.Background.AssetID)
			}
		}
		for _, w := range pagina.Widgets {
			if w.Kind == KindImage && w.AssetID != "" && !vistos[w.AssetID] {
				vistos[w.AssetID] = true
				ids = append(ids, w.AssetID)
			}
		}
	}
	return ids
}

// Upgrade sube un documento guardado al esquema actual antes de validarlo.
//
// Los cambios de v1→v2 son todos aditivos y opcionales, así que basta con re-sellar la
// versión: una página de rejilla v1 sigue siendo válida como página de rejilla v2. Se
// aplica al LEER de la base de datos, para que los layouts de las tablets ya colgadas en la
// pared se puedan leer sin migración SQL.
func Upgrade(doc []byte) []byte {
	var crudo map[string]json.RawMessage
	if err := json.Unmarshal(doc, &crudo); err != nil {
		return doc
	}
	version, hay := crudo["schemaVersion"]
	if !hay {
		return doc
	}
	var n int
	if err := json.Unmarshal(version, &n); err != nil || n != 1 {
		return doc
	}

	var general map[string]any
	if err := json.Unmarshal(doc, &general); err != nil {
		return doc
	}
	general["schemaVersion"] = SchemaVersion
	actualizado, err := json.Marshal(general)
	if err != nil {
		return doc
	}
	return actualizado
}

// ErrInvalido envuelve los fallos de validación de un documento.
var ErrInvalido = errors.New("layout inválido")

// Parse deserializa y valida un documento de layout. Un documento que no pase por aquí no
// se guarda: es la frontera entre «lo que escribió el editor» y «lo que ejecuta el runtime».
func Parse(doc []byte) (Layout, error) {
	var l Layout
	decodificador := json.NewDecoder(strings.NewReader(string(doc)))
	if err := decodificador.Decode(&l); err != nil {
		return Layout{}, fmt.Errorf("%w: no es JSON válido: %v", ErrInvalido, err)
	}
	if err := Validar(l); err != nil {
		return Layout{}, err
	}
	return l, nil
}

// Validar comprueba el documento entero. Los mensajes dicen qué campo está mal: son para el
// integrador que está montando el panel, no para un log.
func Validar(l Layout) error {
	if l.SchemaVersion != SchemaVersion {
		return fmt.Errorf("%w: schemaVersion debe ser %d, es %d", ErrInvalido, SchemaVersion, l.SchemaVersion)
	}
	if strings.TrimSpace(l.Name) == "" {
		return fmt.Errorf("%w: el layout necesita nombre", ErrInvalido)
	}
	if len(l.Pages) == 0 {
		return fmt.Errorf("%w: el layout necesita al menos una página", ErrInvalido)
	}

	for i, pagina := range l.Pages {
		if err := validarPagina(pagina); err != nil {
			return fmt.Errorf("página %d: %w", i+1, err)
		}
	}
	return nil
}

func validarPagina(p Page) error {
	if strings.TrimSpace(p.ID) == "" {
		return fmt.Errorf("%w: la página necesita id", ErrInvalido)
	}
	if strings.TrimSpace(p.Title) == "" {
		return fmt.Errorf("%w: la página necesita título", ErrInvalido)
	}
	if p.Columns < 0 || p.Columns > 24 {
		return fmt.Errorf("%w: columns debe estar entre 1 y 24", ErrInvalido)
	}
	if p.Canvas != nil && (p.Canvas.W <= 0 || p.Canvas.H <= 0) {
		return fmt.Errorf("%w: el lienzo necesita w y h positivos", ErrInvalido)
	}
	if err := validarFondo(p.Background); err != nil {
		return err
	}
	for _, w := range p.Widgets {
		if err := validarWidget(w); err != nil {
			return fmt.Errorf("widget %q: %w", w.ID, err)
		}
	}
	return nil
}

func validarFondo(f *Background) error {
	if f == nil {
		return nil
	}
	switch f.Kind {
	case "color":
		if strings.TrimSpace(f.Color) == "" {
			return fmt.Errorf("%w: el fondo de color necesita color", ErrInvalido)
		}
	case "gradient":
		if strings.TrimSpace(f.CSS) == "" {
			return fmt.Errorf("%w: el fondo de gradiente necesita css", ErrInvalido)
		}
	case "image":
		if strings.TrimSpace(f.AssetID) == "" {
			return fmt.Errorf("%w: el fondo de imagen necesita assetId", ErrInvalido)
		}
		switch f.Fit {
		case "", "cover", "contain", "fill", "tile":
		default:
			return fmt.Errorf("%w: fit inválido: %q", ErrInvalido, f.Fit)
		}
	default:
		return fmt.Errorf("%w: tipo de fondo desconocido: %q", ErrInvalido, f.Kind)
	}
	return nil
}

func validarWidget(w Widget) error {
	if strings.TrimSpace(w.ID) == "" {
		return fmt.Errorf("%w: el elemento necesita id", ErrInvalido)
	}
	if w.X < 0 || w.Y < 0 {
		return fmt.Errorf("%w: x e y no pueden ser negativos", ErrInvalido)
	}
	if w.W < 1 || w.H < 1 {
		return fmt.Errorf("%w: w y h deben ser al menos 1", ErrInvalido)
	}
	if err := validarAccion(w.Action); err != nil {
		return err
	}
	if err := validarGestos(w); err != nil {
		return err
	}

	switch w.Kind {
	case KindButton:
		if strings.TrimSpace(w.Label) == "" {
			return fmt.Errorf("%w: un botón necesita etiqueta", ErrInvalido)
		}
		return validarEnlace(w.Ref, w.Command)

	case KindSlider:
		if strings.TrimSpace(w.Label) == "" {
			return fmt.Errorf("%w: un slider necesita etiqueta", ErrInvalido)
		}
		if err := validarEnlace(w.Ref, w.Command); err != nil {
			return err
		}
		if w.Min == nil || w.Max == nil {
			return fmt.Errorf("%w: un slider necesita min y max", ErrInvalido)
		}
		if *w.Min >= *w.Max {
			return fmt.Errorf("%w: el mínimo del slider debe ser menor que el máximo", ErrInvalido)
		}
		if w.Step == nil || *w.Step <= 0 {
			return fmt.Errorf("%w: un slider necesita un step positivo", ErrInvalido)
		}
		switch w.Display {
		case "", "percent", "raw", "db":
		default:
			return fmt.Errorf("%w: display inválido: %q", ErrInvalido, w.Display)
		}
		switch w.Orientation {
		case "", "vertical", "horizontal":
		default:
			return fmt.Errorf("%w: orientación inválida: %q", ErrInvalido, w.Orientation)
		}
		if w.Mute != nil && (w.Mute.On == "" || w.Mute.Off == "") {
			return fmt.Errorf("%w: el silencio de un fader necesita sus dos comandos", ErrInvalido)
		}
		return nil

	case KindStatus:
		if w.Ref == nil || strings.TrimSpace(w.Ref.ServerID) == "" || strings.TrimSpace(w.Ref.DeviceID) == "" {
			return fmt.Errorf("%w: un estado necesita ref", ErrInvalido)
		}
		return nil

	case KindMacro:
		if strings.TrimSpace(w.Label) == "" {
			return fmt.Errorf("%w: una macro necesita etiqueta", ErrInvalido)
		}
		if len(w.Steps) == 0 {
			return fmt.Errorf("%w: una macro necesita al menos un paso", ErrInvalido)
		}
		for i, paso := range w.Steps {
			if err := validarEnlace(&paso.Ref, paso.Command); err != nil {
				return fmt.Errorf("paso %d: %w", i+1, err)
			}
			if paso.DelayMs != nil && (*paso.DelayMs < 0 || *paso.DelayMs > 60_000) {
				return fmt.Errorf("%w: delayMs debe estar entre 0 y 60000", ErrInvalido)
			}
		}
		return nil

	case KindText:
		switch w.Size {
		case "", "title", "body":
		default:
			return fmt.Errorf("%w: size inválido: %q", ErrInvalido, w.Size)
		}
		return nil

	case KindMatrix:
		if w.Ref == nil || strings.TrimSpace(w.Ref.ServerID) == "" || strings.TrimSpace(w.Ref.DeviceID) == "" {
			return fmt.Errorf("%w: una matriz necesita ref", ErrInvalido)
		}
		for i, puntos := range [][]Point{w.Inputs, w.Outputs, w.Covers} {
			if (len(puntos) == 0 && i < 2) || len(puntos) > MatrixMax {
				return fmt.Errorf("%w: una matriz necesita entre 1 y %d entradas y salidas", ErrInvalido, MatrixMax)
			}
			for _, p := range puntos {
				if p.Key == "" || p.Label == "" {
					return fmt.Errorf("%w: cada entrada y salida necesita key y label", ErrInvalido)
				}
			}
		}
		return nil

	case KindSpacer:
		return nil

	case KindLabel:
		return nil

	case KindImage:
		if strings.TrimSpace(w.AssetID) == "" {
			return fmt.Errorf("%w: una imagen necesita assetId", ErrInvalido)
		}
		switch w.Fit {
		case "", "cover", "contain", "fill":
		default:
			return fmt.Errorf("%w: fit inválido: %q", ErrInvalido, w.Fit)
		}
		return nil

	case KindIcon:
		if strings.TrimSpace(w.IconID) == "" {
			return fmt.Errorf("%w: un icono necesita iconId", ErrInvalido)
		}
		return nil

	default:
		return fmt.Errorf("%w: tipo de elemento desconocido: %q", ErrInvalido, w.Kind)
	}
}

func validarEnlace(ref *Ref, command string) error {
	if ref == nil || strings.TrimSpace(ref.ServerID) == "" || strings.TrimSpace(ref.DeviceID) == "" {
		return fmt.Errorf("%w: el enlace necesita ref (serverId y deviceId)", ErrInvalido)
	}
	if strings.TrimSpace(command) == "" {
		return fmt.Errorf("%w: el enlace necesita command", ErrInvalido)
	}
	return nil
}

func validarAccion(a *Action) error {
	if a == nil {
		return nil
	}
	return validarEnlace(&a.Ref, a.Command)
}

// validarGestos comprueba mantener y soltar. Solo los llevan los elementos que se pulsan: el
// original (Zod) descarta en silencio un `hold` colgado de un slider; aquí se rechaza, porque
// un gesto que el integrador configuró y que nunca va a dispararse es un fallo de montaje.
func validarGestos(w Widget) error {
	if w.Hold == nil && w.Release == nil {
		return nil
	}
	switch w.Kind {
	case KindButton, KindLabel, KindImage, KindIcon:
	default:
		return fmt.Errorf("%w: un elemento %q no admite mantener ni soltar", ErrInvalido, w.Kind)
	}
	if w.Hold != nil {
		if w.Hold.Ms != nil && (*w.Hold.Ms < HoldMsMin || *w.Hold.Ms > HoldMsMax) {
			return fmt.Errorf("%w: hold.ms debe estar entre %d y %d", ErrInvalido, HoldMsMin, HoldMsMax)
		}
		if utf8.RuneCountInString(w.Hold.Message) > HoldMessageMax {
			return fmt.Errorf("%w: hold.message admite como mucho %d caracteres", ErrInvalido, HoldMessageMax)
		}
		if err := validarAccion(&w.Hold.Action); err != nil {
			return fmt.Errorf("hold: %w", err)
		}
	}
	if err := validarAccion(w.Release); err != nil {
		return fmt.Errorf("release: %w", err)
	}
	return nil
}
