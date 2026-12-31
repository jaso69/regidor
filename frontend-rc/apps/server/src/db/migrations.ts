/**
 * Migraciones en orden. Nunca se editan las ya publicadas: se añade otra al final.
 * El índice + 1 es el `user_version` que deja aplicada.
 */
export const MIGRATIONS: string[] = [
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
];
