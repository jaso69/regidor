// Package servers guarda las instancias de jaso-rc dadas de alta y mantiene un pool de
// clientes, uno por instancia.
//
// Espejo de `apps/server/src/servers/` (repo.ts y registry.ts). Aquí está el único
// sitio del servidor donde se descifra un token de jaso-rc.
package servers

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"jaso-panel/internal/crypto"
	"jaso-panel/internal/jasorc"
	"jaso-panel/internal/store"
)

// View es lo que se puede enseñar a un navegador. Nótese que NO hay token.
type View struct {
	ID         string                 `json:"id"`
	Name       string                 `json:"name"`
	BaseURL    string                 `json:"baseUrl"`
	HasCACert  bool                   `json:"hasCaCert"`
	Insecure   bool                   `json:"insecure"`
	Capability jasorc.TokenCapability `json:"capability"`
	CreatedAt  int64                  `json:"createdAt"`
	UpdatedAt  int64                  `json:"updatedAt"`
}

// Secrets es lo que hace falta para hablar con la instancia. Nunca sale por HTTP.
type Secrets struct {
	Token    string
	CACert   string
	Insecure bool
}

// CreateInput son los datos del alta.
type CreateInput struct {
	Name     string
	BaseURL  string
	Token    string
	CACert   string
	Insecure bool
}

// UpdateInput son los campos a cambiar. Cada puntero ausente significa «conservar».
type UpdateInput struct {
	Name    *string
	BaseURL *string
	// Token ausente = se conserva el vigente. Nunca se devuelve para poder editarlo.
	Token *string
	// CACert: ausente = conservar; apuntando a "" = borrar; otro = fijar.
	CACert   *string
	Insecure *bool
}

// Repo es el acceso a la tabla `servers`.
type Repo struct {
	db  *sql.DB
	key []byte
}

// NewRepo construye el repositorio con la clave que cifra los tokens.
func NewRepo(db *sql.DB, key []byte) *Repo {
	return &Repo{db: db, key: key}
}

// List devuelve todas las instancias ordenadas por nombre.
func (r *Repo) List() ([]View, error) {
	filas, err := r.db.Query(
		`SELECT id, name, base_url, ca_cert, insecure, capability, created_at, updated_at
		 FROM servers ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("no se pudieron listar los servidores: %w", err)
	}
	defer func() { _ = filas.Close() }()

	vistas := []View{}
	for filas.Next() {
		var (
			v        View
			caCert   sql.NullString
			insecure int
		)
		if err := filas.Scan(&v.ID, &v.Name, &v.BaseURL, &caCert, &insecure,
			&v.Capability, &v.CreatedAt, &v.UpdatedAt); err != nil {
			return nil, err
		}
		v.HasCACert = caCert.Valid
		v.Insecure = insecure == 1
		vistas = append(vistas, v)
	}
	return vistas, filas.Err()
}

// Get devuelve una instancia, o `false` si no existe.
func (r *Repo) Get(id string) (View, bool, error) {
	var (
		v        View
		caCert   sql.NullString
		insecure int
	)
	err := r.db.QueryRow(
		`SELECT id, name, base_url, ca_cert, insecure, capability, created_at, updated_at
		 FROM servers WHERE id = ?`, id).
		Scan(&v.ID, &v.Name, &v.BaseURL, &caCert, &insecure,
			&v.Capability, &v.CreatedAt, &v.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return View{}, false, nil
	}
	if err != nil {
		return View{}, false, err
	}
	v.HasCACert = caCert.Valid
	v.Insecure = insecure == 1
	return v, true, nil
}

// Secrets descifra el token. Solo lo llama el registro de clientes, nunca una ruta HTTP.
func (r *Repo) Secrets(id string) (Secrets, bool, error) {
	var (
		sellado  []byte
		caCert   sql.NullString
		insecure int
	)
	err := r.db.QueryRow(
		`SELECT token_enc, ca_cert, insecure FROM servers WHERE id = ?`, id).
		Scan(&sellado, &caCert, &insecure)
	if errors.Is(err, sql.ErrNoRows) {
		return Secrets{}, false, nil
	}
	if err != nil {
		return Secrets{}, false, err
	}

	// El aad es el id de la fila: mover el criptograma a otra fila no descifra.
	token, err := crypto.Open(r.key, sellado, id)
	if err != nil {
		return Secrets{}, false, fmt.Errorf("no se pudo descifrar el token del servidor %s: %w", id, err)
	}
	return Secrets{Token: token, CACert: caCert.String, Insecure: insecure == 1}, true, nil
}

// Create da de alta una instancia y devuelve su vista.
func (r *Repo) Create(in CreateInput, ahora int64) (View, error) {
	id, err := store.NuevoID()
	if err != nil {
		return View{}, err
	}
	sellado, err := crypto.Seal(r.key, in.Token, id)
	if err != nil {
		return View{}, err
	}

	var caCert any
	if in.CACert != "" {
		caCert = in.CACert
	}
	insecure := 0
	if in.Insecure {
		insecure = 1
	}

	if _, err := r.db.Exec(
		`INSERT INTO servers (id, name, base_url, token_enc, ca_cert, insecure, capability, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, 'unknown', ?, ?)`,
		id, in.Name, normalizarURL(in.BaseURL), sellado, caCert, insecure, ahora, ahora,
	); err != nil {
		return View{}, fmt.Errorf("no se pudo crear el servidor: %w", err)
	}

	vista, _, err := r.Get(id)
	return vista, err
}

// Update cambia lo indicado y conserva lo ausente. Devuelve `false` si no existe.
func (r *Repo) Update(id string, in UpdateInput, ahora int64) (View, bool, error) {
	actual, existe, err := r.Get(id)
	if err != nil || !existe {
		return View{}, false, err
	}

	// Un token nuevo NO hereda la capacidad del anterior: hasta sondearlo no se sabe si
	// puede ejecutar comandos. Dar por buena la del viejo es como un token revocado acaba
	// pareciendo válido.
	capacidad := actual.Capability
	if in.Token != nil {
		capacidad = jasorc.CapabilityUnknown
	}

	nombre := actual.Name
	if in.Name != nil {
		nombre = *in.Name
	}
	baseURL := actual.BaseURL
	if in.BaseURL != nil {
		baseURL = normalizarURL(*in.BaseURL)
	}
	insecure := actual.Insecure
	if in.Insecure != nil {
		insecure = *in.Insecure
	}

	var caCert any
	switch {
	case in.CACert == nil:
		// Conservar: hay que leer el valor actual, que Get no devuelve.
		if err := r.db.QueryRow(`SELECT ca_cert FROM servers WHERE id = ?`, id).Scan(&caCert); err != nil {
			return View{}, false, err
		}
	case *in.CACert == "":
		caCert = nil // borrar
	default:
		caCert = *in.CACert
	}

	var sellado any
	if in.Token != nil {
		sellado, err = crypto.Seal(r.key, *in.Token, id)
		if err != nil {
			return View{}, false, err
		}
	} else {
		if err := r.db.QueryRow(`SELECT token_enc FROM servers WHERE id = ?`, id).Scan(&sellado); err != nil {
			return View{}, false, err
		}
	}

	if _, err := r.db.Exec(
		`UPDATE servers SET name = ?, base_url = ?, token_enc = ?, ca_cert = ?, insecure = ?,
		                    capability = ?, updated_at = ?
		 WHERE id = ?`,
		nombre, baseURL, sellado, caCert, boolAInt(insecure), string(capacidad), ahora, id,
	); err != nil {
		return View{}, false, fmt.Errorf("no se pudo actualizar el servidor: %w", err)
	}

	vista, _, err := r.Get(id)
	return vista, true, err
}

// SetCapability fija lo que puede hacer el token (se descubre al sondearlo).
func (r *Repo) SetCapability(id string, capacidad jasorc.TokenCapability) error {
	_, err := r.db.Exec(`UPDATE servers SET capability = ? WHERE id = ?`, string(capacidad), id)
	return err
}

// Delete borra la instancia. Devuelve `false` si no existía.
func (r *Repo) Delete(id string) (bool, error) {
	res, err := r.db.Exec(`DELETE FROM servers WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	filas, err := res.RowsAffected()
	return filas > 0, err
}

func normalizarURL(raw string) string {
	return strings.TrimRight(strings.TrimSpace(raw), "/")
}

func boolAInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
