import { createHash, randomBytes, randomInt, randomUUID } from "node:crypto";
import type { Db } from "../db/index.js";

/** Sin 0/O/1/I/L: alguien va a teclear esto en una tablet de pared, mirando un papel. */
const CODE_ALPHABET = "ABCDEFGHJKMNPQRSTUVWXYZ23456789";
const CODE_LENGTH = 8;
const CODE_TTL_MS = 10 * 60_000;

export interface PanelView {
  id: string;
  name: string;
  layoutId: string;
  paired: boolean;
  createdAt: number;
  pairedAt: number | null;
  lastSeenAt: number | null;
}

export interface PairingCode {
  code: string;
  expiresAt: number;
}

interface Row {
  id: string;
  name: string;
  layout_id: string;
  credential_sha256: string | null;
  created_at: number;
  paired_at: number | null;
  last_seen_at: number | null;
}

function sha256(value: string): string {
  return createHash("sha256").update(value).digest("hex");
}

export class PanelRepo {
  constructor(private readonly db: Db) {}

  list(): PanelView[] {
    return (this.db.prepare("SELECT * FROM panels ORDER BY name").all() as Row[]).map(toView);
  }

  get(id: string): PanelView | undefined {
    const row = this.db.prepare("SELECT * FROM panels WHERE id = ?").get(id) as Row | undefined;
    return row && toView(row);
  }

  create(name: string, layoutId: string, now = Date.now()): PanelView {
    const id = randomUUID();
    this.db
      .prepare("INSERT INTO panels (id, name, layout_id, created_at) VALUES (?, ?, ?, ?)")
      .run(id, name, layoutId, now);
    return this.get(id)!;
  }

  setLayout(id: string, layoutId: string): boolean {
    return this.db.prepare("UPDATE panels SET layout_id = ? WHERE id = ?").run(layoutId, id).changes > 0;
  }

  delete(id: string): boolean {
    return this.db.prepare("DELETE FROM panels WHERE id = ?").run(id).changes > 0;
  }

  /**
   * Un código nuevo invalida los anteriores de ese panel. Si el técnico pide otro porque
   * perdió el papel, el papel perdido deja de servir.
   */
  createPairingCode(panelId: string, now = Date.now()): PairingCode {
    const code = Array.from({ length: CODE_LENGTH }, () =>
      CODE_ALPHABET[randomInt(CODE_ALPHABET.length)],
    ).join("");

    const expiresAt = now + CODE_TTL_MS;
    this.db.transaction(() => {
      this.db.prepare("DELETE FROM pairing_codes WHERE panel_id = ?").run(panelId);
      this.db
        .prepare("INSERT INTO pairing_codes (code_sha256, panel_id, created_at, expires_at) VALUES (?, ?, ?, ?)")
        .run(sha256(code), panelId, now, expiresAt);
    })();

    return { code, expiresAt };
  }

  /**
   * Canjea el código y devuelve la credencial en claro, que solo verá esa tablet.
   * El código es de un solo uso: se borra dentro de la misma transacción que emite la
   * credencial, así que dos tablets con el mismo papel no se emparejan las dos.
   */
  redeemPairingCode(code: string, now = Date.now()): { panelId: string; credential: string } | undefined {
    const credential = randomBytes(32).toString("base64url");

    const result = this.db.transaction(() => {
      const row = this.db
        .prepare("SELECT panel_id, expires_at FROM pairing_codes WHERE code_sha256 = ?")
        .get(sha256(code.trim().toUpperCase())) as { panel_id: string; expires_at: number } | undefined;

      if (!row) return undefined;
      this.db.prepare("DELETE FROM pairing_codes WHERE code_sha256 = ?").run(sha256(code.trim().toUpperCase()));
      if (row.expires_at <= now) return undefined;

      // Emparejar de nuevo **rota** la credencial: la tablet robada deja de funcionar.
      this.db
        .prepare("UPDATE panels SET credential_sha256 = ?, paired_at = ? WHERE id = ?")
        .run(sha256(credential), now, row.panel_id);

      return { panelId: row.panel_id, credential };
    })();

    return result;
  }

  /** Devuelve el panel al que pertenece la credencial, o `undefined`. */
  authenticate(credential: string, now = Date.now()): PanelView | undefined {
    const row = this.db.prepare("SELECT * FROM panels WHERE credential_sha256 = ?").get(sha256(credential)) as
      | Row
      | undefined;
    if (!row) return undefined;

    this.db.prepare("UPDATE panels SET last_seen_at = ? WHERE id = ?").run(now, row.id);
    return toView(row);
  }

  /** Revocar un panel concreto: la tablet arrancada de la pared deja de valer. */
  revoke(id: string): boolean {
    return (
      this.db.prepare("UPDATE panels SET credential_sha256 = NULL, paired_at = NULL WHERE id = ?").run(id)
        .changes > 0
    );
  }

  purgeExpiredCodes(now = Date.now()): number {
    return this.db.prepare("DELETE FROM pairing_codes WHERE expires_at <= ?").run(now).changes;
  }
}

function toView(row: Row): PanelView {
  return {
    id: row.id,
    name: row.name,
    layoutId: row.layout_id,
    paired: row.credential_sha256 !== null,
    createdAt: row.created_at,
    pairedAt: row.paired_at,
    lastSeenAt: row.last_seen_at,
  };
}
