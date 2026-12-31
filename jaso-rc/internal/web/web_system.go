package web

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"time"

	"jaso-rc/internal/backup"
	"jaso-rc/internal/drivers"
)

// maxBackupBytes acota el fichero de copia aceptado al subirlo. Una copia real
// son unas pocas decenas de KB; el límite evita que una subida enorme (o
// equivocada) se lea entera en memoria.
const maxBackupBytes = 4 << 20 // 4 MiB

// systemPage muestra la configuración del sistema y las operaciones de copia y
// reset. El resultado de la última operación llega por query string (patrón
// POST-redirect-GET, como el resto de la UI).
func (s *Server) systemPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	s.render(w, "system.html", map[string]any{
		"Title": "Sistema", "Nav": "system",
		"System": s.sys, "Drivers": drivers.Names(),
		"OK": q.Get("ok"), "Error": q.Get("error"),
	})
}

// systemRedirect vuelve a la página de sistema con el resultado de la operación.
func (s *Server) systemRedirect(w http.ResponseWriter, r *http.Request, okMsg, errMsg string) {
	dest := "/ui/system"
	switch {
	case errMsg != "":
		dest += "?error=" + url.QueryEscape(errMsg)
	case okMsg != "":
		dest += "?ok=" + url.QueryEscape(okMsg)
	}
	http.Redirect(w, r, dest, http.StatusSeeOther)
}

// downloadBackup sirve una copia de seguridad de la configuración editable
// (pasarelas, equipos y catálogo) como fichero YAML descargable.
func (s *Server) downloadBackup(w http.ResponseWriter, r *http.Request) {
	b := backup.Bundle{
		Version:   backup.Version,
		CreatedAt: time.Now().UTC(),
		Gateways:  s.reg.Gateways(),
		Devices:   s.reg.Configs(),
		Macros:    s.reg.Macros(),
		Catalog:   s.cat.Categories(),
	}
	if s.catalogBase != nil && reflect.DeepEqual(b.Catalog, s.catalogBase.Categories()) {
		b.Catalog = nil
	}
	raw, err := backup.Marshal(b)
	if err != nil {
		s.log.Error("copia de seguridad fallida", "error", err)
		s.systemRedirect(w, r, "", err.Error())
		return
	}
	name := backup.Filename(b.CreatedAt)
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	if _, err := w.Write(raw); err != nil {
		s.log.Warn("descarga de copia interrumpida", "error", err)
		return
	}
	s.log.Info("copia de seguridad descargada",
		"fichero", name, "equipos", len(b.Devices), "pasarelas", len(b.Gateways))
}

// restoreBackup sustituye la configuración actual por la de la copia subida.
// La copia se valida entera antes de aplicarse, y pasarelas y equipos entran a
// la vez (Manager.Replace) porque unas dependen de los otros.
func (s *Server) restoreBackup(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBackupBytes)
	if err := r.ParseMultipartForm(maxBackupBytes); err != nil {
		s.systemRedirect(w, r, "", "no se pudo leer el fichero subido: "+err.Error())
		return
	}
	f, _, err := r.FormFile("backup")
	if err != nil {
		s.systemRedirect(w, r, "", "selecciona un fichero de copia")
		return
	}
	defer f.Close()

	raw, err := io.ReadAll(f)
	if err != nil {
		s.systemRedirect(w, r, "", "no se pudo leer el fichero subido: "+err.Error())
		return
	}
	b, err := backup.Parse(raw)
	if err != nil {
		s.log.Warn("restauración rechazada", "error", err)
		s.systemRedirect(w, r, "", "copia no válida: "+err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := s.applyBackup(ctx, b); err != nil {
		s.log.Warn("restauración fallida", "error", err)
		s.systemRedirect(w, r, "", err.Error())
		return
	}
	s.systemRedirect(w, r, pluralized(len(b.Devices), "equipo", "equipos")+" y "+
		pluralized(len(b.Gateways), "pasarela", "pasarelas")+" restaurados desde la copia.", "")
}

// putBackup es la restauración para el panel, que guarda los equipos junto a los mandos y las
// tablets. Con ?probar=1 solo comprueba la copia.
func (s *Server) putBackup(w http.ResponseWriter, r *http.Request) {
	contestar := func(codigo int, cuerpo any) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(codigo)
		_ = json.NewEncoder(w).Encode(cuerpo)
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBackupBytes))
	var b backup.Bundle
	if err == nil {
		b, err = backup.Parse(raw)
	}
	if err == nil && r.URL.Query().Get("probar") == "" {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		err = s.applyBackup(ctx, b)
	}
	if err != nil {
		s.log.Warn("copia rechazada", "error", err)
		contestar(http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	contestar(http.StatusOK, map[string]int{"equipos": len(b.Devices)})
}

// applyBackup pone lo que trae una copia ya validada.
func (s *Server) applyBackup(ctx context.Context, b backup.Bundle) error {
	if err := s.reg.Replace(ctx, b.Gateways, b.Devices, b.Macros); err != nil {
		return fmt.Errorf("no se pudo restaurar: %w", err)
	}
	// Una copia sin catálogo deja el que hay.
	if b.Catalog != nil {
		if err := s.cat.Save(b.Catalog); err != nil {
			return fmt.Errorf("equipos y pasarelas restaurados, pero el catálogo falló: %w", err)
		}
	}
	s.log.Info("copia restaurada",
		"equipos", len(b.Devices), "pasarelas", len(b.Gateways), "categorias", len(b.Catalog))
	return nil
}

// resetSystem borra todos los equipos, pasarelas y macros. El catálogo de
// productos no se toca: es la base de datos de modelos, no la instalación.
func (s *Server) resetSystem(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	before := len(s.reg.List())
	if err := s.reg.Replace(ctx, nil, nil, nil); err != nil {
		s.log.Warn("reset fallido", "error", err)
		s.systemRedirect(w, r, "", "no se pudo resetear: "+err.Error())
		return
	}
	s.log.Warn("sistema reseteado: equipos, pasarelas y macros borrados", "equipos_borrados", before)
	s.systemRedirect(w, r, "Sistema reseteado: no quedan equipos, pasarelas ni macros. El catálogo se ha conservado.", "")
}

// pluralized formatea "1 equipo" / "3 equipos".
func pluralized(n int, singular, plural string) string {
	word := plural
	if n == 1 {
		word = singular
	}
	return strconv.Itoa(n) + " " + word
}
