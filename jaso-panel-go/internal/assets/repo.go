// Package assets guarda las imágenes subidas: los metadatos en SQLite y los bytes en disco.
//
// Espejo de `apps/server/src/assets/repo.ts`. Los bytes viven en `dataDir/assets/<id>` y no
// en la base de datos, para que la base se mantenga pequeña y una imagen se pueda servir sin
// cargar toda la tabla.
package assets

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"jaso-panel/internal/layout"
	"jaso-panel/internal/layouts"
	"jaso-panel/internal/store"
)

// GraceMs: un asset huérfano subido hace menos de esto no se recoge.
//
// Entre subir la imagen y guardar el layout que la usa pasa un rato, y borrarla en medio
// dejaría al editor apuntando a un 404.
const GraceMs int64 = 60 * 60 * 1000

// View es un asset sin sus bytes: lo que se le enseña a un navegador o al editor.
type View struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Mime      string `json:"mime"`
	Bytes     int    `json:"bytes"`
	SHA256    string `json:"sha256"`
	CreatedAt int64  `json:"createdAt"`
}

// Repo es el acceso a la tabla `assets` y a los ficheros.
type Repo struct {
	db  *sql.DB
	dir string
}

// NewRepo prepara el repositorio y su directorio de ficheros (0700: son datos del cliente).
func NewRepo(almacen *store.Store, dataDir string) (*Repo, error) {
	dir := filepath.Join(dataDir, "assets")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("no se pudo crear el directorio de assets %s: %w", dir, err)
	}
	return &Repo{db: almacen.DB(), dir: dir}, nil
}

// List devuelve los assets más recientes primero.
func (r *Repo) List() ([]View, error) {
	filas, err := r.db.Query(
		`SELECT id, name, mime, bytes, sha256, created_at FROM assets ORDER BY created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("no se pudieron listar los assets: %w", err)
	}
	defer func() { _ = filas.Close() }()

	vistas := []View{}
	for filas.Next() {
		var v View
		if err := filas.Scan(&v.ID, &v.Name, &v.Mime, &v.Bytes, &v.SHA256, &v.CreatedAt); err != nil {
			return nil, err
		}
		vistas = append(vistas, v)
	}
	return vistas, filas.Err()
}

// Get devuelve los metadatos, o `false` si no existe.
func (r *Repo) Get(id string) (View, bool, error) {
	var v View
	err := r.db.QueryRow(
		`SELECT id, name, mime, bytes, sha256, created_at FROM assets WHERE id = ?`, id).
		Scan(&v.ID, &v.Name, &v.Mime, &v.Bytes, &v.SHA256, &v.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return View{}, false, nil
	}
	if err != nil {
		return View{}, false, err
	}
	return v, true, nil
}

// Read devuelve los bytes, o `false` si el asset no existe o el fichero desapareció del disco.
func (r *Repo) Read(id string) ([]byte, bool, error) {
	if _, existe, err := r.Get(id); err != nil || !existe {
		return nil, false, err
	}
	datos, err := os.ReadFile(filepath.Join(r.dir, id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return datos, true, nil
}

// Create guarda una imagen. Deduplica por CONTENIDO: subir dos veces la misma imagen devuelve
// el asset que ya existía (mismo id) sin escribir otro fichero, así un `assetId` es estable.
func (r *Repo) Create(nombre, mime string, datos []byte, ahora int64) (View, error) {
	suma := sha256.Sum256(datos)
	huella := hex.EncodeToString(suma[:])

	if existente, hay, err := r.porHuella(huella); err != nil {
		return View{}, err
	} else if hay {
		return existente, nil
	}

	id, err := store.NuevoID()
	if err != nil {
		return View{}, err
	}
	ruta := filepath.Join(r.dir, id)
	if err := os.WriteFile(ruta, datos, 0o600); err != nil {
		return View{}, fmt.Errorf("no se pudo escribir la imagen: %w", err)
	}
	if _, err := r.db.Exec(
		`INSERT INTO assets (id, name, mime, bytes, sha256, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		id, nombre, mime, len(datos), huella, ahora); err != nil {
		// Si la fila no entra, el fichero tampoco debe quedarse: sería un huérfano invisible.
		_ = os.Remove(ruta)
		return View{}, fmt.Errorf("no se pudo guardar el asset: %w", err)
	}

	vista, _, err := r.Get(id)
	return vista, err
}

// Delete borra la fila y su fichero. Devuelve `false` si no existía.
func (r *Repo) Delete(id string) (bool, error) {
	res, err := r.db.Exec(`DELETE FROM assets WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	filas, err := res.RowsAffected()
	if err != nil || filas == 0 {
		return false, err
	}
	_ = os.Remove(filepath.Join(r.dir, id))
	return true, nil
}

// CollectGarbage borra los assets que ningún layout referencia y que llevan más de `graciaMs`
// subidos. Devuelve cuántos quitó. La ventana de gracia protege una imagen recién subida que
// aún no se ha guardado en ningún layout.
func (r *Repo) CollectGarbage(referenciados map[string]bool, graciaMs, ahora int64) (int, error) {
	lista, err := r.List()
	if err != nil {
		return 0, err
	}

	quitados := 0
	for _, asset := range lista {
		if referenciados[asset.ID] {
			continue
		}
		if ahora-asset.CreatedAt < graciaMs {
			continue
		}
		borrado, err := r.Delete(asset.ID)
		if err != nil {
			return quitados, err
		}
		if borrado {
			quitados++
		}
	}
	return quitados, nil
}

func (r *Repo) porHuella(huella string) (View, bool, error) {
	var v View
	err := r.db.QueryRow(
		`SELECT id, name, mime, bytes, sha256, created_at FROM assets WHERE sha256 = ?`, huella).
		Scan(&v.ID, &v.Name, &v.Mime, &v.Bytes, &v.SHA256, &v.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return View{}, false, nil
	}
	if err != nil {
		return View{}, false, err
	}
	return v, true, nil
}

// ReferencedIDs son todos los assets que cualquier layout guardado referencia. Alimenta la
// recogida de huérfanos: un asset nuevo que no pase por aquí se borraría por error.
func ReferencedIDs(repositorio *layouts.Repo) (map[string]bool, error) {
	lista, err := repositorio.List()
	if err != nil {
		return nil, err
	}

	referenciados := map[string]bool{}
	for _, registro := range lista {
		var documento layout.Layout
		if err := json.Unmarshal(registro.Layout, &documento); err != nil {
			// Un layout ilegible no debe hacer que se borre lo que quizá usa.
			continue
		}
		for _, id := range layout.AssetIDsOf(documento) {
			referenciados[id] = true
		}
	}
	return referenciados, nil
}
