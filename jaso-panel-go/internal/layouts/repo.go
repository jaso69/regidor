// Package layouts guarda los documentos de panel.
//
// Espejo de `apps/server/src/layouts/repo.ts`. El documento se guarda como JSON crudo —
// así no se pierde ni un campo que este servidor no conozca— y se valida ANTES de
// escribirlo: es la frontera entre lo que escribió el editor y lo que ejecuta el runtime.
package layouts

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"jaso-panel/internal/layout"
	"jaso-panel/internal/store"
)

// View es un layout tal y como se enseña (el documento va como JSON crudo).
//
// El campo se llama `layout` en el JSON como en el original: es lo que lee el editor
// (`record.layout`), y renombrarlo habría roto la interfaz sin que ningún test portado
// se enterara. Lo encontró el banco de paridad (`tools/paridad.sh`).
type View struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Layout    json.RawMessage `json:"layout"`
	CreatedAt int64           `json:"createdAt"`
	UpdatedAt int64           `json:"updatedAt"`
}

// Repo es el acceso a la tabla `layouts`.
type Repo struct{ db *sql.DB }

// NewRepo construye el repositorio.
func NewRepo(almacen *store.Store) *Repo { return &Repo{db: almacen.DB()} }

// List devuelve todos los layouts ordenados por nombre.
func (r *Repo) List() ([]View, error) {
	filas, err := r.db.Query(
		`SELECT id, name, doc, created_at, updated_at FROM layouts ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("no se pudieron listar los layouts: %w", err)
	}
	defer func() { _ = filas.Close() }()

	vistas := []View{}
	for filas.Next() {
		var (
			v   View
			doc string
		)
		if err := filas.Scan(&v.ID, &v.Name, &doc, &v.CreatedAt, &v.UpdatedAt); err != nil {
			return nil, err
		}
		// Al leer se sube la versión: los layouts de las tablets ya colgadas en la pared
		// se guardaron como v1 y deben poder leerse sin migración SQL.
		v.Layout = json.RawMessage(layout.Upgrade([]byte(doc)))
		vistas = append(vistas, v)
	}
	return vistas, filas.Err()
}

// Get devuelve un layout, o `false` si no existe.
func (r *Repo) Get(id string) (View, bool, error) {
	var (
		v   View
		doc string
	)
	err := r.db.QueryRow(
		`SELECT id, name, doc, created_at, updated_at FROM layouts WHERE id = ?`, id).
		Scan(&v.ID, &v.Name, &doc, &v.CreatedAt, &v.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return View{}, false, nil
	}
	if err != nil {
		return View{}, false, err
	}
	v.Layout = json.RawMessage(layout.Upgrade([]byte(doc)))
	return v, true, nil
}

// Doc devuelve el documento ya deserializado y validado de un layout.
func (r *Repo) Doc(id string) (layout.Layout, bool, error) {
	vista, existe, err := r.Get(id)
	if err != nil || !existe {
		return layout.Layout{}, existe, err
	}
	documento, err := layout.Parse(vista.Layout)
	if err != nil {
		return layout.Layout{}, true, err
	}
	return documento, true, nil
}

// Create guarda un layout nuevo. Valida el documento antes de escribir.
func (r *Repo) Create(documento layout.Layout, ahora int64) (View, error) {
	if err := layout.Validar(documento); err != nil {
		return View{}, err
	}
	id, err := store.NuevoID()
	if err != nil {
		return View{}, err
	}
	crudo, err := json.Marshal(documento)
	if err != nil {
		return View{}, fmt.Errorf("no se pudo serializar el layout: %w", err)
	}

	if _, err := r.db.Exec(
		`INSERT INTO layouts (id, name, doc, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		id, documento.Name, string(crudo), ahora, ahora,
	); err != nil {
		return View{}, fmt.Errorf("no se pudo crear el layout: %w", err)
	}
	vista, _, err := r.Get(id)
	return vista, err
}

// Update reemplaza el documento de un layout. Devuelve `false` si no existe.
func (r *Repo) Update(id string, documento layout.Layout, ahora int64) (View, bool, error) {
	if err := layout.Validar(documento); err != nil {
		return View{}, false, err
	}
	crudo, err := json.Marshal(documento)
	if err != nil {
		return View{}, false, fmt.Errorf("no se pudo serializar el layout: %w", err)
	}

	res, err := r.db.Exec(
		`UPDATE layouts SET name = ?, doc = ?, updated_at = ? WHERE id = ?`,
		documento.Name, string(crudo), ahora, id)
	if err != nil {
		return View{}, false, fmt.Errorf("no se pudo actualizar el layout: %w", err)
	}
	filas, err := res.RowsAffected()
	if err != nil || filas == 0 {
		return View{}, false, err
	}

	vista, _, err := r.Get(id)
	return vista, true, err
}

// Delete borra un layout. Falla si alguna tablet emparejada lo usa: el esquema lo impide
// con ON DELETE RESTRICT a propósito (borrarlo dejaría la tablet inservible sin que nadie
// se entere hasta la mañana siguiente).
func (r *Repo) Delete(id string) (bool, error) {
	res, err := r.db.Exec(`DELETE FROM layouts WHERE id = ?`, id)
	if err != nil {
		return false, fmt.Errorf("no se pudo borrar el layout (¿lo usa alguna tablet?): %w", err)
	}
	filas, err := res.RowsAffected()
	return filas > 0, err
}
