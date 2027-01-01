// Package idioma pone en inglés lo que dicen jaso-rc y el servidor de los mandos.
//
// Los programas escriben en español, y se traduce al contestar a cada navegador: dos personas pueden
// verlo a la vez cada una en su idioma, y los drivers no se enteran. Las parejas están en en.txt;
// idioma_test.go comprueba que no falte ninguna.
package idioma

import (
	_ "embed"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
)

// Cookie la escribe la interfaz con lo que se ha elegido en ese navegador: «es» o «en».
const Cookie = "regidor_idioma"

//go:embed en.txt
var tabla string

// frase es un mensaje con huecos: «equipo %q: %w».
type frase struct {
	inicio  string // lo que va antes del primer hueco
	exp     *regexp.Regexp
	en      []string // los trozos entre huecos
	literal []bool   // ese hueco es un texto entrecomillado: no se traduce
	peso    int
}

var (
	exactas  = map[string]string{}
	terminal = map[string]string{} // todas, con los huecos sin rellenar
	frases   []frase
	hueco    = regexp.MustCompile(`%[#+ ]?[0-9]*[a-zA-Z]`)
)

func init() {
	for l := range strings.Lines(tabla) {
		es, en, ok := strings.Cut(strings.TrimRight(l, "\n"), " ⇒ ")
		if !ok {
			continue // un comentario, o nada
		}
		es = strings.TrimPrefix(es, `\`) // «\#»: no es un comentario
		terminal[strings.TrimSpace(es)] = strings.TrimSpace(en)
		verbos := hueco.FindAllString(es, -1)
		if len(verbos) == 0 {
			exactas[es] = en
			continue
		}
		trozos := hueco.Split(es, -1)
		f := frase{inicio: trozos[0], en: hueco.Split(en, -1)}
		exp := `(?s)^` + regexp.QuoteMeta(trozos[0])
		for i, v := range verbos {
			f.literal = append(f.literal, v == "%q")
			switch v {
			case "%d":
				exp += `(-?\d+)`
			case "%q":
				exp += `("(?:[^"\\]|\\.)*")`
			default:
				exp += `(.+)`
			}
			exp += regexp.QuoteMeta(trozos[i+1])
			f.peso += len(trozos[i+1])
		}
		f.peso += len(trozos[0])
		f.exp = regexp.MustCompile(exp + `$`)
		frases = append(frases, f)
	}
	// Primero la que más dice: «Silenciar canal %d» antes que «Silenciar %s».
	slices.SortStableFunc(frases, func(a, b frase) int { return b.peso - a.peso })
}

// Texto es la frase en inglés. Lo que no conoce —un nombre puesto por alguien, lo que contesta un
// equipo— se queda como está.
func Texto(s string) string {
	if en, ok := exactas[s]; ok {
		return en
	}
	for _, f := range frases {
		if !strings.HasPrefix(s, f.inicio) {
			continue
		}
		m := f.exp.FindStringSubmatch(s)
		if m == nil {
			continue
		}
		var b strings.Builder
		b.WriteString(f.en[0])
		for i, valor := range m[1:] {
			if !f.literal[i] {
				valor = Texto(valor)
			}
			b.WriteString(valor)
			b.WriteString(f.en[i+1])
		}
		return b.String()
	}
	return s
}

// Sistema es la frase en el idioma del ordenador, para lo que se usa en un terminal: con sus espacios y
// sus saltos de línea, y con los huecos sin rellenar.
func Sistema(s string) string {
	if !delSistema() {
		return s
	}
	lineas := strings.Split(s, "\n")
	for i, l := range lineas {
		if limpia := strings.TrimSpace(l); limpia != "" {
			if en, ok := terminal[limpia]; ok {
				lineas[i] = strings.Replace(l, limpia, en, 1)
			}
		}
	}
	return strings.Join(lineas, "\n")
}

func delSistema() bool {
	for _, v := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if l := os.Getenv(v); l != "" {
			return l != "C" && l != "POSIX" && !strings.HasPrefix(l, "C.") && !espanol(l)
		}
	}
	return false
}

// espanol: también para quien tiene el ordenador en otra lengua de España.
func espanol(codigo string) bool {
	c, _, _ := strings.Cut(strings.ToLower(codigo), "-")
	c, _, _ = strings.Cut(c, "_")
	return slices.Contains([]string{"es", "ca", "gl", "eu", "ast", "an"}, c)
}

// Ingles dice si quien hace la petición lo quiere en inglés: lo que haya elegido o, si no, el idioma
// de su navegador. Un programa que no dice ninguno recibe español.
func Ingles(r *http.Request) bool {
	if c, err := r.Cookie(Cookie); err == nil && (c.Value == "es" || c.Value == "en") {
		return c.Value == "en"
	}
	primero, _, _ := strings.Cut(r.Header.Get("Accept-Language"), ",")
	primero, _, _ = strings.Cut(strings.TrimSpace(primero), ";")
	return primero != "" && primero != "*" && !espanol(primero)
}

// respuesta es la de una petición en inglés.
type respuesta struct{ http.ResponseWriter }

func (r respuesta) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r respuesta) Flush() { _ = http.NewResponseController(r.ResponseWriter).Flush() }

// Con marca las respuestas de quien lo quiere en inglés, para que quien escribe lo sepa con En.
func Con(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if Ingles(r) {
			w = respuesta{w}
		}
		h.ServeHTTP(w, r)
	})
}

// En dice si esta respuesta va en inglés.
func En(w http.ResponseWriter) bool {
	for {
		if _, ok := w.(respuesta); ok {
			return true
		}
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return false
		}
		w = u.Unwrap()
	}
}

// Para es la frase en el idioma de esta respuesta.
func Para(w http.ResponseWriter, s string) string {
	if En(w) {
		return Texto(s)
	}
	return s
}
