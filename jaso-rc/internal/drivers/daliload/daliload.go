// Package daliload convierte una carga DALI (una luminaria, grupo o broadcast)
// en un drivers.Conn normal, apoyándose en el dali.DaliBus compartido de su
// pasarela. Así el resto del sistema (API, UI, endpoints) trata una luz igual
// que cualquier otro equipo, sin saber que por debajo hay un bus.
//
// Igual que en los demás drivers, el VALOR de cada comando configurado codifica
// qué hacer; aquí ese valor es un pequeño verbo DALI:
//
//	off          → apagar
//	max          → nivel máximo (encender)
//	level        → fijar nivel; el valor 0–254 llega en el parámetro "value"
//	level <n>    → fijar nivel fijo n (0–254)
//	scene <n>    → activar la escena n (0–15)
//	save <n>     → guardar en la escena n cómo están ahora las luces
//
// Ejemplo de configuración de una carga:
//
//	commands: { on: "max", off: "off", dim: "level", fiesta: "scene 4" }
package daliload

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"jaso-rc/internal/drivers"
	"jaso-rc/internal/drivers/dali"
)

// Name es el nombre convencional del driver de carga (para config/UI).
const Name = "dali-load"

// Conn es una carga concreta del bus: un bus compartido + un destino fijo + los
// verbos configurados.
type Conn struct {
	id       string
	bus      dali.DaliBus
	target   dali.Target
	commands map[string]verb // nombre lógico → verbo ya parseado
}

var _ drivers.Conn = (*Conn)(nil)

// New crea la carga validando por adelantado el destino y el verbo de cada
// comando (fail-fast: una config errónea no llega a ejecución).
func New(id string, bus dali.DaliBus, target dali.Target, commands map[string]string) (*Conn, error) {
	if bus == nil {
		return nil, fmt.Errorf("dali-load %q: bus nulo", id)
	}
	if err := target.Validate(); err != nil {
		return nil, fmt.Errorf("dali-load %q: %w", id, err)
	}
	parsed := make(map[string]verb, len(commands))
	for name, val := range commands {
		v, err := parseVerb(val)
		if err != nil {
			return nil, fmt.Errorf("dali-load %q: comando %q inválido: %w", id, name, err)
		}
		parsed[name] = v
	}
	return &Conn{id: id, bus: bus, target: target, commands: parsed}, nil
}

// Do ejecuta el verbo configurado para el comando. Para el verbo "level" sin
// nivel fijo, toma el nivel del parámetro "value" (0–254).
func (c *Conn) Do(ctx context.Context, command string, params map[string]any) (drivers.Result, error) {
	v, ok := c.commands[command]
	if !ok {
		return drivers.Result{}, fmt.Errorf("comando %q no configurado para la carga %q", command, c.id)
	}
	switch v.kind {
	case verbOff:
		return drivers.Result{Raw: "OFF " + c.target.String()}, c.bus.Off(ctx, c.target)
	case verbMax:
		return c.setLevel(ctx, dali.LevelMax)
	case verbLevel:
		level := v.arg
		if !v.hasArg {
			n, err := paramLevel(params)
			if err != nil {
				return drivers.Result{}, err
			}
			level = n
		}
		return c.setLevel(ctx, level)
	case verbScene:
		return drivers.Result{Raw: fmt.Sprintf("SCENE %d %s", v.arg, c.target)}, c.bus.RecallScene(ctx, c.target, v.arg)
	case verbSave:
		return drivers.Result{Raw: fmt.Sprintf("SAVE SCENE %d %s", v.arg, c.target)}, c.bus.SaveScene(ctx, c.target, v.arg)
	default:
		return drivers.Result{}, fmt.Errorf("verbo desconocido")
	}
}

func (c *Conn) setLevel(ctx context.Context, level uint8) (drivers.Result, error) {
	return drivers.Result{Raw: fmt.Sprintf("LEVEL %d %s", level, c.target)}, c.bus.SetLevel(ctx, c.target, level)
}

// Status delega en el bus la consulta de estado del destino.
func (c *Conn) Status(ctx context.Context) (map[string]any, error) {
	return c.bus.QueryStatus(ctx, c.target)
}

// Close no hace nada: la vida del socket la gobierna la pasarela, no la carga.
func (c *Conn) Close() error { return nil }

// --- Parseo del verbo ---

type verbKind int

const (
	verbOff verbKind = iota
	verbMax
	verbLevel
	verbScene
	verbSave
)

type verb struct {
	kind   verbKind
	arg    uint8 // nivel (0–254) o escena (0–15) según el verbo
	hasArg bool  // false en "level" sin nivel fijo (se toma del parámetro)
}

func parseVerb(val string) (verb, error) {
	fields := strings.Fields(val)
	if len(fields) == 0 {
		return verb{}, fmt.Errorf("valor vacío")
	}
	switch fields[0] {
	case "off":
		return verb{kind: verbOff}, nil
	case "max":
		return verb{kind: verbMax}, nil
	case "level":
		if len(fields) == 1 {
			return verb{kind: verbLevel}, nil // nivel desde parámetro
		}
		n, err := parseUint(fields[1], 254)
		if err != nil {
			return verb{}, fmt.Errorf("nivel inválido: %w", err)
		}
		return verb{kind: verbLevel, arg: n, hasArg: true}, nil
	case "scene", "save":
		if len(fields) != 2 {
			return verb{}, fmt.Errorf("'scene' requiere un número (0-15)")
		}
		n, err := parseUint(fields[1], 15)
		if err != nil {
			return verb{}, fmt.Errorf("escena inválida: %w", err)
		}
		if fields[0] == "save" {
			return verb{kind: verbSave, arg: n, hasArg: true}, nil
		}
		return verb{kind: verbScene, arg: n, hasArg: true}, nil
	default:
		return verb{}, fmt.Errorf("verbo desconocido %q (usa off/max/level/scene)", fields[0])
	}
}

func parseUint(s string, max uint8) (uint8, error) {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, err
	}
	if n < 0 || n > int(max) {
		return 0, fmt.Errorf("fuera de rango (0-%d): %d", max, n)
	}
	return uint8(n), nil
}

// paramLevel extrae un nivel 0–254 del parámetro "value" (acepta número JSON o
// cadena numérica).
func paramLevel(params map[string]any) (uint8, error) {
	raw, ok := params["value"]
	if !ok {
		return 0, fmt.Errorf("falta el parámetro 'value' (nivel 0-254)")
	}
	var n int
	switch x := raw.(type) {
	case float64:
		n = int(x)
	case int:
		n = x
	case string:
		v, err := strconv.Atoi(strings.TrimSpace(x))
		if err != nil {
			return 0, fmt.Errorf("'value' no numérico: %q", x)
		}
		n = v
	default:
		return 0, fmt.Errorf("'value' de tipo no soportado")
	}
	if n < 0 || n > 254 {
		return 0, fmt.Errorf("'value' fuera de rango (0-254): %d", n)
	}
	return uint8(n), nil
}
