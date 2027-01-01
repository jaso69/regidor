// Package web sirve la UI de administración: plantillas y assets empotrados en el
// binario (go:embed), consumiendo el registro de equipos y la configuración.
// Comparte puerto con la API (esta se monta bajo /api, la UI bajo / y /ui).
package web

import (
	"context"
	"embed"
	"encoding/json"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"jaso-rc/internal/catalog"
	"jaso-rc/internal/config"
	"jaso-rc/internal/controls"
	"jaso-rc/internal/core"
	"jaso-rc/internal/drivers"
	"jaso-rc/internal/drivers/genericserial"
	"jaso-rc/internal/httpsec"

	"regidor-idioma"
)

//go:embed templates/*.html
var templatesFS embed.FS

//go:embed assets/*
var assetsFS embed.FS

// Server sirve la UI de administración.
type Server struct {
	reg         *core.Manager
	runner      *core.Runner
	cat         *catalog.Store
	sys         config.System
	auth        *httpsec.UIAuth
	log         *slog.Logger
	catalogBase *catalog.Store
	textos      [2]textos // en español y en inglés
}

// textos son las plantillas en un idioma.
type textos struct {
	pages    map[string]*template.Template // cada página: layout + su "content"
	partials *template.Template            // fragmentos HTMX (status-badge, cmd-result)
	loginTpl *template.Template            // página de entrada, sin layout
}

// de son las del idioma en que va esta respuesta.
func (s *Server) de(w http.ResponseWriter) textos {
	if idioma.En(w) {
		return s.textos[1]
	}
	return s.textos[0]
}

// pageFiles son las plantillas de página completas (cada una define "content").
var pageFiles = []string{"devices.html", "device.html", "system.html", "device_form.html", "endpoints.html", "catalog.html", "catalog_form.html", "gateways.html", "gateway_form.html", "macros.html", "macro_form.html"}

// funciones de las plantillas. en: si van en inglés. m: un mensaje o un nombre de los que pone el
// programa. etiqueta: el nombre de un comando para una persona. pasos: los de una macro, como se escriben.
func funciones(en bool) template.FuncMap {
	m := func(s string) string { return s }
	pasos := m
	if en {
		m = idioma.Texto
		pasos = func(s string) string { return esperas.ReplaceAllString(s, "wait:") }
	}
	return template.FuncMap{"en": func() bool { return en }, "m": m, "pasos": pasos,
		"etiqueta": func(c string) string { return m(controls.Label(c)) }}
}

var esperas = regexp.MustCompile(`(?m)^esperar:`)

// New crea el servidor web y pre-compila las plantillas empotradas. Cada página
// se compila una vez (layout + su contenido); no se clona en tiempo de petición,
// porque html/template prohíbe Clone tras la primera ejecución.
func New(reg *core.Manager, runner *core.Runner, cat *catalog.Store, sys config.System, auth *httpsec.UIAuth, log *slog.Logger) (*Server, error) {
	s := &Server{reg: reg, runner: runner, cat: cat, sys: sys, auth: auth, log: log}
	for i := range s.textos {
		var err error
		if s.textos[i], err = compilar(i == 1); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func compilar(en bool) (textos, error) {
	// Base con el layout, que cada página completa con su bloque "content".
	base, err := template.New("layout.html").Funcs(funciones(en)).ParseFS(templatesFS, "templates/layout.html")
	if err != nil {
		return textos{}, err
	}
	pages := make(map[string]*template.Template, len(pageFiles))
	for _, pf := range pageFiles {
		t, err := base.Clone()
		if err != nil {
			return textos{}, err
		}
		// Cada página incluye también los partials compartidos (driver-select,
		// driver-catalog…) para poder invocarlos inline con {{template}}, además de
		// su uso como fragmentos HTMX vía s.partials.
		if _, err := t.ParseFS(templatesFS, "templates/"+pf, "templates/partials.html"); err != nil {
			return textos{}, err
		}
		pages[pf] = t
	}
	partials, err := template.New("partials.html").Funcs(funciones(en)).ParseFS(templatesFS, "templates/partials.html")
	if err != nil {
		return textos{}, err
	}
	loginTpl, err := template.New("login.html").Funcs(funciones(en)).ParseFS(templatesFS, "templates/login.html")
	if err != nil {
		return textos{}, err
	}
	return textos{pages: pages, partials: partials, loginTpl: loginTpl}, nil
}

// WithBaseCatalog dice cuál es el catálogo que trae el programa: mientras no se cambie, no va en las copias.
func (s *Server) WithBaseCatalog(base *catalog.Store) { s.catalogBase = base }

// Public registra las rutas que no exigen sesión: los assets (CSS y JS, que hacen
// falta para pintar la propia página de entrada), la raíz —que solo redirige— y el
// login/logout. Se registran en el mux raíz.
func (s *Server) Public(mux *http.ServeMux) {
	sub, _ := fs.Sub(assetsFS, "assets")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(sub))))
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/ui/devices", http.StatusFound)
	})
	mux.HandleFunc("GET /login", s.loginPage)
	mux.HandleFunc("POST /login", s.login)
	mux.HandleFunc("POST /logout", s.logout)
}

// Routes registra las rutas protegidas de la UI. Se registran en un mux propio que
// el llamante monta bajo /ui envuelto en httpsec.UIAuth.Require, de modo que no se
// pueda añadir aquí una página y olvidarse de la sesión.
func (s *Server) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /ui/devices", s.devicesPage)
	mux.HandleFunc("GET /ui/devices/new", s.newDevicePage)
	mux.HandleFunc("POST /ui/devices", s.createDevice)
	mux.HandleFunc("GET /ui/devices/{id}", s.devicePage)
	mux.HandleFunc("GET /ui/devices/{id}/edit", s.editDevicePage)
	mux.HandleFunc("POST /ui/devices/{id}", s.updateDevice)
	mux.HandleFunc("POST /ui/devices/{id}/delete", s.deleteDevice)
	mux.HandleFunc("GET /ui/devices/{id}/status", s.statusBadge)
	mux.HandleFunc("POST /ui/devices/{id}/commands/{cmd}", s.runCommand)
	mux.HandleFunc("GET /ui/driver-catalog", s.driverCatalog)
	mux.HandleFunc("POST /ui/point-names", s.pointNames)
	mux.HandleFunc("GET /ui/serial-ports", serialPorts)
	mux.HandleFunc("GET /ui/catalog/brands", s.catalogBrands)
	mux.HandleFunc("GET /ui/catalog/models", s.catalogModels)
	mux.HandleFunc("GET /ui/catalog/apply", s.catalogApply)
	// Administración del catálogo (CRUD tipo → marca → modelo).
	mux.HandleFunc("GET /ui/catalog", s.catalogPage)
	mux.HandleFunc("GET /ui/catalog/category/new", s.newCategoryPage)
	mux.HandleFunc("POST /ui/catalog/category", s.saveCategory)
	mux.HandleFunc("GET /ui/catalog/category/{cat}/edit", s.editCategoryPage)
	mux.HandleFunc("POST /ui/catalog/category/{cat}", s.saveCategory)
	mux.HandleFunc("POST /ui/catalog/category/{cat}/delete", s.deleteCategory)
	mux.HandleFunc("GET /ui/catalog/category/{cat}/brand/new", s.newBrandPage)
	mux.HandleFunc("POST /ui/catalog/category/{cat}/brand", s.saveBrand)
	mux.HandleFunc("GET /ui/catalog/category/{cat}/brand/{brand}/edit", s.editBrandPage)
	mux.HandleFunc("POST /ui/catalog/category/{cat}/brand/{brand}", s.saveBrand)
	mux.HandleFunc("POST /ui/catalog/category/{cat}/brand/{brand}/delete", s.deleteBrand)
	mux.HandleFunc("GET /ui/catalog/category/{cat}/brand/{brand}/model/new", s.newModelPage)
	mux.HandleFunc("POST /ui/catalog/category/{cat}/brand/{brand}/model", s.saveModel)
	mux.HandleFunc("GET /ui/catalog/category/{cat}/brand/{brand}/model/{model}/edit", s.editModelPage)
	mux.HandleFunc("POST /ui/catalog/category/{cat}/brand/{brand}/model/{model}", s.saveModel)
	mux.HandleFunc("POST /ui/catalog/category/{cat}/brand/{brand}/model/{model}/delete", s.deleteModel)
	// Pasarelas compartidas (DALI): CRUD que persiste en gateways.yaml.
	mux.HandleFunc("GET /ui/gateways", s.gatewaysPage)
	mux.HandleFunc("GET /ui/gateways/new", s.newGatewayPage)
	mux.HandleFunc("POST /ui/gateways", s.createGateway)
	mux.HandleFunc("GET /ui/gateways/{id}/edit", s.editGatewayPage)
	mux.HandleFunc("POST /ui/gateways/{id}", s.updateGateway)
	mux.HandleFunc("POST /ui/gateways/{id}/delete", s.deleteGateway)
	// Macros: secuencias sobre varios equipos («encender sala»), con su CRUD y el
	// botón de ejecutar, que sondea el estado mientras la secuencia corre.
	mux.HandleFunc("GET /ui/macros", s.macrosPage)
	mux.HandleFunc("GET /ui/macros/new", s.newMacroPage)
	mux.HandleFunc("POST /ui/macros", s.createMacro)
	mux.HandleFunc("GET /ui/macros/{id}/edit", s.editMacroPage)
	mux.HandleFunc("POST /ui/macros/{id}", s.updateMacro)
	mux.HandleFunc("POST /ui/macros/{id}/delete", s.deleteMacro)
	mux.HandleFunc("POST /ui/macros/{id}/run", s.runMacroUI)
	mux.HandleFunc("GET /ui/macros/{id}/status", s.macroStatusUI)
	mux.HandleFunc("GET /ui/endpoints", s.endpointsPage)
	// Sistema: configuración, copia de seguridad (descarga/restauración) y reset.
	mux.HandleFunc("GET /ui/system", s.systemPage)
	mux.HandleFunc("GET /ui/system/backup", s.downloadBackup)
	mux.HandleFunc("PUT /ui/system/backup", s.putBackup)
	mux.HandleFunc("POST /ui/system/restore", s.restoreBackup)
	mux.HandleFunc("POST /ui/system/reset", s.resetSystem)
}

// serialPorts lista los puertos serie para el formulario. Es lo mismo que /api/serial-ports, que
// pide un token: el navegador de quien administra no lo tiene.
func serialPorts(w http.ResponseWriter, _ *http.Request) {
	ports, err := genericserial.ListPorts()
	if err != nil {
		http.Error(w, idioma.Para(w, err.Error()), http.StatusInternalServerError)
		return
	}
	if ports == nil {
		ports = []string{}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"ports": ports})
}

// render ejecuta la página pre-compilada (layout + su "content").
func (s *Server) render(w http.ResponseWriter, page string, data map[string]any) {
	t, ok := s.de(w).pages[page]
	if !ok {
		s.log.Error("render", "error", "página desconocida: "+page)
		http.Error(w, idioma.Para(w, "error de plantilla"), http.StatusInternalServerError)
		return
	}
	// El layout enseña el botón de salir solo si la UI pide contraseña; si no, no
	// hay sesión que cerrar.
	data["LoginEnabled"] = s.auth.Enabled()
	data["Integrated"] = s.sys.UI.Integrated
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := t.ExecuteTemplate(w, "layout", data); err != nil {
		s.log.Error("execute", "error", err)
	}
}

// deviceView es la vista de un equipo para las plantillas. Location resume dónde
// vive: "host:port" para un equipo de red, o "pasarela · destino" para una carga.
type deviceView struct {
	ID       string
	Driver   string
	Host     string
	Port     int
	Gateway  string // no vacío si es una carga DALI
	Location string
	Commands []string
	// Controls son los botones que se pueden probar: los que no piden un valor.
	Controls []controls.Control
}

func toView(d *core.Device) deviceView {
	v := deviceView{
		ID: d.Cfg.ID, Driver: d.Cfg.Driver,
		Host: d.Cfg.Network.Host, Port: d.Cfg.Network.Port,
		Gateway:  d.Cfg.Gateway,
		Commands: d.Commands(),
	}
	for _, c := range controls.Of(d.Cfg.Driver, d.Cfg.Commands, d.Cfg.Labels) {
		if c.Kind == controls.Button {
			v.Controls = append(v.Controls, c)
		} else if c.Mute != nil {
			v.Controls = append(v.Controls, controls.Control{Command: c.Mute.On, Label: "Silenciar " + c.Label},
				controls.Control{Command: c.Mute.Off, Label: "Activar " + c.Label})
		}
	}
	switch {
	case d.Cfg.Gateway != "":
		v.Location = d.Cfg.Gateway + " · " + daliTargetLabel(d.Cfg.Dali)
	case d.Cfg.Network.Transport == "serial":
		v.Location = d.Cfg.Network.SerialPort + " @ " + strconv.Itoa(d.Cfg.Network.Baud)
	default:
		v.Location = d.Cfg.Network.Host + ":" + strconv.Itoa(d.Cfg.Network.Port)
	}
	return v
}

// daliTargetLabel resume la dirección DALI de una carga para la UI.
func daliTargetLabel(s *config.DaliSpec) string {
	switch {
	case s == nil:
		return "?"
	case s.Address != nil:
		return "A" + strconv.Itoa(*s.Address)
	case s.Group != nil:
		return "G" + strconv.Itoa(*s.Group)
	case s.Broadcast:
		return "broadcast"
	default:
		return "?"
	}
}

func (s *Server) devicesPage(w http.ResponseWriter, _ *http.Request) {
	list := s.reg.List()
	views := make([]deviceView, 0, len(list))
	for _, d := range list {
		views = append(views, toView(d))
	}
	s.render(w, "devices.html", map[string]any{
		"Title": "Equipos", "Nav": "devices", "Devices": views,
	})
}

func (s *Server) devicePage(w http.ResponseWriter, r *http.Request) {
	d, ok := s.reg.Get(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	s.render(w, "device.html", map[string]any{
		"Title": d.Cfg.ID, "Nav": "devices", "Device": toView(d),
	})
}

// statusBadge devuelve un fragmento HTML (partial) con el estado del equipo.
func (s *Server) statusBadge(w http.ResponseWriter, r *http.Request) {
	d, ok := s.reg.Get(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	reachable := false
	if st, err := d.Conn.Status(ctx); err == nil {
		if v, ok := st["reachable"].(bool); ok {
			reachable = v
		}
	}
	s.partial(w, "status-badge", map[string]any{"Reachable": reachable})
}

// runCommand ejecuta un comando y devuelve un partial HTML con el resultado.
// toque es lo que se mueve una cámara al probarla.
const toque = 400 * time.Millisecond

func (s *Server) runCommand(w http.ResponseWriter, r *http.Request) {
	id, cmd := r.PathValue("id"), r.PathValue("cmd")
	d, ok := s.reg.Get(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	res, err := d.Conn.Do(ctx, cmd, nil)
	for _, c := range controls.Of(d.Cfg.Driver, d.Cfg.Commands, d.Cfg.Labels) {
		if c.Command == cmd && c.Release != "" {
			// Aquí no hay dedo que se levante: la cámara da un toque y se para.
			time.Sleep(toque)
			if _, parar := d.Conn.Do(ctx, c.Release, nil); err == nil {
				err = parar
			}
		}
	}
	data := map[string]any{"Command": cmd, "OK": err == nil}
	if err != nil {
		data["Error"] = err.Error()
		s.log.Warn("ui comando fallido", "device", id, "command", cmd, "error", err)
	} else {
		data["Raw"] = res.Raw
		s.log.Info("ui comando ejecutado", "device", id, "command", cmd)
	}
	s.partial(w, "cmd-result", data)
}

// driverCatalog devuelve un fragmento con los comandos conocidos del driver
// indicado, para que el formulario los ofrezca como botones. Si el driver no
// publica catálogo, devuelve un fragmento vacío.
func (s *Server) driverCatalog(w http.ResponseWriter, r *http.Request) {
	driver := r.URL.Query().Get("driver")
	s.partial(w, "driver-catalog", catalogData(driver, drivers.Catalog(driver), deInicio(driver)))
}

func (s *Server) partial(w http.ResponseWriter, name string, data map[string]any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.de(w).partials.ExecuteTemplate(w, name, data); err != nil {
		s.log.Error("partial", "error", err)
	}
}
