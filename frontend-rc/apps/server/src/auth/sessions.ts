import { createHash, randomBytes } from "node:crypto";
import type { Db } from "../db/index.js";

export const SESSION_COOKIE = "jaso_panel_session";

function fingerprint(id: string): string {
  return createHash("sha256").update(id).digest("hex");
}

/**
 * Crea una sesión y devuelve su identificador en claro, que solo el navegador verá.
 * Identificador nuevo en cada login, contra *session fixation*.
 */
export function createSession(db: Db, ttlMs: number, now = Date.now()): string {
  const id = randomBytes(32).toString("base64url");
  db.prepare("INSERT INTO sessions (id_sha256, created_at, expires_at) VALUES (?, ?, ?)").run(
    fingerprint(id),
    now,
    now + ttlMs,
  );
  return id;
}

/** Caducidad absoluta: una sesión robada expira aunque se siga usando. */
export function isSessionValid(db: Db, id: string, now = Date.now()): boolean {
  const row = db.prepare("SELECT expires_at FROM sessions WHERE id_sha256 = ?").get(fingerprint(id)) as
    | { expires_at: number }
    | undefined;
  return row !== undefined && row.expires_at > now;
}

/** El logout invalida en servidor, no solo borra la cookie. */
export function destroySession(db: Db, id: string): void {
  db.prepare("DELETE FROM sessions WHERE id_sha256 = ?").run(fingerprint(id));
}

export function purgeExpiredSessions(db: Db, now = Date.now()): number {
  return db.prepare("DELETE FROM sessions WHERE expires_at <= ?").run(now).changes;
}
