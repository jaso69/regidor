// Package panels guarda los paneles (las tablets de la pared) y su emparejamiento.
//
// Espejo de `apps/server/src/panels/repo.ts`.
package panels

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"jaso-panel/internal/store"
)

const (
	// CodeAlphabet no lleva 0/O/1/I/L: alguien va a teclear esto en una tablet de pared,
	// mirando un papel.
	CodeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
	// CodeLength son los caracteres del código.
	CodeLength = 8
	// CodeTTL es lo que vive un código de emparejamiento.
	CodeTTL = 10 * time.Minute
)

// View es un panel tal y como se enseña. Nótese que no hay credencial.
type View struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	LayoutID   string `json:"layoutId"`
	Paired     bool   `json:"paired"`
	CreatedAt  int64  `json:"createdAt"`
	PairedAt   *int64 `json:"pairedAt"`
	LastSeenAt *int64 `json:"lastSeenAt"`
}

// PairingCode es el código de un solo uso que se teclea en la tablet.
type PairingCode struct {
	Code      string `json:"code"`
	ExpiresAt int64  `json:"expiresAt"`
}

// Repo es el acceso a las tablas `panels` y `pairing_codes`.
type Repo struct{ db *sql.DB }

// NewRepo construye el repositorio.
func NewRepo(almacen *store.Store) *Repo { return &Repo{db: almacen.DB()} }

// List devuelve los paneles ordenados por nombre.
func (r *Repo) List() ([]View, error) {
	filas, err := r.db.Query(
		`SELECT id, name, layout_id, credential_sha256, created_at, paired_at, last_seen_at
		 FROM panels ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("no se pudieron listar los paneles: %w", err)
	}
	defer func() { _ = filas.Close() }()

	vistas := []View{}
	for filas.Next() {
		vista, err := escanear(filas)
		if err != nil {
			return nil, err
		}
		vistas = append(vistas, vista)
	}
	return vistas, filas.Err()
}

// Get devuelve un panel, o `false` si no existe.
func (r *Repo) Get(id string) (View, bool, error) {
	fila := r.db.QueryRow(
		`SELECT id, name, layout_id, credential_sha256, created_at, paired_at, last_seen_at
		 FROM panels WHERE id = ?`, id)
	vista, err := escanear(fila)
	if errors.Is(err, sql.ErrNoRows) {
		return View{}, false, nil
	}
	if err != nil {
		return View{}, false, err
	}
	return vista, true, nil
}

// Create da de alta un panel sin emparejar.
func (r *Repo) Create(name, layoutID string, ahora int64) (View, error) {
	id, err := store.NuevoID()
	if err != nil {
		return View{}, err
	}
	if _, err := r.db.Exec(
		`INSERT INTO panels (id, name, layout_id, created_at) VALUES (?, ?, ?, ?)`,
		id, name, layoutID, ahora); err != nil {
		return View{}, fmt.Errorf("no se pudo crear el panel: %w", err)
	}
	vista, _, err := r.Get(id)
	return vista, err
}

// SetLayout cambia el layout de un panel. Devuelve `false` si no existe.
func (r *Repo) SetLayout(id, layoutID string) (bool, error) {
	res, err := r.db.Exec(`UPDATE panels SET layout_id = ? WHERE id = ?`, layoutID, id)
	if err != nil {
		return false, err
	}
	filas, err := res.RowsAffected()
	return filas > 0, err
}

// Delete borra un panel.
func (r *Repo) Delete(id string) (bool, error) {
	res, err := r.db.Exec(`DELETE FROM panels WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	filas, err := res.RowsAffected()
	return filas > 0, err
}

// CreatePairingCode emite un código nuevo. Un código nuevo invalida los anteriores de ese
// panel: si el técnico pide otro porque perdió el papel, el papel perdido deja de servir.
func (r *Repo) CreatePairingCode(panelID string, ahora int64) (PairingCode, error) {
	code, err := codigoAleatorio(CodeLength)
	if err != nil {
		return PairingCode{}, err
	}
	expira := ahora + CodeTTL.Milliseconds()

	tx, err := r.db.Begin()
	if err != nil {
		return PairingCode{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM pairing_codes WHERE panel_id = ?`, panelID); err != nil {
		return PairingCode{}, err
	}
	if _, err := tx.Exec(
		`INSERT INTO pairing_codes (code_sha256, panel_id, created_at, expires_at) VALUES (?, ?, ?, ?)`,
		huella(code), panelID, ahora, expira); err != nil {
		return PairingCode{}, fmt.Errorf("no se pudo crear el código: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return PairingCode{}, err
	}
	return PairingCode{Code: code, ExpiresAt: expira}, nil
}

// RedeemPairingCode canjea el código y devuelve la credencial en claro, que solo verá esa
// tablet.
//
// El código es de un solo uso: se borra dentro de la misma transacción que emite la
// credencial, así que dos tablets con el mismo papel no se emparejan las dos.
func (r *Repo) RedeemPairingCode(code string, ahora int64) (string, string, bool, error) {
	normalizado := huella(strings.ToUpper(strings.TrimSpace(code)))

	credencial, err := credencialAleatoria()
	if err != nil {
		return "", "", false, err
	}

	tx, err := r.db.Begin()
	if err != nil {
		return "", "", false, err
	}
	defer func() { _ = tx.Rollback() }()

	var panelID string
	var expira int64
	err = tx.QueryRow(
		`SELECT panel_id, expires_at FROM pairing_codes WHERE code_sha256 = ?`, normalizado).
		Scan(&panelID, &expira)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, err
	}

	// Se borra aunque esté caducado: un código usado no vuelve a servir.
	if _, err := tx.Exec(`DELETE FROM pairing_codes WHERE code_sha256 = ?`, normalizado); err != nil {
		return "", "", false, err
	}
	if expira <= ahora {
		if err := tx.Commit(); err != nil {
			return "", "", false, err
		}
		return "", "", false, nil
	}

	// Emparejar de nuevo ROTA la credencial: la tablet robada deja de funcionar.
	if _, err := tx.Exec(
		`UPDATE panels SET credential_sha256 = ?, paired_at = ? WHERE id = ?`,
		huella(credencial), ahora, panelID); err != nil {
		return "", "", false, err
	}
	if err := tx.Commit(); err != nil {
		return "", "", false, err
	}
	return panelID, credencial, true, nil
}

// Authenticate devuelve el panel al que pertenece la credencial, o `false`.
//
// Actualiza `last_seen_at`, pero la vista que devuelve lleva el valor ANTERIOR: es lo que
// hace el original (lee la fila y luego la toca), y aquí se respeta.
func (r *Repo) Authenticate(credencial string, ahora int64) (View, bool, error) {
	fila := r.db.QueryRow(
		`SELECT id, name, layout_id, credential_sha256, created_at, paired_at, last_seen_at
		 FROM panels WHERE credential_sha256 = ?`, huella(credencial))
	vista, err := escanear(fila)
	if errors.Is(err, sql.ErrNoRows) {
		return View{}, false, nil
	}
	if err != nil {
		return View{}, false, err
	}

	if _, err := r.db.Exec(`UPDATE panels SET last_seen_at = ? WHERE id = ?`, ahora, vista.ID); err != nil {
		return View{}, false, err
	}
	return vista, true, nil
}

// Revoke deja al panel sin credencial: la tablet arrancada de la pared deja de valer.
func (r *Repo) Revoke(id string) (bool, error) {
	res, err := r.db.Exec(
		`UPDATE panels SET credential_sha256 = NULL, paired_at = NULL WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	filas, err := res.RowsAffected()
	return filas > 0, err
}

// PurgeExpiredCodes borra los códigos caducados y devuelve cuántos eran.
func (r *Repo) PurgeExpiredCodes(ahora int64) (int64, error) {
	res, err := r.db.Exec(`DELETE FROM pairing_codes WHERE expires_at <= ?`, ahora)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// escanear lee una fila de `panels`.
type escaneable interface {
	Scan(destinos ...any) error
}

func escanear(fila escaneable) (View, error) {
	var (
		vista      View
		credencial sql.NullString
		pairedAt   sql.NullInt64
		lastSeen   sql.NullInt64
	)
	if err := fila.Scan(&vista.ID, &vista.Name, &vista.LayoutID, &credencial,
		&vista.CreatedAt, &pairedAt, &lastSeen); err != nil {
		return View{}, err
	}
	vista.Paired = credencial.Valid
	if pairedAt.Valid {
		valor := pairedAt.Int64
		vista.PairedAt = &valor
	}
	if lastSeen.Valid {
		valor := lastSeen.Int64
		vista.LastSeenAt = &valor
	}
	return vista, nil
}

func huella(valor string) string {
	suma := sha256.Sum256([]byte(valor))
	return hex.EncodeToString(suma[:])
}

func credencialAleatoria() (string, error) {
	crudo := make([]byte, 32)
	if _, err := rand.Read(crudo); err != nil {
		return "", fmt.Errorf("no se pudo generar la credencial: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(crudo), nil
}

func codigoAleatorio(n int) (string, error) {
	salida := make([]byte, n)
	tope := big.NewInt(int64(len(CodeAlphabet)))
	for i := range salida {
		indice, err := rand.Int(rand.Reader, tope)
		if err != nil {
			return "", fmt.Errorf("no se pudo generar el código: %w", err)
		}
		salida[i] = CodeAlphabet[indice.Int64()]
	}
	return string(salida), nil
}
