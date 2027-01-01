package web

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"jaso-rc/internal/config"
	"jaso-rc/internal/drivers"
	"jaso-rc/internal/drivers/daliload"
	"jaso-rc/internal/drivers/genericserial"
	"jaso-rc/internal/drivers/lgsignage"
	"jaso-rc/internal/drivers/philipssicp"
	"jaso-rc/internal/drivers/samsungmdc"

	"regidor-idioma"
)

// driverOption es una opción del selector de driver del formulario, con el "tipo"
// (network|serial|dali) que decide qué campos muestra la UI para ese driver y si
// ese driver direcciona el equipo con un Display/Monitor ID.
type driverOption struct {
	Name          string
	Kind          string
	UsesMonitorID bool
}

// driverUsesMonitorID indica si un driver direcciona el equipo con un ID además
// de host/puerto (el Monitor ID de Philips SICP, el Display ID de Samsung MDC).
// Es un eje aparte de driverKind: pjlink, philips-sicp y samsung-mdc son los tres
// de tipo "network", pero solo dos usan ID.
func driverUsesMonitorID(name string) bool {
	switch name {
	case philipssicp.Name, samsungmdc.Name, lgsignage.Name:
		return true
	default:
		return false
	}
}

// driverKind clasifica un driver por el tipo de campos que necesita el formulario:
// "serial" (RS-232), "dali" (carga sobre una pasarela) o "network" (host/puerto,
// el caso por defecto). Es la pieza que hace del driver el único control que
// organiza el formulario, en vez de desplegables separados de pasarela/transporte.
func driverKind(name string) string {
	switch name {
	case genericserial.Name:
		return "serial"
	case daliload.Name:
		return "dali"
	default:
		return "network"
	}
}

// driverOptions arma la lista ordenada de opciones del selector de driver: los
// drivers registrados más, si hay alguna pasarela configurada, la opción "dali-load"
// (carga DALI). dali-load no es un driver registrado (drivers.Names()) sino un modo
// que el núcleo activa cuando el equipo referencia una pasarela; aquí se ofrece como
// una opción más para que la lógica DALI viva dentro del selector de driver.
func driverOptions(hasGateways bool) []driverOption {
	names := sortedDrivers()
	opts := make([]driverOption, 0, len(names)+1)
	for _, n := range names {
		opts = append(opts, driverOption{Name: n, Kind: driverKind(n), UsesMonitorID: driverUsesMonitorID(n)})
	}
	if hasGateways {
		opts = append(opts, driverOption{Name: daliload.Name, Kind: "dali"})
	}
	sort.Slice(opts, func(i, j int) bool { return opts[i].Name < opts[j].Name })
	return opts
}

// newDevicePage muestra el formulario de alta vacío.
func (s *Server) newDevicePage(w http.ResponseWriter, _ *http.Request) {
	form := config.Device{Network: config.Network{Transport: "tcp", TimeoutMS: 2000}}
	s.renderForm(w, form, "", true, "")
}

// editDevicePage muestra el formulario relleno con un equipo existente.
func (s *Server) editDevicePage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	cfg, ok := s.findConfig(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	s.renderForm(w, cfg, commandsToText(cfg.Commands), false, "")
}

// createDevice procesa el alta de un equipo nuevo.
func (s *Server) createDevice(w http.ResponseWriter, r *http.Request) {
	form, cmdsText, err := parseDeviceForm(r)
	if err != nil {
		s.renderForm(w, form, cmdsText, true, err.Error())
		return
	}
	if _, exists := s.findConfig(form.ID); exists {
		s.renderForm(w, form, cmdsText, true, "ya existe un equipo con id "+form.ID)
		return
	}
	next := append(s.reg.Configs(), form)
	if err := s.apply(r, next); err != nil {
		s.renderForm(w, form, cmdsText, true, err.Error())
		return
	}
	http.Redirect(w, r, "/ui/devices/"+form.ID, http.StatusSeeOther)
}

// updateDevice procesa la edición de un equipo existente (el id no cambia).
func (s *Server) updateDevice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	form, cmdsText, err := parseDeviceForm(r)
	if err != nil {
		s.renderForm(w, form, cmdsText, false, err.Error())
		return
	}
	form.ID = id // el id no se edita
	next := s.reg.Configs()
	found := false
	for i := range next {
		if next[i].ID == id {
			preserveUnmanaged(next[i], &form)
			next[i] = form
			found = true
			break
		}
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	if err := s.apply(r, next); err != nil {
		s.renderForm(w, form, cmdsText, false, err.Error())
		return
	}
	http.Redirect(w, r, "/ui/devices/"+id, http.StatusSeeOther)
}

// deleteDevice elimina un equipo y recarga.
func (s *Server) deleteDevice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	current := s.reg.Configs()
	next := make([]config.Device, 0, len(current))
	for _, d := range current {
		if d.ID != id {
			next = append(next, d)
		}
	}
	if len(next) == len(current) {
		http.NotFound(w, r)
		return
	}
	if err := s.apply(r, next); err != nil {
		http.Error(w, idioma.Para(w, err.Error()), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/ui/devices", http.StatusSeeOther)
}

// apply persiste y recarga con un timeout acotado.
func (s *Server) apply(r *http.Request, cfgs []config.Device) error {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := s.reg.Apply(ctx, cfgs); err != nil {
		s.log.Warn("guardado de config fallido", "error", err)
		return err
	}
	s.log.Info("configuración actualizada", "equipos", len(cfgs))
	return nil
}

// renderForm pinta el formulario de alta/edición.
func (s *Server) renderForm(w http.ResponseWriter, form config.Device, cmdsText string, isNew bool, errMsg string) {
	action := "/ui/devices"
	if !isNew {
		action = "/ui/devices/" + form.ID
	}
	elegidos, resto := separarElementos(form.Driver, form.Commands, form.Labels)
	if conCuadricula(form.Driver) || (cmdsText == "" && len(form.Commands) > 0) {
		cmdsText = commandsToText(resto)
	}
	mode, val := daliFormFields(form.Dali)
	gws := gatewayIDs(s.reg.Gateways())
	opts := driverOptions(len(gws) > 0)
	// Driver preseleccionado: el del equipo (edición) o el primero de la lista
	// (alta). Sirve para pintar sus chips de comandos ya en la carga inicial.
	selDriver := form.Driver
	if selDriver == "" && len(opts) > 0 {
		selDriver = opts[0].Name
		elegidos = deInicio(selDriver)
	}
	s.render(w, "device_form.html", map[string]any{
		"Title": "Editar equipo", "Nav": "devices",
		"Form": form, "CommandsText": cmdsText, "IsNew": isNew,
		"Action": action, "Error": errMsg,
		"DriverOptions":  opts,
		"DriverSelected": selDriver,
		"DriverOOB":      false,
		"InitialCatalog": catalogData(selDriver, drivers.Catalog(selDriver), elegidos),
		"Categories":     s.cat.Categories(),
		"Gateways":       gws,
		"DaliMode":       mode, "DaliValue": val,
	})
}

// preserveUnmanaged copia de la config vigente los campos de red que el
// formulario no muestra ni envía (p. ej. la credencial). Sin esto, editar
// cualquier equipo desde la UI los borraría de devices.yaml, porque
// parseDeviceForm solo puede construir lo que hay en el formulario.
// No aplica a las cargas DALI: viven en la pasarela y no tienen red propia.
//
// El monitor id es un caso mixto: el formulario sí lo gestiona, pero solo para
// los drivers que lo usan (ver driverUsesMonitorID). Para los demás se conserva
// el que hubiera, para no perderlo al editar un equipo desde la UI.
func preserveUnmanaged(prev config.Device, next *config.Device) {
	if next.Gateway != "" {
		return
	}
	// La contraseña no se devuelve al navegador: en blanco es que no se cambia.
	if next.Network.Password == "" {
		next.Network.Password = prev.Network.Password
	}
	if !driverUsesMonitorID(next.Driver) {
		next.Network.MonitorID = prev.Network.MonitorID
	}
	// La sesión persistente sí viaja en el formulario (campo oculto), pero solo
	// para los equipos de red: en los serie se conserva la que hubiera.
	if driverKind(next.Driver) != "network" {
		next.Network.Persistent = prev.Network.Persistent
	}
}

// gatewayIDs devuelve los ids de pasarela (ordenados) para el selector del form.
func gatewayIDs(gws []config.Gateway) []string {
	ids := make([]string, 0, len(gws))
	for _, g := range gws {
		ids = append(ids, g.ID)
	}
	sort.Strings(ids)
	return ids
}

// daliFormFields traduce una DaliSpec al par (modo, valor) que pinta el form.
func daliFormFields(s *config.DaliSpec) (mode string, value int) {
	switch {
	case s == nil:
		return "address", 0
	case s.Group != nil:
		return "group", *s.Group
	case s.Broadcast:
		return "broadcast", 0
	case s.Address != nil:
		return "address", *s.Address
	default:
		return "address", 0
	}
}

func (s *Server) findConfig(id string) (config.Device, bool) {
	for _, d := range s.reg.Configs() {
		if d.ID == id {
			return d, true
		}
	}
	return config.Device{}, false
}

// parseDeviceForm construye un config.Device a partir del formulario enviado. El
// driver decide qué campos aplican: dali-load (carga sobre pasarela), un driver
// serie (RS-232) o un equipo de red directo. La validación de rangos la hace
// config.ValidateDevices/ValidateBundle.
func parseDeviceForm(r *http.Request) (config.Device, string, error) {
	if err := r.ParseForm(); err != nil {
		return config.Device{}, "", err
	}
	cmdsText := r.FormValue("commands")
	driver := strings.TrimSpace(r.FormValue("driver"))
	d := config.Device{
		ID:       strings.TrimSpace(r.FormValue("id")),
		Driver:   driver,
		Commands: parseCommands(cmdsText),
	}

	switch {
	case driver == daliload.Name:
		// Carga DALI: vive en la pasarela elegida; no tiene red propia. La
		// dirección DALI se construye desde modo + valor.
		d.Gateway = strings.TrimSpace(r.FormValue("gateway"))
		spec, err := parseDaliFields(r)
		if err != nil {
			return d, cmdsText, err
		}
		d.Dali = spec
	case driverKind(driver) == "serial":
		// Equipo serie (RS-232): el transporte lo deriva el driver, no el usuario.
		d.Network = config.Network{
			Transport:  "serial",
			SerialPort: strings.TrimSpace(r.FormValue("serial_port")),
			Parity:     strings.TrimSpace(r.FormValue("parity")),
		}
		for _, f := range []struct {
			name string
			dst  *int
		}{
			{"baud", &d.Network.Baud},
			{"data_bits", &d.Network.DataBits},
			{"stop_bits", &d.Network.StopBits},
			{"timeout_ms", &d.Network.TimeoutMS},
		} {
			if err := atoiField(r, f.name, f.dst); err != nil {
				return d, cmdsText, err
			}
		}
	default:
		// Equipo de red directo (tcp/udp): host, puerto, transporte y timeout.
		// persistent viaja en un campo oculto que fija el catálogo al elegir
		// modelo: es una propiedad del protocolo del producto, no del despliegue.
		d.Network = config.Network{
			Host:       strings.TrimSpace(r.FormValue("host")),
			Transport:  strings.TrimSpace(r.FormValue("transport")),
			Persistent: r.FormValue("persistent") != "",
			Password:   strings.TrimSpace(r.FormValue("password")),
		}
		for _, f := range []struct {
			name string
			dst  *int
		}{
			{"port", &d.Network.Port},
			{"timeout_ms", &d.Network.TimeoutMS},
		} {
			if err := atoiField(r, f.name, f.dst); err != nil {
				return d, cmdsText, err
			}
		}
		// El id de display solo lo gestiona el formulario para los drivers que lo
		// usan; en el resto lo conserva preserveUnmanaged.
		if driverUsesMonitorID(driver) {
			if err := atoiField(r, "monitor_id", &d.Network.MonitorID); err != nil {
				return d, cmdsText, err
			}
		}
	}
	return d, cmdsText, ponerElementos(r, &d)
}

// atoiField lee un campo entero opcional del formulario en *dst. Si el campo está
// vacío no toca *dst; si no es un número, devuelve error.
func atoiField(r *http.Request, name string, dst *int) error {
	v := strings.TrimSpace(r.FormValue(name))
	if v == "" {
		return nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return err
	}
	*dst = n
	return nil
}

// parseDaliFields construye la DaliSpec desde el modo (address/group/broadcast) y
// el valor numérico del formulario.
func parseDaliFields(r *http.Request) (*config.DaliSpec, error) {
	mode := strings.TrimSpace(r.FormValue("dali_mode"))
	if mode == "broadcast" {
		return &config.DaliSpec{Broadcast: true}, nil
	}
	n := 0
	if v := strings.TrimSpace(r.FormValue("dali_value")); v != "" {
		parsed, err := strconv.Atoi(v)
		if err != nil {
			return nil, err
		}
		n = parsed
	}
	switch mode {
	case "group":
		return &config.DaliSpec{Group: &n}, nil
	default: // address
		return &config.DaliSpec{Address: &n}, nil
	}
}

// parseCommands convierte el textarea en el mapa de comandos. Cada línea es
// "nombre: valor", o solo "valor" (sin ':') para enviar una cadena cruda usándola
// a la vez como nombre. Interpreta los escapes \r \n \t que necesitan los equipos.
func parseCommands(text string) map[string]string {
	cmds := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		name, val, ok := strings.Cut(line, ":")
		if !ok {
			// Sin ':' → la línea entera es a la vez el nombre del comando y la
			// cadena cruda a enviar (p. ej. "MUTE\r").
			cmds[trimmed] = unescape(trimmed)
			continue
		}
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		cmds[name] = unescape(strings.TrimSpace(val))
	}
	return cmds
}

// commandsToText hace la conversión inversa para rellenar el formulario, con los
// comandos ordenados para una salida estable.
func commandsToText(cmds map[string]string) string {
	names := make([]string, 0, len(cmds))
	for n := range cmds {
		names = append(names, n)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, n := range names {
		b.WriteString(n)
		b.WriteString(": ")
		b.WriteString(escape(cmds[n]))
		b.WriteString("\n")
	}
	return b.String()
}

var unescaper = strings.NewReplacer(`\r`, "\r", `\n`, "\n", `\t`, "\t")
var escaper = strings.NewReplacer("\r", `\r`, "\n", `\n`, "\t", `\t`)

func unescape(s string) string { return unescaper.Replace(s) }
func escape(s string) string   { return escaper.Replace(s) }

func sortedDrivers() []string {
	names := drivers.Names()
	sort.Strings(names)
	return names
}
