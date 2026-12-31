package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// Macro es una secuencia de pasos sobre varios equipos que se dispara con una
// sola llamada ("encender sala": proyector on, pantalla abajo, audio sin mute).
// Es la pieza que un panel externo necesita para tener un botón por escena en vez
// de encadenar él las llamadas a cada equipo, con lo que la escena vive aquí y no
// duplicada en cada frontend.
type Macro struct {
	ID   string `yaml:"id"`
	Name string `yaml:"name,omitempty"` // etiqueta para la UI; vacío = se usa el id
	// OnError decide qué pasa cuando un paso falla: "abort" corta la macro ahí, y
	// "continue" (por defecto) sigue con el resto e informa de lo que falló. El
	// valor por defecto es "continue" a propósito: en una sala, que el proyector
	// no conteste no es motivo para dejar la pantalla subida y el audio en mute.
	OnError string      `yaml:"on_error,omitempty"`
	Steps   []MacroStep `yaml:"steps"`
}

// MacroStep es un paso de una macro, y es una de dos cosas: ejecutar un comando
// en un equipo (Device + Command) o esperar (WaitMS). Nunca las dos: una espera
// es un paso propio, visible en el resultado, no un efecto lateral escondido en
// otro paso.
type MacroStep struct {
	Device  string            `yaml:"device,omitempty"`
	Command string            `yaml:"command,omitempty"`
	Params  map[string]string `yaml:"params,omitempty"` // parámetros del comando (p. ej. value: "128")
	WaitMS  int               `yaml:"wait_ms,omitempty"`
}

// IsWait indica si el paso es una espera.
func (s MacroStep) IsWait() bool { return s.Device == "" && s.WaitMS > 0 }

// AbortOnError indica si la macro debe cortarse en el primer paso fallido.
func (m Macro) AbortOnError() bool { return m.OnError == OnErrorAbort }

// Label devuelve el nombre para enseñar, cayendo al id si no tiene.
func (m Macro) Label() string {
	if m.Name != "" {
		return m.Name
	}
	return m.ID
}

// Políticas admitidas en Macro.OnError.
const (
	OnErrorAbort    = "abort"
	OnErrorContinue = "continue"
)

// maxWaitMS acota la espera de un paso. Una macro es una escena de sala, no un
// programador de tareas: una espera de horas solo puede ser un error de tecleo
// (y dejaría la macro ocupada, bloqueando las siguientes ejecuciones).
const maxWaitMS = 5 * 60 * 1000

// macrosFile es el envoltorio de nivel superior de macros.yaml.
type macrosFile struct {
	Macros []Macro `yaml:"macros"`
}

// LoadMacros lee y valida macros.yaml. Si el fichero no existe devuelve una lista
// vacía: las macros son opcionales, como las pasarelas. La validación cruzada con
// los equipos (que cada paso apunte a un comando que existe) la hace
// ValidateMacrosAgainst, que es quien conoce los equipos.
func LoadMacros(path string) ([]Macro, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("leyendo %s: %w", path, err)
	}
	var f macrosFile
	if err := yaml.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("parseando %s: %w", path, err)
	}
	if err := ValidateMacros(f.Macros); err != nil {
		return nil, err
	}
	return f.Macros, nil
}

// SaveMacros valida y escribe macros.yaml de forma atómica (temporal + rename).
func SaveMacros(path string, macros []Macro) error {
	if err := ValidateMacros(macros); err != nil {
		return err
	}
	out, err := yaml.Marshal(macrosFile{Macros: macros})
	if err != nil {
		return fmt.Errorf("serializando macros: %w", err)
	}
	header := []byte("# Macros: secuencias de comandos sobre varios equipos. Gestionado por jaso-rc.\n")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(header, out...), 0o644); err != nil {
		return fmt.Errorf("escribiendo %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("renombrando a %s: %w", path, err)
	}
	return nil
}

// ValidateMacros comprueba la coherencia de las macros en sí mismas (sin cruzar
// con los equipos: para eso está ValidateMacrosAgainst).
func ValidateMacros(macros []Macro) error {
	seen := map[string]bool{}
	for i, m := range macros {
		switch {
		case m.ID == "":
			return fmt.Errorf("macro #%d: falta 'id'", i+1)
		case seen[m.ID]:
			return fmt.Errorf("macro %q: id duplicado", m.ID)
		case len(m.Steps) == 0:
			return fmt.Errorf("macro %q: no tiene pasos", m.ID)
		}
		switch m.OnError {
		case "", OnErrorAbort, OnErrorContinue:
		default:
			return fmt.Errorf("macro %q: on_error no válido: %q (usa abort|continue)", m.ID, m.OnError)
		}
		for j, s := range m.Steps {
			if err := validateStep(s); err != nil {
				return fmt.Errorf("macro %q, paso #%d: %w", m.ID, j+1, err)
			}
		}
		seen[m.ID] = true
	}
	return nil
}

// validateStep exige que el paso sea o una espera o un comando, y no una mezcla.
func validateStep(s MacroStep) error {
	switch {
	case s.Device == "" && s.WaitMS == 0:
		return fmt.Errorf("un paso es o una espera ('wait_ms') o un comando ('device' + 'command'), y no tiene ninguno")
	case s.Device != "" && s.WaitMS != 0:
		return fmt.Errorf("un paso es o una espera ('wait_ms') o un comando ('device' + 'command'), no las dos cosas")
	case s.Device == "" && len(s.Params) > 0:
		return fmt.Errorf("una espera no admite 'params'")
	case s.Device != "" && s.Command == "":
		return fmt.Errorf("el equipo %q no lleva 'command'", s.Device)
	case s.WaitMS < 0:
		return fmt.Errorf("'wait_ms' no puede ser negativo: %d", s.WaitMS)
	case s.WaitMS > maxWaitMS:
		return fmt.Errorf("'wait_ms' demasiado grande: %d (máximo %d, 5 minutos)", s.WaitMS, maxWaitMS)
	}
	return nil
}

// ValidateMacrosAgainst cruza las macros con los equipos: cada paso debe apuntar
// a un equipo que existe y a un comando que ese equipo tiene. Sin esto, un botón
// «encender sala» podría fallar en la sala, delante del público, por un equipo
// renombrado hace semanas; así el error salta al guardar, que es cuando hay
// alguien mirando la pantalla de administración.
func ValidateMacrosAgainst(macros []Macro, devs []Device) error {
	if err := ValidateMacros(macros); err != nil {
		return err
	}
	cmds := make(map[string]map[string]bool, len(devs))
	for _, d := range devs {
		set := make(map[string]bool, len(d.Commands))
		for name := range d.Commands {
			set[name] = true
		}
		cmds[d.ID] = set
	}
	for _, m := range macros {
		for j, s := range m.Steps {
			if s.IsWait() {
				continue
			}
			known, ok := cmds[s.Device]
			if !ok {
				return fmt.Errorf("macro %q, paso #%d: el equipo %q no existe", m.ID, j+1, s.Device)
			}
			if !known[s.Command] {
				return fmt.Errorf("macro %q, paso #%d: el equipo %q no tiene el comando %q", m.ID, j+1, s.Device, s.Command)
			}
		}
	}
	return nil
}
