// Package traduce pone en inglés las respuestas de la API: los errores y los nombres que pone el
// programa. Lo que ha escrito quien configura —los mandos, las macros— no se toca.
package traduce

import (
	"bytes"
	"encoding/json"

	"regidor-idioma"
)

// JSON devuelve la misma respuesta en inglés. Si algo no cuadra, tal como estaba.
func JSON(datos []byte) []byte {
	d := json.NewDecoder(bytes.NewReader(datos))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil {
		return datos
	}
	recorrer(v)
	if en, err := json.Marshal(v); err == nil {
		return en
	}
	return datos
}

func recorrer(v any) {
	switch v := v.(type) {
	case []any:
		for _, x := range v {
			recorrer(x)
		}
	case map[string]any:
		_, orden := v["command"]
		_, tipo := v["kind"]
		for clave, x := range v {
			s, texto := x.(string)
			switch {
			case clave == "layout": // lo que ha dibujado alguien
			case !texto:
				recorrer(x)
			case clave == "error" || clave == "message",
				orden && tipo && (clave == "label" || clave == "group"): // el control de un equipo
				v[clave] = idioma.Texto(s)
			}
		}
	}
}
