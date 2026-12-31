// Package copia guarda y recupera todo lo de una sala en un fichero: los equipos (los da y los
// recibe jaso-rc), los mandos, las tablets y las imágenes.
//
// Es un zip con copia.json, equipos.yaml e imagenes/ID. Lleva las contraseñas de los equipos, y de
// las tablets solo la huella de su credencial: siguen conectadas sin que el fichero sirva de llave.
// La contraseña del editor no va: es de cada ordenador.
package copia

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"jaso-panel/internal/crypto"
	"jaso-panel/internal/layout"
)

const (
	formato = "regidor"
	version = 1

	maxDocumento = 64 << 20
	maxEquipos   = 4 << 20 // lo que admite jaso-rc
	maxImagenes  = 1 << 30
)

// Error es lo que se le puede contar a quien recupera una copia.
type Error struct{ Texto string }

func (e *Error) Error() string { return e.Texto }

func mal(f string, a ...any) error { return &Error{fmt.Sprintf(f, a...)} }

// Control es el jaso-rc de este equipo.
type Control interface {
	Leer(ctx context.Context) ([]byte, error)
	// Poner sustituye sus equipos por los de la copia; con probar solo la comprueba. Dice cuántos son.
	Poner(ctx context.Context, equipos []byte, probar bool) (int, error)
}

type Documento struct {
	Formato    string     `json:"formato"`
	Version    int        `json:"version"`
	Creada     int64      `json:"creada"`
	Programa   string     `json:"programa"`
	Servidores []servidor `json:"servidores"`
	Mandos     []mando    `json:"mandos"`
	Tablets    []tablet   `json:"tablets"`
	Imagenes   []imagen   `json:"imagenes"`
}

type servidor struct {
	ID     string `json:"id"`
	Nombre string `json:"nombre"`
	// Propio es el de la misma máquina: al recuperar, su dirección y su token son los de la nueva.
	Propio   bool   `json:"propio,omitempty"`
	URL      string `json:"url,omitempty"`
	Token    string `json:"token,omitempty"`
	CA       string `json:"ca,omitempty"`
	Insecure bool   `json:"insecure,omitempty"`
}

type mando struct {
	ID          string          `json:"id"`
	Nombre      string          `json:"nombre"`
	Doc         json.RawMessage `json:"doc"`
	Creado      int64           `json:"creado"`
	Actualizado int64           `json:"actualizado"`
}

type tablet struct {
	ID        string  `json:"id"`
	Nombre    string  `json:"nombre"`
	Mando     string  `json:"mando"`
	Huella    *string `json:"huella"`
	Creada    int64   `json:"creada"`
	Conectada *int64  `json:"conectada"`
}

type imagen struct {
	ID     string `json:"id"`
	Nombre string `json:"nombre"`
	Mime   string `json:"mime"`
	SHA256 string `json:"sha256"`
	Creada int64  `json:"creada"`
}

// Resumen es lo que trae una copia.
type Resumen struct {
	Creada  int64    `json:"creada"`
	Equipos int      `json:"equipos"`
	Mandos  []string `json:"mandos"`
	Tablets []string `json:"tablets"`
	// SoloEquipos: una copia de las de antes de la 0.13.0. Los mandos y las tablets no se tocan.
	SoloEquipos bool `json:"soloEquipos"`
}

type Copias struct {
	DB       *sql.DB
	Clave    []byte // la que cifra los tokens de los servidores
	Imagenes string // la carpeta
	Control  Control
	// La dirección y el token del jaso-rc de este equipo.
	URL, Token   string
	Programa     string
	MimeValido   func(string) bool
	MaxPorImagen int64
}

// Guardar escribe la copia. Las imágenes que ya no estén en el disco se quedan fuera.
func (c *Copias) Guardar(ctx context.Context, w io.Writer, ahora int64) error {
	equipos, err := c.Control.Leer(ctx)
	if err != nil {
		return err
	}
	d := Documento{Formato: formato, Version: version, Creada: ahora, Programa: c.Programa}
	if err := c.leerBase(ctx, &d); err != nil {
		return err
	}

	z := zip.NewWriter(w)
	todas := d.Imagenes
	d.Imagenes = nil
	for _, i := range todas {
		datos, err := os.ReadFile(filepath.Join(c.Imagenes, i.ID))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err == nil {
			err = meter(z, "imagenes/"+i.ID, datos)
		}
		if err != nil {
			return err
		}
		d.Imagenes = append(d.Imagenes, i)
	}
	crudo, err := json.MarshalIndent(d, "", " ")
	if err != nil {
		return err
	}
	if err := meter(z, "equipos.yaml", equipos); err != nil {
		return err
	}
	if err := meter(z, "copia.json", crudo); err != nil {
		return err
	}
	return z.Close()
}

func meter(z *zip.Writer, nombre string, datos []byte) error {
	f, err := z.Create(nombre)
	if err == nil {
		_, err = f.Write(datos)
	}
	return err
}

func (c *Copias) leerBase(ctx context.Context, d *Documento) error {
	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	err = filas(tx, `SELECT id, name, base_url, token_enc, COALESCE(ca_cert, ''), insecure FROM servers ORDER BY created_at, id`, func(f *sql.Rows) error {
		var s servidor
		var sellado []byte
		if err := f.Scan(&s.ID, &s.Nombre, &s.URL, &sellado, &s.CA, &s.Insecure); err != nil {
			return err
		}
		if s.URL == c.URL {
			s = servidor{ID: s.ID, Nombre: s.Nombre, Propio: true}
		} else if s.Token, err = crypto.Open(c.Clave, sellado, s.ID); err != nil {
			return fmt.Errorf("servidor %s: %w", s.Nombre, err)
		}
		d.Servidores = append(d.Servidores, s)
		return nil
	})
	if err != nil {
		return err
	}
	err = filas(tx, `SELECT id, name, doc, created_at, updated_at FROM layouts ORDER BY name`, func(f *sql.Rows) error {
		var m mando
		var doc string
		err := f.Scan(&m.ID, &m.Nombre, &doc, &m.Creado, &m.Actualizado)
		m.Doc = layout.Upgrade([]byte(doc))
		d.Mandos = append(d.Mandos, m)
		return err
	})
	if err != nil {
		return err
	}
	err = filas(tx, `SELECT id, name, layout_id, credential_sha256, created_at, paired_at FROM panels ORDER BY name`, func(f *sql.Rows) error {
		var t tablet
		err := f.Scan(&t.ID, &t.Nombre, &t.Mando, &t.Huella, &t.Creada, &t.Conectada)
		d.Tablets = append(d.Tablets, t)
		return err
	})
	if err != nil {
		return err
	}
	return filas(tx, `SELECT id, name, mime, sha256, created_at FROM assets ORDER BY created_at, id`, func(f *sql.Rows) error {
		var i imagen
		err := f.Scan(&i.ID, &i.Nombre, &i.Mime, &i.SHA256, &i.Creada)
		d.Imagenes = append(d.Imagenes, i)
		return err
	})
}

func filas(tx *sql.Tx, consulta string, cada func(*sql.Rows) error) error {
	f, err := tx.Query(consulta)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	for f.Next() {
		if err := cada(f); err != nil {
			return err
		}
	}
	return f.Err()
}

// Recuperar sustituye todo lo que hay por lo de la copia, o no toca nada. Con probar solo la
// comprueba y dice lo que trae.
func (c *Copias) Recuperar(ctx context.Context, fichero string, probar bool) (Resumen, error) {
	z, err := zip.OpenReader(fichero)
	if errors.Is(err, zip.ErrFormat) {
		return c.soloEquipos(ctx, fichero, probar)
	}
	if err != nil {
		return Resumen{}, err
	}
	defer func() { _ = z.Close() }()

	crudo, err := sacar(z, "copia.json", maxDocumento)
	if err != nil {
		return Resumen{}, mal("El fichero no es una copia de Regidor.")
	}
	var d Documento
	if err := json.Unmarshal(crudo, &d); err != nil || d.Formato != formato {
		return Resumen{}, mal("El fichero no es una copia de Regidor.")
	}
	if d.Version != version {
		return Resumen{}, mal("La copia es de una versión más nueva de Regidor (%s). Actualiza este antes de recuperarla.", d.Programa)
	}
	equipos, err := sacar(z, "equipos.yaml", maxEquipos)
	if err != nil {
		return Resumen{}, mal("La copia está incompleta: faltan los equipos.")
	}
	if err := c.comprobar(z, &d); err != nil {
		return Resumen{}, err
	}
	r := Resumen{Creada: d.Creada, Mandos: []string{}, Tablets: []string{}}
	for _, m := range d.Mandos {
		r.Mandos = append(r.Mandos, m.Nombre)
	}
	for _, t := range d.Tablets {
		r.Tablets = append(r.Tablets, t.Nombre)
	}
	if r.Equipos, err = c.Control.Poner(ctx, equipos, true); err != nil || probar {
		return r, err
	}
	return r, c.aplicar(ctx, z, &d, equipos)
}

func (c *Copias) soloEquipos(ctx context.Context, fichero string, probar bool) (Resumen, error) {
	f, err := os.Open(fichero)
	if err != nil {
		return Resumen{}, err
	}
	defer func() { _ = f.Close() }()
	crudo, err := io.ReadAll(io.LimitReader(f, maxEquipos+1))
	if err != nil {
		return Resumen{}, err
	}
	if len(crudo) > maxEquipos {
		return Resumen{}, mal("El fichero no es una copia de Regidor.")
	}
	if bytes.HasPrefix(crudo, []byte("PK")) {
		return Resumen{}, mal("La copia está cortada o estropeada.")
	}
	r := Resumen{SoloEquipos: true, Mandos: []string{}, Tablets: []string{}}
	r.Equipos, err = c.Control.Poner(ctx, crudo, probar)
	return r, err
}

var esID = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// comprobar mira todo lo que se puede mirar antes de tocar nada. Los nombres repetidos y los mandos
// que falten los rechaza la base de datos.
func (c *Copias) comprobar(z *zip.ReadCloser, d *Documento) error {
	propios := 0
	for _, s := range d.Servidores {
		if s.Propio {
			propios++
		}
	}
	if propios != 1 {
		return mal("La copia está estropeada: no dice cuál es el control de la sala.")
	}
	for _, m := range d.Mandos {
		documento, err := layout.Parse(m.Doc)
		if err == nil {
			err = layout.Validar(documento)
		}
		if err != nil {
			return mal("El mando «%s» de la copia está estropeado: %v", m.Nombre, err)
		}
	}
	total := 0
	for _, i := range d.Imagenes {
		// El identificador es el nombre del fichero, y el tipo se le dice tal cual al navegador.
		if !esID.MatchString(i.ID) || !c.MimeValido(i.Mime) {
			return mal("La copia está estropeada: la imagen «%s» no es válida.", i.Nombre)
		}
		datos, err := sacar(z, "imagenes/"+i.ID, c.MaxPorImagen)
		if err != nil || huella(datos) != i.SHA256 {
			return mal("La copia está incompleta: falta la imagen «%s».", i.Nombre)
		}
		if total += len(datos); total > maxImagenes {
			return mal("La copia es demasiado grande.")
		}
	}
	return nil
}

func (c *Copias) aplicar(ctx context.Context, z *zip.ReadCloser, d *Documento, equipos []byte) (err error) {
	// Las imágenes, antes: sobran sin molestar si luego algo falla.
	var puestas []string
	defer func() {
		if err != nil {
			for _, f := range puestas {
				_ = os.Remove(f)
			}
		}
	}()
	for _, i := range d.Imagenes {
		ruta := filepath.Join(c.Imagenes, i.ID)
		if hay, err := os.ReadFile(ruta); err == nil && huella(hay) == i.SHA256 {
			continue
		}
		datos, err := sacar(z, "imagenes/"+i.ID, c.MaxPorImagen)
		if err != nil {
			return err
		}
		if _, err := os.Stat(ruta); errors.Is(err, os.ErrNotExist) {
			puestas = append(puestas, ruta)
		}
		if err := os.WriteFile(ruta, datos, 0o600); err != nil {
			return err
		}
	}

	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var antes []string
	if err := filas(tx, `SELECT id FROM assets`, func(f *sql.Rows) error {
		var id string
		err := f.Scan(&id)
		antes = append(antes, id)
		return err
	}); err != nil {
		return err
	}
	if err := c.escribirBase(tx, d); err != nil {
		return mal("La copia está estropeada: %v", err)
	}
	// Los equipos, lo último antes de cerrar: si jaso-rc no los quiere, aquí no ha cambiado nada.
	if _, err := c.Control.Poner(ctx, equipos, false); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}

	quedan := map[string]bool{}
	for _, i := range d.Imagenes {
		quedan[i.ID] = true
	}
	for _, id := range antes {
		if !quedan[id] {
			_ = os.Remove(filepath.Join(c.Imagenes, id))
		}
	}
	return nil
}

func (c *Copias) escribirBase(tx *sql.Tx, d *Documento) error {
	for _, tabla := range []string{"pairing_codes", "panels", "layouts", "assets", "servers"} {
		if _, err := tx.Exec("DELETE FROM " + tabla); err != nil {
			return err
		}
	}
	for _, s := range d.Servidores {
		if s.Propio {
			s.URL, s.Token = c.URL, c.Token
		}
		sellado, err := crypto.Seal(c.Clave, s.Token, s.ID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(
			`INSERT INTO servers (id, name, base_url, token_enc, ca_cert, insecure, capability, created_at, updated_at)
			 VALUES (?, ?, ?, ?, NULLIF(?, ''), ?, 'unknown', ?, ?)`,
			s.ID, s.Nombre, s.URL, sellado, s.CA, s.Insecure, d.Creada, d.Creada); err != nil {
			return err
		}
	}
	for _, i := range d.Imagenes {
		info, err := os.Stat(filepath.Join(c.Imagenes, i.ID))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO assets (id, name, mime, bytes, sha256, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			i.ID, i.Nombre, i.Mime, info.Size(), i.SHA256, i.Creada); err != nil {
			return err
		}
	}
	for _, m := range d.Mandos {
		if _, err := tx.Exec(`INSERT INTO layouts (id, name, doc, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			m.ID, m.Nombre, string(m.Doc), m.Creado, m.Actualizado); err != nil {
			return err
		}
	}
	for _, t := range d.Tablets {
		if _, err := tx.Exec(`INSERT INTO panels (id, name, layout_id, credential_sha256, created_at, paired_at) VALUES (?, ?, ?, ?, ?, ?)`,
			t.ID, t.Nombre, t.Mando, t.Huella, t.Creada, t.Conectada); err != nil {
			return err
		}
	}
	return nil
}

// sacar lee un fichero de la copia sin pasarse de tope, diga lo que diga el zip que ocupa.
func sacar(z *zip.ReadCloser, nombre string, tope int64) ([]byte, error) {
	f, err := z.Open(nombre)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	datos, err := io.ReadAll(io.LimitReader(f, tope+1))
	if err == nil && int64(len(datos)) > tope {
		err = errors.New("demasiado grande")
	}
	return datos, err
}

func huella(datos []byte) string {
	s := sha256.Sum256(datos)
	return hex.EncodeToString(s[:])
}
