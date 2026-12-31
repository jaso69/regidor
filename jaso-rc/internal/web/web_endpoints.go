package web

import (
	"net/http"

	"jaso-rc/internal/config"
	"jaso-rc/internal/core"
)

// apiEndpoint describe una ruta HTTP publicada para consumo externo.
type apiEndpoint struct {
	Methods []string // métodos admitidos, p. ej. ["POST", "GET"]
	Path    string   // ruta relativa, p. ej. /api/devices/proyector/commands/on
	Desc    string   // para qué sirve
	Command bool     // true si es un endpoint de ejecución de comando
}

// deviceEndpoints agrupa las rutas generadas por un equipo concreto.
type deviceEndpoints struct {
	ID        string
	Driver    string
	Endpoints []apiEndpoint
}

// buildDeviceEndpoints genera las rutas que expone un equipo: detalle, estado y
// una por cada comando configurado. Refleja lo que registra internal/api.
func buildDeviceEndpoints(d *core.Device) deviceEndpoints {
	id := d.Cfg.ID
	eps := []apiEndpoint{
		{Methods: []string{"GET"}, Path: "/api/devices/" + id, Desc: "Detalle del equipo"},
		{Methods: []string{"GET"}, Path: "/api/devices/" + id + "/status", Desc: "Estado en vivo (encendido, entrada…)"},
	}
	for _, cmd := range d.Commands() {
		eps = append(eps, apiEndpoint{
			Methods: []string{"POST", "GET"},
			Path:    "/api/devices/" + id + "/commands/" + cmd,
			Desc:    "Ejecutar comando «" + cmd + "»",
			Command: true,
		})
	}
	return deviceEndpoints{ID: id, Driver: d.Cfg.Driver, Endpoints: eps}
}

// globalEndpoints son las rutas de la API que no dependen de un equipo concreto.
var globalEndpoints = []apiEndpoint{
	{Methods: []string{"GET"}, Path: "/api/devices", Desc: "Lista de todos los equipos"},
	{Methods: []string{"GET"}, Path: "/api/macros", Desc: "Lista de macros, con el estado de su última ejecución"},
	{Methods: []string{"GET"}, Path: "/api/runs/{id}", Desc: "Detalle de una ejecución de macro"},
	{Methods: []string{"GET"}, Path: "/health", Desc: "Comprobación de salud del sistema"},
}

// macroEndpoints agrupa las rutas que expone una macro.
type macroEndpoints struct {
	ID        string
	Name      string
	Endpoints []apiEndpoint
}

// buildMacroEndpoints genera las rutas de una macro: dispararla y consultar cómo
// fue. Refleja lo que registra internal/api.
func buildMacroEndpoints(m config.Macro) macroEndpoints {
	id := m.ID
	return macroEndpoints{ID: id, Name: m.Label(), Endpoints: []apiEndpoint{
		{
			Methods: []string{"POST", "GET"},
			Path:    "/api/macros/" + id + "/run",
			Desc:    "Ejecutar «" + m.Label() + "» (responde 202 al instante; la secuencia sigue en segundo plano)",
			Command: true,
		},
		{Methods: []string{"GET"}, Path: "/api/macros/" + id + "/status", Desc: "Cómo va (o cómo fue) la última ejecución"},
		{Methods: []string{"GET"}, Path: "/api/macros/" + id, Desc: "Definición de la macro (sus pasos)"},
	}}
}

// endpointsPage muestra todas las rutas HTTP generadas automáticamente a partir
// de los equipos configurados: la API que puede consumir cualquier software
// externo (paneles táctiles, webs, otros sistemas de control) sin recompilar.
func (s *Server) endpointsPage(w http.ResponseWriter, r *http.Request) {
	list := s.reg.List()
	devs := make([]deviceEndpoints, 0, len(list))
	total := len(globalEndpoints)
	for _, d := range list {
		de := buildDeviceEndpoints(d)
		total += len(de.Endpoints)
		devs = append(devs, de)
	}
	macros := s.reg.Macros()
	macs := make([]macroEndpoints, 0, len(macros))
	for _, m := range macros {
		me := buildMacroEndpoints(m)
		total += len(me.Endpoints)
		macs = append(macs, me)
	}
	s.render(w, "endpoints.html", map[string]any{
		"Title":   "Endpoints",
		"Nav":     "endpoints",
		"BaseURL": "http://" + r.Host,
		"Global":  globalEndpoints,
		"Devices": devs,
		"Macros":  macs,
		"Total":   total,
	})
}
