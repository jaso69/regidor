package idioma

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestTexto(t *testing.T) {
	for es, en := range map[string]string{
		"Encender":            "Turn on",
		"Silenciar canal 5":   "Mute channel 5",
		"Silenciar Atril":     "Mute Atril",
		"Salida 12":           "Output 12",
		"Salida principal":    "Salida principal", // el nombre se lo ha puesto alguien
		"Portátil de la sala": "Portátil de la sala",
		"":                    "",
		`comando "x" no configurado para el equipo "sala \"1\""`:          `command "x" is not set up for device "sala \"1\""`,
		"Los equipos de la copia no valen: device \"a\": falta 'driver'":  "The devices in the backup are not valid: device \"a\": 'driver' is missing",
		"equipo \"p\": samsung-mdc: comando \"z\" inválido: cuerpo vacío": "device \"p\": samsung-mdc: invalid command \"z\": empty body",
		"la cámara no contesta: dial tcp 1.2.3.4:80: i/o timeout":         "the camera does not answer: dial tcp 1.2.3.4:80: i/o timeout",
		"2 equipos y 1 pasarela restaurados desde la copia.":              "2 devices and 1 gateway restored from the backup.",
		"ese preset no está guardado (E11)":                               "that preset has not been saved (E11)",
		"página 2: layout inválido: un botón necesita etiqueta":           "page 2: invalid panel: a button needs a label",
	} {
		if got := Texto(es); got != en {
			t.Errorf("Texto(%q) = %q, y no %q", es, got, en)
		}
	}
}

func TestSistema(t *testing.T) {
	t.Setenv("LC_ALL", "en_US.UTF-8")
	for es, en := range map[string]string{
		"\nAñade esto a system.yaml bajo system.ui:\n\n": "\nAdd this to system.yaml under system.ui:\n\n",
		"Repítela: ": "Repeat it: ",
		"Token para %q (cópialo ahora, no se puede recuperar):\n\n  %s\n\n":                    "Token for %q (copy it now, it cannot be recovered):\n\n  %s\n\n",
		"    # readonly: true   # descomenta si solo debe consultar, no ejecutar comandos\n\n": "    # readonly: true   # uncomment it if it should only read, not run commands\n\n",
		"muestra la versión y sale": "show the version and exit",
	} {
		if got := Sistema(es); got != en {
			t.Errorf("Sistema(%q) = %q, y no %q", es, got, en)
		}
	}
	t.Setenv("LC_ALL", "es_ES.UTF-8")
	if got := Sistema("Repítela: "); got != "Repítela: " {
		t.Errorf("en español: %q", got)
	}
}

func TestIngles(t *testing.T) {
	for _, c := range []struct {
		galleta, navegador string
		en                 bool
	}{
		{"", "", false}, {"", "*", false}, {"", "es-ES,es;q=0.9,en;q=0.8", false}, {"", "ca", false},
		{"", "en-US,en;q=0.9", true}, {"", "de", true}, {"es", "en-US", false}, {"en", "es-ES", true}, {"xx", "es", false},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		if c.galleta != "" {
			r.AddCookie(&http.Cookie{Name: Cookie, Value: c.galleta})
		}
		r.Header.Set("Accept-Language", c.navegador)
		Con(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if En(w) != c.en {
				t.Errorf("%+v: en inglés = %v", c, En(w))
			}
		})).ServeHTTP(httptest.NewRecorder(), r)
	}
}

// Los dos lados de cada pareja llevan los mismos huecos y en el mismo orden.
func TestHuecos(t *testing.T) {
	vistas := map[string]bool{}
	for l := range strings.Lines(tabla) {
		l = strings.TrimRight(l, "\n")
		if l == "" || strings.HasPrefix(l, "# ") {
			continue
		}
		es, en, ok := strings.Cut(l, " ⇒ ")
		if !ok {
			t.Errorf("línea sin pareja: %q", l)
		}
		if vistas[es] {
			t.Errorf("repetida: %q", es)
		}
		vistas[es] = true
		if a, b := hueco.FindAllString(es, -1), hueco.FindAllString(en, -1); strings.Join(a, " ") != strings.Join(b, " ") {
			t.Errorf("huecos distintos: %q y %q", es, en)
		}
	}
}

var (
	numero     = regexp.MustCompile(`\d+$`)
	castellano = regexp.MustCompile(`[áéíóúñ¿¡«]|(?i)\b(el|la|los|las|un|una|de|del|en|con|sin|para|por|que|es|falta|faltan|fuera|valor|desconocid[oa]|abriendo|leyendo|equipo|sala|salida|entrada|nombre|pasarela|comando|vacío|usa)\b`)
	// Lo que no llega a nadie que esté delante: registros, la base de datos, el arranque.
	internos = regexp.MustCompile(`/(store|secretbox|jaso-panel-go/internal/config/config|auth/\w+|panels/repo|servers/\w+|layouts/repo|assets/repo|web/web|jasorc/client|status/sse|httpsec/\w+|cmd/.*/main)\.go$`)
	sueltas  = map[string]bool{
		"áàäâ": true, "éèëê": true, "íìïî": true, "óòöô": true, "úùüû": true, // quitar los acentos
		"Este equipo":  true,                                         // el nombre de un servidor: lo traduce la interfaz
		"el equipo \"": true, "\" ya no publica el comando \"": true, // con sus comillas son un %q
		"es": true, "en": true, // los códigos
		"página desconocida: ":                                 true, // va al registro
		"{\"error\":\"fallo interno del servidor del panel\"}": true, " con fallos": true, "dali: driver de pasarela duplicado %q": true,
		"jaso-rc no da la copia de los equipos: %d": true,
		"jaso-rc contesta %d a la copia":            true,
		"jaso-rc no acepta el token de este panel":  true,
		"no se pudo serializar el cuerpo: %v":       true,
	}
)

// Todo lo que se escribe en español en los dos programas tiene que estar en la tabla.
func TestNoFaltaNinguna(t *testing.T) {
	parejas := strings.Split(tabla, "\n")
	for i, p := range parejas {
		parejas[i], _, _ = strings.Cut(p, " ⇒ ")
	}
	esta := func(s string) bool {
		s = strings.TrimSpace(strings.NewReplacer("%%v", "%s", "%#x", "%s", "% X", "%s", "% x", "%s").Replace(s))
		s = strings.TrimPrefix(s, "%w: ") // layout inválido: …
		for _, p := range parejas {
			if p == s || numero.ReplaceAllString(s, "%d") == p || len(s) > 3 && strings.Contains(p, s) {
				return true
			}
		}
		return false
	}
	for _, raiz := range []string{"../jaso-rc", "../jaso-panel-go"} {
		err := filepath.WalkDir(raiz, func(ruta string, _ fs.DirEntry, err error) error {
			if err != nil || !strings.HasSuffix(ruta, ".go") || strings.HasSuffix(ruta, "_test.go") || internos.MatchString(ruta) || strings.Contains(ruta, "/pruebas/") {
				return err
			}
			fset := token.NewFileSet()
			a, err := parser.ParseFile(fset, ruta, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(a, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.ImportSpec, *ast.Field:
					return false
				case *ast.CallExpr:
					f, ok := n.Fun.(*ast.SelectorExpr)
					if !ok {
						break
					}
					// Al registro; o idioma.X, que ya lleva la suya.
					switch x := f.X.(type) {
					case *ast.SelectorExpr:
						if strings.EqualFold(x.Sel.Name, "log") {
							return false
						}
					case *ast.Ident:
						if x.Name == "log" || x.Name == "regexp" || x.Name == "panic" {
							return false
						}
					}
				case *ast.BasicLit:
					if n.Kind != token.STRING {
						break
					}
					s, _ := strconv.Unquote(n.Value)
					if castellano.MatchString(s) && !strings.HasPrefix(s, "#") && !strings.HasPrefix(s, "system.") && !strings.HasPrefix(s, "<!doctype") && !sueltas[s] && !esta(s) {
						t.Errorf("%s: falta en en.txt: %q", fset.Position(n.Pos()), s)
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	// Los nombres del catálogo que trae el programa.
	catalogo, err := os.ReadFile("../jaso-rc/configs/catalog.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(`(?m)label: (.+)$`).FindAllStringSubmatch(string(catalogo), -1) {
		s := strings.Trim(m[1], `"'`)
		if (castellano.MatchString(s) || regexp.MustCompile(`(?i)otr[oa]|cualquiera|serie|proyector|luces|pantalla`).MatchString(s)) && Texto(s) == s {
			t.Errorf("catalog.yaml: falta en en.txt: %q", s)
		}
	}
}
