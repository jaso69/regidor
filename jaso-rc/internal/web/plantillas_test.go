package web

import (
	"io/fs"
	"regexp"
	"testing"
)

// Un idioma u otro, pero la etiqueta entera: si se corta, html/template enseña el resto como texto.
func TestLosIdiomasNoCortanEtiquetas(t *testing.T) {
	rama := regexp.MustCompile(`\{\{if en\}\}([^{}]*)\{\{else\}\}([^{}]*)\{\{end\}\}`)
	entero := regexp.MustCompile(`^(?:[^<>]|<[^<>]*>)*$`)
	paginas, err := fs.Glob(templatesFS, "templates/*.html")
	if err != nil || len(paginas) == 0 {
		t.Fatal("no hay plantillas", err)
	}
	for _, p := range paginas {
		b, err := templatesFS.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range rama.FindAllStringSubmatch(string(b), -1) {
			if !entero.MatchString(m[1]) || !entero.MatchString(m[2]) {
				t.Errorf("%s: %s", p, m[0])
			}
		}
	}
}
