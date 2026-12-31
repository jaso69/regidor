package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// SessionCookie es el nombre de la cookie de sesión del editor.
const SessionCookie = "jaso_panel_session"

// fingerprint es el SHA-256 del identificador, en hex. En la base de datos se guarda
// esto, nunca el identificador: quien lea la base no puede suplantar una sesión viva.
func fingerprint(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}

// CreateSession crea una sesión y devuelve su identificador en claro, que solo verá
// el navegador. Identificador nuevo en cada login, contra *session fixation*.
func CreateSession(db *sql.DB, ttl time.Duration, now time.Time) (string, error) {
	crudo := make([]byte, 32)
	if _, err := rand.Read(crudo); err != nil {
		return "", fmt.Errorf("no se pudo generar el identificador de sesión: %w", err)
	}
	id := base64.RawURLEncoding.EncodeToString(crudo)

	_, err := db.Exec(
		"INSERT INTO sessions (id_sha256, created_at, expires_at) VALUES (?, ?, ?)",
		fingerprint(id), now.UnixMilli(), now.Add(ttl).UnixMilli())
	if err != nil {
		return "", fmt.Errorf("no se pudo crear la sesión: %w", err)
	}
	return id, nil
}

// IsSessionValid comprueba la caducidad ABSOLUTA: una sesión robada expira aunque se
// siga usando (no se desliza con cada petición).
func IsSessionValid(db *sql.DB, id string, now time.Time) (bool, error) {
	var expiresAt int64
	err := db.QueryRow(
		"SELECT expires_at FROM sessions WHERE id_sha256 = ?", fingerprint(id)).Scan(&expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("no se pudo consultar la sesión: %w", err)
	}
	return expiresAt > now.UnixMilli(), nil
}

// DestroySession invalida la sesión en el servidor: el logout no se queda en borrar
// la cookie del navegador.
func DestroySession(db *sql.DB, id string) error {
	if _, err := db.Exec("DELETE FROM sessions WHERE id_sha256 = ?", fingerprint(id)); err != nil {
		return fmt.Errorf("no se pudo cerrar la sesión: %w", err)
	}
	return nil
}

// PurgeExpiredSessions borra las caducadas y devuelve cuántas eran.
func PurgeExpiredSessions(db *sql.DB, now time.Time) (int64, error) {
	res, err := db.Exec("DELETE FROM sessions WHERE expires_at <= ?", now.UnixMilli())
	if err != nil {
		return 0, fmt.Errorf("no se pudieron purgar las sesiones: %w", err)
	}
	return res.RowsAffected()
}

// DestroyOtherSessions cierra todas menos la dada. Al cambiar la contraseña, quien hubiera
// entrado con la anterior tiene que volver a entrar.
func DestroyOtherSessions(db *sql.DB, id string) error {
	if _, err := db.Exec("DELETE FROM sessions WHERE id_sha256 <> ?", fingerprint(id)); err != nil {
		return fmt.Errorf("no se pudieron cerrar las otras sesiones: %w", err)
	}
	return nil
}
