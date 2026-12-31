package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"jaso-panel/internal/copia"
	"jaso-panel/internal/server"
)

// maxCopia: los mandos ocupan poco; lo que abulta son las imágenes.
const maxCopia = 512 << 20

func (a *App) copias() *copia.Copias {
	c := a.deps.Config
	return &copia.Copias{
		DB: a.deps.Store.DB(), Clave: c.Secret, Imagenes: filepath.Join(c.DataDir, "assets"),
		Control: controlPropio{c.ControlURL.String(), c.ControlToken},
		// Como la guarda el repositorio de servidores.
		URL: strings.TrimRight(c.ControlURL.String(), "/"), Token: c.ControlToken,
		Programa:     server.Version,
		MimeValido:   func(m string) bool { _, si := tiposAdmitidos[m]; return si },
		MaxPorImagen: MaxAssetBytes,
	}
}

// guardarCopia la hace entera antes de mandarla: un fichero a medias parecería una copia.
func (a *App) guardarCopia(w http.ResponseWriter, r *http.Request) {
	f, err := a.temporal()
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	defer borrar(f)
	ahora := time.Now()
	if err := a.copias().Guardar(r.Context(), f, ahora.UnixMilli()); err != nil {
		a.fallaCopia(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="regidor-`+ahora.Format("2006-01-02-1504")+`.copia"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", time.Time{}, f)
	a.deps.Log.Info("copia de seguridad guardada")
}

// recuperarCopia la recibe como cuerpo. Con ?probar=1 dice lo que trae, sin tocar nada.
func (a *App) recuperarCopia(w http.ResponseWriter, r *http.Request) {
	f, err := a.temporal()
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	defer borrar(f)
	if _, err := io.Copy(f, http.MaxBytesReader(w, r.Body, maxCopia)); err != nil {
		escribirError(w, http.StatusBadRequest, "No se ha podido leer el fichero.")
		return
	}
	probar := r.URL.Query().Get("probar") != ""
	// Empezada, se acaba aunque cierren la ventana.
	ctx, cancelar := context.WithTimeout(context.WithoutCancel(r.Context()), time.Minute)
	defer cancelar()
	resumen, err := a.copias().Recuperar(ctx, f.Name(), probar)
	if err != nil {
		a.fallaCopia(w, err)
		return
	}
	if !probar {
		a.deps.Registry.CloseAll() // los clientes y la lista de equipos de antes
		a.deps.Log.Info("copia recuperada", "equipos", resumen.Equipos, "mandos", len(resumen.Mandos), "tablets", len(resumen.Tablets))
	}
	escribirJSON(w, http.StatusOK, resumen)
}

func (a *App) fallaCopia(w http.ResponseWriter, err error) {
	var contable *copia.Error
	if errors.As(err, &contable) {
		escribirError(w, http.StatusBadRequest, contable.Texto)
		return
	}
	a.errorInterno(w, err)
}

func (a *App) temporal() (*os.File, error) {
	return os.CreateTemp(a.deps.Config.DataDir, "copia-*.tmp")
}

func borrar(f *os.File) {
	_ = f.Close()
	_ = os.Remove(f.Name())
}

// controlPropio es jaso-rc visto por la copia.
type controlPropio struct{ url, token string }

func (c controlPropio) Leer(ctx context.Context) ([]byte, error) {
	codigo, cuerpo, err := c.pedir(ctx, http.MethodGet, "", nil)
	if err == nil && codigo != http.StatusOK {
		err = fmt.Errorf("jaso-rc no da la copia de los equipos: %d", codigo)
	}
	return cuerpo, err
}

func (c controlPropio) Poner(ctx context.Context, equipos []byte, probar bool) (int, error) {
	consulta := ""
	if probar {
		consulta = "?probar=1"
	}
	codigo, cuerpo, err := c.pedir(ctx, http.MethodPut, consulta, equipos)
	if err != nil {
		return 0, err
	}
	var d struct {
		Equipos int    `json:"equipos"`
		Error   string `json:"error"`
	}
	if err := json.Unmarshal(cuerpo, &d); err != nil {
		return 0, fmt.Errorf("jaso-rc contesta %d a la copia", codigo)
	}
	if codigo != http.StatusOK {
		return 0, &copia.Error{Texto: "Los equipos de la copia no valen: " + d.Error}
	}
	return d.Equipos, nil
}

func (c controlPropio) pedir(ctx context.Context, metodo, consulta string, cuerpo []byte) (int, []byte, error) {
	p, err := http.NewRequestWithContext(ctx, metodo, strings.TrimRight(c.url, "/")+"/ui/system/backup"+consulta, bytes.NewReader(cuerpo))
	if err != nil {
		return 0, nil, err
	}
	p.Header.Set("Authorization", "Bearer "+c.token)
	cliente := http.Client{Timeout: 40 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := cliente.Do(p)
	if err != nil {
		return 0, nil, &copia.Error{Texto: "El control de los equipos no responde. Prueba otra vez dentro de unos segundos."}
	}
	defer func() { _ = r.Body.Close() }()
	datos, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	return r.StatusCode, datos, err
}
