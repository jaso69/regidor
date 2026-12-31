// Package store es el almacén del panel: SQLite, migraciones y ajustes.
//
// Espejo de `apps/server/src/db/` (index.ts y migrations.ts). Se usa
// `modernc.org/sqlite` —SQLite en Go puro, sin CGO— para que el binario siga siendo
// único y se pueda compilar a ARM sin cadena de compilación nativa.
package store

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"

	_ "modernc.org/sqlite"
)

// AdminPasswordHash es la clave del ajuste que guarda el hash de la contraseña del
// editor (espejo de settings.ts).
const AdminPasswordHash = "admin_password_hash"

// NuevoID genera un UUID v4, el mismo formato que el randomUUID() del original, sin
// arrastrar una dependencia solo para esto.
func NuevoID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("no se pudo generar el id: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40 // versión 4
	b[8] = (b[8] & 0x3f) | 0x80 // variante RFC 4122
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// Migrations en orden. NUNCA se editan las ya publicadas: se añade otra al final.
// El índice + 1 es el `user_version` que queda aplicado.
//
// Los comentarios originales se conservan a propósito: explican decisiones del
// esquema (por qué se guarda el hash de la sesión, por qué RESTRICT y no CASCADE).
var Migrations = []string{
	// 001 — ajustes y sesiones del editor
	`
  CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
  ) STRICT;

  -- De la sesión se guarda el SHA-256 de su identificador, no el identificador.
  -- Quien lea la base de datos no puede suplantar una sesión viva.
  CREATE TABLE sessions (
    id_sha256  TEXT PRIMARY KEY,
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL
  ) STRICT;

  CREATE INDEX sessions_expires_at ON sessions (expires_at);
  `,

	// 002 — instancias de jaso-rc
	`
  CREATE TABLE servers (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL UNIQUE,
    base_url    TEXT NOT NULL,
    -- AES-256-GCM. Nunca sale de aquí hacia un navegador.
    token_enc   BLOB NOT NULL,
    -- PEM de la CA, para el certificado autofirmado de "jaso-rc -gen-cert".
    ca_cert     TEXT,
    -- Aceptar cualquier certificado. Explícito, y la UI lo muestra como advertencia.
    insecure    INTEGER NOT NULL DEFAULT 0,
    -- 'full' | 'readonly' | 'unknown'. Se sondea al dar de alta y se corrige sola
    -- si un comando devuelve 403: un token puede pasar a readonly sin avisarnos.
    capability  TEXT NOT NULL DEFAULT 'unknown',
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
  ) STRICT;
  `,

	// 003 — layouts, paneles y emparejamiento
	`
  CREATE TABLE layouts (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL UNIQUE,
    -- El documento completo, validado con el esquema Zod antes de escribirlo.
    doc        TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
  ) STRICT;

  CREATE TABLE panels (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL UNIQUE,
    -- RESTRICT y no CASCADE: borrar el layout de una tablet colgada en la pared la
    -- dejaría inservible sin que nadie se entere hasta la mañana siguiente.
    layout_id  TEXT NOT NULL REFERENCES layouts(id) ON DELETE RESTRICT,
    -- SHA-256 de la credencial. NULL mientras el panel no se ha emparejado.
    credential_sha256 TEXT UNIQUE,
    created_at INTEGER NOT NULL,
    paired_at  INTEGER,
    last_seen_at INTEGER
  ) STRICT;

  -- Código de un solo uso y vida corta. Del código se guarda su hash, como del token.
  CREATE TABLE pairing_codes (
    code_sha256 TEXT PRIMARY KEY,
    panel_id    TEXT NOT NULL REFERENCES panels(id) ON DELETE CASCADE,
    created_at  INTEGER NOT NULL,
    expires_at  INTEGER NOT NULL
  ) STRICT;

  CREATE INDEX pairing_codes_panel ON pairing_codes (panel_id);
  `,

	// 004 — assets subidos (imágenes de fondo y de elementos)
	`
  -- Metadatos de una imagen subida. Los bytes viven en disco (dataDir/assets/<id>), no aquí:
  -- la base de datos se mantiene pequeña y el fichero se sirve sin cargar toda la tabla.
  CREATE TABLE assets (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    mime       TEXT NOT NULL,
    bytes      INTEGER NOT NULL,
    -- SHA-256 del contenido. UNIQUE = deduplicación: subir dos veces la misma imagen
    -- reutiliza la fila (y el fichero) en vez de duplicarla.
    sha256     TEXT NOT NULL UNIQUE,
    created_at INTEGER NOT NULL
  ) STRICT;
  `,
}

// Store envuelve la conexión a la base de datos del panel.
type Store struct{ db *sql.DB }

// Open abre (o crea) la base de datos, aplica los PRAGMA y migra lo pendiente.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("no se pudo abrir la base de datos %s: %w", path, err)
	}

	// Una sola conexión. SQLite serializa las escrituras en cualquier caso, y con
	// una única conexión desaparecen los «database is locked» y la trampa de
	// `:memory:` (los tests), donde cada conexión tendría su propia base vacía.
	db.SetMaxOpenConns(1)

	for _, pragma := range []string{
		"PRAGMA journal_mode = WAL",
		"PRAGMA foreign_keys = ON",
	} {
		if _, err := db.Exec(pragma); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("%s: %w", pragma, err)
		}
	}

	if err := Migrate(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

// DB expone la conexión (lo usa el resto de paquetes, como el `Db` del original).
func (s *Store) DB() *sql.DB { return s.db }

// Close cierra la base de datos.
func (s *Store) Close() error { return s.db.Close() }

// Migrate aplica las migraciones pendientes. Cada una va en su transacción: si la
// tercera falla, las dos primeras quedan aplicadas y `user_version` lo refleja.
func Migrate(db *sql.DB) error {
	var current int
	if err := db.QueryRow("PRAGMA user_version").Scan(&current); err != nil {
		return fmt.Errorf("no se pudo leer user_version: %w", err)
	}

	for version := current; version < len(Migrations); version++ {
		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("migración %03d: %w", version+1, err)
		}
		if _, err := tx.Exec(Migrations[version]); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("migración %03d: %w", version+1, err)
		}
		// `user_version` no admite parámetros; el valor es un entero que controlamos.
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", version+1)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("migración %03d: no se pudo marcar la versión: %w", version+1, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("migración %03d: %w", version+1, err)
		}
	}
	return nil
}

// Setting lee un ajuste. El segundo valor dice si existe.
func (s *Store) Setting(key string) (string, bool, error) {
	var value string
	err := s.db.QueryRow("SELECT value FROM settings WHERE key = ?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}

// SetSetting escribe un ajuste (crea o reemplaza).
func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(
		"INSERT INTO settings (key, value) VALUES (?, ?) "+
			"ON CONFLICT(key) DO UPDATE SET value = excluded.value",
		key, value)
	return err
}

// DeleteSetting borra un ajuste. Que no exista no es un error.
func (s *Store) DeleteSetting(key string) error {
	if _, err := s.db.Exec("DELETE FROM settings WHERE key = ?", key); err != nil {
		return fmt.Errorf("no se pudo borrar el ajuste %s: %w", key, err)
	}
	return nil
}
