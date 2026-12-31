// Package web sirve la interfaz React (editor y runtime) ya construida, embebida en
// el propio binario.
//
// El aparato no lleva Node: `frontend-rc/apps/web` se compila en la máquina de
// desarrollo y el resultado se copia a `internal/web/dist`, que viaja dentro del
// ejecutable con `go:embed`. Así el aparato son dos binarios Go y nada más, y la
// interfaz no puede desincronizarse del binario que la sirve: van en el mismo fichero.
//
// Servir la interfaz desde el MISMO origen que la API no es un detalle de comodidad:
// es lo que permite que la cookie de sesión y la credencial de la tablet viajen
// same-origin, sin CORS y sin que `jaso-rc` vea jamás una petición de navegador.
package web

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
)

//go:embed all:dist
var embebido embed.FS

// Raiz es la carpeta del build dentro del paquete (lo que Vite deja en `dist/`).
const Raiz = "dist"

// csp encierra la interfaz en su propio origen. En una tablet de pared que vive
// semanas encendida, la diferencia entre un fallo y un incidente es que el navegador
// tenga prohibido hablar con cualquier otro sitio.
//
// `style-src` necesita `'unsafe-inline'` porque el editor coloca los widgets con
// atributos `style` calculados (posición y tamaño en la rejilla); sin él, los paneles
// saldrían apilados en la esquina. `img-src`/`font-src` admiten `data:` porque Vite
// puede incrustar iconos pequeños.
const csp = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; " +
	"form-action 'self'; base-uri 'none'; object-src 'none'; frame-ancestors 'none'"

// recurso es un fichero del build ya leído y resumido en el arranque.
//
// Se lee entero a memoria a propósito: son unos cientos de kilobytes y evita que cada
// petición de una tablet vuelva a descomprimir el embed.
type recurso struct {
	contenido []byte
	etag      string
	tipo      string
}

// Manejador sirve el build del front.
type Manejador struct {
	// sinEditor deja solo el runtime de la tablet: ni la interfaz del editor ni sus
	// rutas. Es el modo del aparato que se entrega en casa del cliente.
	sinEditor bool

	indice   *recurso
	ficheros map[string]*recurso
}

// Nuevo prepara el manejador. Falla si el build embebido está incompleto, en vez de
// arrancar sirviendo una interfaz rota que solo se descubriría al abrir el navegador.
func Nuevo(sinEditor bool) (*Manejador, error) {
	sub, err := fs.Sub(embebido, Raiz)
	if err != nil {
		return nil, fmt.Errorf("build del front no embebido: %w", err)
	}

	ficheros := map[string]*recurso{}
	err = fs.WalkDir(sub, ".", func(ruta string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		crudo, err := fs.ReadFile(sub, ruta)
		if err != nil {
			return err
		}
		suma := sha256.Sum256(crudo)

		tipo := mime.TypeByExtension(path.Ext(ruta))
		if tipo == "" {
			tipo = "application/octet-stream"
		}
		if ruta == "index.html" {
			tipo = "text/html; charset=utf-8"
		}
		ficheros["/"+ruta] = &recurso{
			contenido: crudo,
			etag:      `"` + hex.EncodeToString(suma[:16]) + `"`,
			tipo:      tipo,
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("leyendo el build embebido: %w", err)
	}

	indice, ok := ficheros["/index.html"]
	if !ok {
		return nil, fmt.Errorf("el build embebido no trae index.html: ¿se copió %s/ completo?", Raiz)
	}

	if err := comprobarIntegridad(indice, ficheros); err != nil {
		return nil, err
	}

	return &Manejador{sinEditor: sinEditor, indice: indice, ficheros: ficheros}, nil
}

// comprobarIntegridad verifica que el `index.html` solo nombre ficheros que existen.
//
// Un build a medias (copiar `dist/` mientras Vite escribía, o copiar solo el HTML) no
// da ningún error hasta que alguien abre la tablet y ve una pantalla en blanco, sin
// pistas en el servidor. Mejor no arrancar y decir exactamente qué falta.
func comprobarIntegridad(indice *recurso, ficheros map[string]*recurso) error {
	for _, referencia := range referenciasDe(indice.contenido) {
		if _, ok := ficheros[referencia]; !ok {
			return fmt.Errorf("el build embebido cita %s y ese fichero no está: build incompleto", referencia)
		}
	}
	return nil
}

// referenciasDe extrae las rutas locales citadas en `src=` y `href=` del HTML.
func referenciasDe(html []byte) []string {
	var rutas []string
	texto := string(html)
	for _, atributo := range []string{`src="`, `href="`} {
		resto := texto
		for {
			i := strings.Index(resto, atributo)
			if i < 0 {
				break
			}
			resto = resto[i+len(atributo):]
			j := strings.IndexByte(resto, '"')
			if j < 0 {
				break
			}
			valor := resto[:j]
			resto = resto[j:]
			// Solo lo que sirve este mismo servidor: `data:`, `mailto:` y los enlaces
			// externos no son ficheros del build.
			if strings.HasPrefix(valor, "/") {
				rutas = append(rutas, valor)
			}
		}
	}
	return rutas
}

// SinEditor indica si el manejador está en modo solo-runtime.
func (m *Manejador) SinEditor() bool { return m.sinEditor }

// Ficheros lista las rutas embebidas (lo usan la sonda de arranque y los tests).
func (m *Manejador) Ficheros() []string {
	rutas := make([]string, 0, len(m.ficheros))
	for ruta := range m.ficheros {
		rutas = append(rutas, ruta)
	}
	return rutas
}

// ServeHTTP sirve ficheros del build y delega en el router de React las rutas que no
// son ficheros (el panel vive en `/p` y el editor en `/editor/...`).
func (m *Manejador) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		m.texto(w, http.StatusMethodNotAllowed, "método no permitido")
		return
	}

	ruta := path.Clean(r.URL.Path)

	if ruta == "/" {
		if m.sinEditor {
			// Sin editor, la raíz es la tablet: mandarla al login del editor sería
			// mandarla a una puerta que no existe.
			http.Redirect(w, r, "/p", http.StatusFound)
			return
		}
		m.servirIndice(w, r)
		return
	}

	if rec, ok := m.ficheros[ruta]; ok {
		m.servir(w, r, rec, cacheDe(ruta))
		return
	}

	if m.esRutaDeInterfaz(ruta) && !pareceFichero(ruta) {
		m.servirIndice(w, r)
		return
	}

	m.texto(w, http.StatusNotFound, "no encontrado")
}

// esRutaDeInterfaz dice si una ruta desconocida la resuelve el router de React.
//
// Sin editor solo el runtime es una ruta válida: `/editor` y `/login` dejan de existir
// también en el servidor, no solo en el menú.
func (m *Manejador) esRutaDeInterfaz(ruta string) bool {
	if !m.sinEditor {
		return true
	}
	return ruta == "/p" || strings.HasPrefix(ruta, "/p/")
}

// pareceFichero distingue «ruta del panel» de «asset que falta».
//
// Sin esto, un `/assets/index-XXXX.js` que no exista devolvería el HTML del índice con
// tipo text/html, y el navegador fallaría con «expected a JavaScript module»: un error
// que no dice nada sobre lo que pasa de verdad (build incompleto).
func pareceFichero(ruta string) bool {
	return strings.Contains(path.Base(ruta), ".")
}

// cacheDe aplica caché de un año solo a lo que lleva hash en el nombre (Vite lo
// renombra en cada build). El índice y cualquier otro fichero se revalidan siempre.
func cacheDe(ruta string) string {
	if strings.HasPrefix(ruta, "/assets/") {
		return "public, max-age=31536000, immutable"
	}
	return "no-cache"
}

func (m *Manejador) servirIndice(w http.ResponseWriter, r *http.Request) {
	m.servir(w, r, m.indice, "no-cache")
}

func (m *Manejador) servir(w http.ResponseWriter, r *http.Request, rec *recurso, cache string) {
	cabeceras := w.Header()
	cabeceras.Set("ETag", rec.etag)
	cabeceras.Set("Cache-Control", cache)
	cabeceras.Set("Content-Type", rec.tipo)
	cabeceras.Set("X-Content-Type-Options", "nosniff")
	cabeceras.Set("X-Frame-Options", "DENY")
	cabeceras.Set("Referrer-Policy", "same-origin")
	cabeceras.Set("Content-Security-Policy", csp)

	// Una tablet que se recarga sola cada noche no debe bajarse 360 kB de JavaScript
	// que no han cambiado: el ETag ya lo dice.
	if etagCoincide(r.Header.Get("If-None-Match"), rec.etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	cabeceras.Set("Content-Length", strconv.Itoa(len(rec.contenido)))
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(rec.contenido)
}

// etagCoincide entiende la cabecera `If-None-Match`, que puede traer una lista y
// prefijos de debilidad (`W/`). Con `*` el cliente pide cualquiera.
func etagCoincide(cabecera, etag string) bool {
	cabecera = strings.TrimSpace(cabecera)
	if cabecera == "" {
		return false
	}
	if cabecera == "*" {
		return true
	}
	for _, parte := range strings.Split(cabecera, ",") {
		if strings.TrimPrefix(strings.TrimSpace(parte), "W/") == etag {
			return true
		}
	}
	return false
}

func (m *Manejador) texto(w http.ResponseWriter, status int, mensaje string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(mensaje + "\n"))
}
