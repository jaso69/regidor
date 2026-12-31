package drivers

import (
	"fmt"
	"strings"
)

// Unescape traduce las secuencias de escape de una cadena cruda de comando a los
// bytes que espera el equipo: \r → 0x0D, \n → 0x0A, \t → 0x09, \\ → \ y \xHH →
// el byte hexadecimal HH. Una cadena sin barras invertidas se devuelve tal cual.
//
// Existe porque YAML solo decodifica escapes en cadenas entre comillas dobles, y
// su \xHH es un escape *Unicode*: "\xAA" produce U+00AA, que en Go son los dos
// bytes UTF-8 C2 AA, no el byte AA. Los protocolos binarios (Samsung MDC) piden
// el byte exacto, así que esas cadenas se escriben en el catálogo entre comillas
// simples ('\xAA\x11') para que YAML las deje intactas y sea esta función quien
// las interprete.
//
// Un escape mal formado ("\q", "\xZZ", una barra final suelta) es un error: es
// preferible a enviar al equipo una trama silenciosamente incorrecta.
func Unescape(s string) (string, error) {
	// Atajo: sin barra invertida no hay nada que traducir (el caso mayoritario).
	if !strings.ContainsRune(s, '\\') {
		return s, nil
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			continue
		}
		if i+1 >= len(s) {
			return "", fmt.Errorf("barra invertida suelta al final de %q", s)
		}
		i++
		switch s[i] {
		case 'r':
			b.WriteByte('\r')
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case '\\':
			b.WriteByte('\\')
		case 'x':
			if i+2 >= len(s) {
				return "", fmt.Errorf("escape \\x incompleto en %q (se esperan dos dígitos hex)", s)
			}
			hi, err := hexDigit(s[i+1])
			if err != nil {
				return "", fmt.Errorf("escape \\x inválido en %q: %w", s, err)
			}
			lo, err := hexDigit(s[i+2])
			if err != nil {
				return "", fmt.Errorf("escape \\x inválido en %q: %w", s, err)
			}
			b.WriteByte(hi<<4 | lo)
			i += 2
		default:
			return "", fmt.Errorf("escape desconocido \\%c en %q (usa \\r \\n \\t \\\\ o \\xHH)", s[i], s)
		}
	}
	return b.String(), nil
}

// hexDigit convierte un carácter hexadecimal en su valor.
func hexDigit(c byte) (byte, error) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', nil
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, nil
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, nil
	default:
		return 0, fmt.Errorf("%q no es un dígito hexadecimal", c)
	}
}

// RenderPayload prepara la cadena cruda de un comando para enviarla: traduce sus
// escapes y sustituye el hueco "%v" por el parámetro 'value' de la petición,
// siguiendo la misma convención que el driver midas-x32.
//
// Sirve a los drivers genéricos (TCP y serie), que envían la cadena del catálogo
// tal cual. Un comando sin escapes ni huecos se envía exactamente igual que antes
// de existir esta función.
func RenderPayload(raw string, params map[string]any) (string, error) {
	payload, err := Unescape(raw)
	if err != nil {
		return "", err
	}
	if !strings.Contains(payload, "%v") {
		return payload, nil
	}
	v, ok := params["value"]
	if !ok {
		return "", fmt.Errorf("este comando requiere el parámetro 'value'")
	}
	// ReplaceAll recorre la plantilla original, así que un 'value' que contenga
	// "%v" no se vuelve a expandir.
	return strings.ReplaceAll(payload, "%v", fmt.Sprint(v)), nil
}
