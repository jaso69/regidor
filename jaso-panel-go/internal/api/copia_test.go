package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"jaso-panel/internal/config"
	"jaso-panel/internal/jasorc"
	"jaso-panel/internal/servers"
)

// sala es un equipo entero: el panel y un jaso-rc que solo sabe dar y recibir la copia.
type sala struct {
	*arnes
	galleta, equipos, control string
	rechaza                   bool
}

func nuevaSala(t *testing.T, equipos string) *sala {
	s := &sala{equipos: equipos}
	jaso := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cuerpo, _ := io.ReadAll(r.Body)
		switch {
		case r.URL.Path != "/ui/system/backup" || r.Header.Get("Authorization") != "Bearer token-"+equipos:
			w.WriteHeader(http.StatusUnauthorized)
		case r.Method == http.MethodGet:
			_, _ = io.WriteString(w, s.equipos)
		case s.rechaza && r.URL.Query().Get("probar") == "":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":"driver desconocido"}`)
		default:
			if r.URL.Query().Get("probar") == "" {
				s.equipos = string(cuerpo)
			}
			_, _ = io.WriteString(w, `{"equipos":2}`)
		}
	}))
	t.Cleanup(jaso.Close)
	u, _ := url.Parse(jaso.URL)
	s.arnes = nuevoArnesAjustado(t, time.Second, func(c *config.Config) {
		c.LocalToken, c.ControlURL, c.ControlToken = "local", u, "token-"+equipos
		c.Secret = bytes.Repeat([]byte(equipos[:1]), 32) // cada equipo, el suyo
	})
	if err := s.app.deps.Servers.AsegurarPropio(jaso.URL, "token-"+equipos, 1); err != nil {
		t.Fatal(err)
	}
	s.control = jaso.URL
	s.galleta = s.entrarConPase()
	return s
}

func (s *sala) propio() string {
	lista, _ := s.app.deps.Servers.List()
	for _, v := range lista {
		if v.BaseURL == s.control {
			return v.ID
		}
	}
	s.t.Fatal("no está el control propio")
	return ""
}

func (s *sala) guardar() string {
	s.t.Helper()
	r, cuerpo := s.pedirCrudo("GET", "/api/backup", "", map[string]string{"Cookie": s.galleta})
	if r.StatusCode != 200 || !strings.HasPrefix(r.Header.Get("Content-Disposition"), `attachment; filename="regidor-`) {
		s.t.Fatalf("guardar = %d %s", r.StatusCode, cuerpo)
	}
	return cuerpo
}

func (s *sala) recuperar(copia, consulta string) (int, string) {
	r, cuerpo := s.pedirCrudo("POST", "/api/backup"+consulta, copia, map[string]string{"Cookie": s.galleta})
	return r.StatusCode, cuerpo
}

func (s *sala) sesion(credencial string) (int, string) {
	r, cuerpo := s.pedirCrudo("GET", "/api/panel/me", "", map[string]string{"Authorization": "Bearer " + credencial})
	return r.StatusCode, cuerpo
}

// foto es lo que hay, para ver que no ha cambiado nada.
func (s *sala) foto() string {
	var b strings.Builder
	for _, c := range []string{"SELECT id||name||base_url FROM servers", "SELECT id||name||doc FROM layouts", "SELECT id||name||COALESCE(credential_sha256,'') FROM panels", "SELECT id||name FROM assets"} {
		filas, err := s.almacen.DB().Query(c + " ORDER BY id")
		if err != nil {
			s.t.Fatal(err)
		}
		for filas.Next() {
			var x string
			_ = filas.Scan(&x)
			b.WriteString(x + "\n")
		}
		_ = filas.Close()
	}
	ficheros, _ := filepath.Glob(filepath.Join(s.app.deps.Config.DataDir, "*", "*"))
	for _, f := range ficheros {
		b.WriteString(filepath.Base(f) + "\n")
	}
	return b.String() + s.equipos
}

func (s *sala) limpia() {
	s.t.Helper()
	// Se borran al acabar de contestar: la respuesta puede llegar un momento antes.
	var quedan []string
	for limite := time.Now().Add(2 * time.Second); time.Now().Before(limite); time.Sleep(5 * time.Millisecond) {
		if quedan, _ = filepath.Glob(filepath.Join(s.app.deps.Config.DataDir, "copia-*")); len(quedan) == 0 {
			return
		}
	}
	s.t.Errorf("se han quedado temporales: %v", quedan)
}

func salaLlena(t *testing.T) (*sala, string, string) {
	a := nuevaSala(t, "a: equipos de la sala")
	if _, err := a.app.deps.Servers.Create(servers.CreateInput{Name: "Auditorio", BaseURL: "http://10.0.0.9", Token: "secreto-del-auditorio"}, 1); err != nil {
		t.Fatal(err)
	}
	imagen, err := a.assets.Create("fondo.png", "image/png", []byte("PNG de fondo"), 1)
	if err != nil {
		t.Fatal(err)
	}
	return a, a.emparejar(layoutDeAula(a.propio()), "Tablet de la pared"), imagen.ID
}

func TestLaCopiaPasaLaSalaAOtroOrdenador(t *testing.T) {
	a, credencial, imagen := salaLlena(t)
	copia := a.guardar()
	a.limpia()
	if strings.Contains(copia, credencial) {
		t.Error("la credencial de la tablet va en la copia")
	}

	b := nuevaSala(t, "b: otra")
	b.emparejar(layoutDeAula(b.propio()), "Tablet que sobra")
	vieja, _ := b.assets.Create("vieja.png", "image/png", []byte("vieja"), 1)
	antes := b.foto()

	codigo, cuerpo := b.recuperar(copia, "?probar=1")
	var r struct {
		Equipos         int
		Mandos, Tablets []string
		Creada          int64
	}
	if err := json.Unmarshal([]byte(cuerpo), &r); err != nil || codigo != 200 || r.Equipos != 2 || len(r.Mandos) != 1 || r.Mandos[0] != "Aula 3" ||
		len(r.Tablets) != 1 || r.Tablets[0] != "Tablet de la pared" || r.Creada == 0 {
		t.Fatalf("probar = %d %s", codigo, cuerpo)
	}
	if b.foto() != antes {
		t.Fatal("probar ha cambiado algo")
	}

	if codigo, cuerpo := b.recuperar(copia, ""); codigo != 200 {
		t.Fatalf("recuperar = %d %s", codigo, cuerpo)
	}
	b.limpia()
	if b.equipos != a.equipos {
		t.Errorf("equipos = %q", b.equipos)
	}
	// La tablet de la pared entra sin volver a conectarla, y con su mando.
	if codigo, cuerpo := b.sesion(credencial); codigo != 200 || !strings.Contains(cuerpo, "Aula 3") {
		t.Errorf("la tablet = %d %s", codigo, cuerpo)
	}
	// El mando apunta al control de este equipo, con el token de este.
	if s, _, err := b.app.deps.Servers.Secrets(a.propio()); err != nil || s.Token != "token-b: otra" || b.propio() != a.propio() {
		t.Errorf("control propio = %+v %v", s, err)
	}
	lista, _ := b.app.deps.Servers.List()
	for _, v := range lista {
		if v.Name == "Auditorio" {
			if s, _, err := b.app.deps.Servers.Secrets(v.ID); err != nil || s.Token != "secreto-del-auditorio" || v.Capability != jasorc.CapabilityUnknown {
				t.Errorf("auditorio = %+v %v", s, err)
			}
		}
	}
	if len(lista) != 2 {
		t.Errorf("servidores = %+v", lista)
	}
	if datos, hay, _ := b.assets.Read(imagen); !hay || string(datos) != "PNG de fondo" {
		t.Errorf("imagen = %q", datos)
	}
	if _, err := os.Stat(filepath.Join(b.app.deps.Config.DataDir, "assets", vieja.ID)); !os.IsNotExist(err) {
		t.Error("la imagen que había sigue en el disco")
	}
	// Y al arrancar otra vez no aparece un segundo control.
	if err := b.app.deps.Servers.AsegurarPropio(b.control, "token-b: otra", 2); err != nil {
		t.Fatal(err)
	}
	if lista, _ := b.app.deps.Servers.List(); len(lista) != 2 {
		t.Errorf("tras arrancar, servidores = %+v", lista)
	}
}

// retocar cambia un fichero de la copia; con cambio nil lo quita.
func retocar(t *testing.T, copia, nombre string, cambio func(string) string) string {
	t.Helper()
	z, err := zip.NewReader(strings.NewReader(copia), int64(len(copia)))
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, f := range z.File {
		r, _ := f.Open()
		datos, _ := io.ReadAll(r)
		texto := string(datos)
		if strings.HasPrefix(f.Name, nombre) {
			if cambio == nil {
				continue
			}
			if nuevo := cambio(texto); nuevo != texto {
				texto = nuevo
			} else {
				t.Fatalf("%s no ha cambiado", nombre)
			}
		}
		x, _ := w.Create(f.Name)
		_, _ = io.WriteString(x, texto)
	}
	_ = w.Close()
	return b.String()
}

func TestUnaCopiaQueNoValeNoTocaNada(t *testing.T) {
	a, credencial, imagen := salaLlena(t)
	copia := a.guardar()
	antes := a.foto()
	cambiar := func(de, por string) func(string) string {
		return func(s string) string { return strings.Replace(s, de, por, 1) }
	}
	for nombre, mala := range map[string]string{
		"cortada":          copia[:len(copia)/2],
		"zip cualquiera":   retocar(t, copia, "copia.json", nil),
		"más nueva":        retocar(t, copia, "copia.json", cambiar(`"version": 1`, `"version": 2`)),
		"sin equipos":      retocar(t, copia, "equipos.yaml", nil),
		"sin una imagen":   retocar(t, copia, "imagenes/", nil),
		"imagen cambiada":  retocar(t, copia, "imagenes/", func(s string) string { return s + "x" }),
		"imagen fuera":     retocar(t, copia, "copia.json", cambiar(imagen, "../../panel.db")),
		"imagen que no es": retocar(t, copia, "copia.json", cambiar("image/png", "text/html")),
		"mando estropeado": retocar(t, copia, "copia.json", cambiar(`"kind": "button"`, `"kind": "bomba"`)),
		"sin su mando":     retocar(t, copia, "copia.json", cambiar(`"mando": "`, `"mando": "x`)),
	} {
		codigo, cuerpo := a.recuperar(mala, "")
		if codigo != http.StatusBadRequest || !strings.Contains(cuerpo, `"error"`) {
			t.Errorf("%s = %d %s", nombre, codigo, cuerpo)
		}
		if a.foto() != antes {
			t.Fatalf("%s ha cambiado algo", nombre)
		}
	}
	// Si jaso-rc la rechaza al final, los mandos y las tablets se quedan como estaban.
	b := nuevaSala(t, "b: otra")
	b.rechaza = true
	otra := b.foto()
	if codigo, cuerpo := b.recuperar(copia, ""); codigo != http.StatusBadRequest || !strings.Contains(cuerpo, "driver desconocido") || b.foto() != otra {
		t.Errorf("rechazada = %d %s", codigo, cuerpo)
	}
	if codigo, _ := a.sesion(credencial); codigo != 200 {
		t.Errorf("la tablet = %d", codigo)
	}
	a.limpia()
	b.limpia()
}

func TestUnaCopiaAntiguaSoloCambiaLosEquipos(t *testing.T) {
	a, credencial, _ := salaLlena(t)
	codigo, cuerpo := a.recuperar("version: 1\n", "")
	if codigo != 200 || !strings.Contains(cuerpo, `"soloEquipos":true`) || a.equipos != "version: 1\n" {
		t.Fatalf("antigua = %d %s", codigo, cuerpo)
	}
	if codigo, _ := a.sesion(credencial); codigo != 200 {
		t.Errorf("la tablet = %d", codigo)
	}
}

func TestLaCopiaPideSesion(t *testing.T) {
	a, _, _ := salaLlena(t)
	for _, m := range []string{"GET", "POST"} {
		if r, _ := a.pedirCrudo(m, "/api/backup", "", nil); r.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s sin sesión = %d", m, r.StatusCode)
		}
	}
	if r, _ := a.pedirCrudo("POST", "/api/backup", "x", map[string]string{"Cookie": a.galleta, "Sec-Fetch-Site": "cross-site"}); r.StatusCode != http.StatusForbidden {
		t.Errorf("desde otra página = %d", r.StatusCode)
	}
}
