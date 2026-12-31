import { randomUUID } from "node:crypto";
import type { TokenCapability } from "../jasorc/client.js";
import { open, seal } from "../crypto/secretbox.js";
import type { Db } from "../db/index.js";

/** Lo que se puede enseñar a un navegador. Nótese que no hay token. */
export interface ServerView {
  id: string;
  name: string;
  baseUrl: string;
  hasCaCert: boolean;
  insecure: boolean;
  capability: TokenCapability;
  createdAt: number;
  updatedAt: number;
}

export interface ServerSecrets {
  token: string;
  caCert: string | undefined;
  insecure: boolean;
}

export interface CreateServerInput {
  name: string;
  baseUrl: string;
  token: string;
  caCert?: string | undefined;
  insecure?: boolean | undefined;
}

export interface UpdateServerInput {
  name?: string | undefined;
  baseUrl?: string | undefined;
  /** Ausente = se conserva el vigente. Nunca se devuelve para poder editarlo. */
  token?: string | undefined;
  caCert?: string | null | undefined;
  insecure?: boolean | undefined;
}

interface Row {
  id: string;
  name: string;
  base_url: string;
  token_enc: Buffer;
  ca_cert: string | null;
  insecure: number;
  capability: string;
  created_at: number;
  updated_at: number;
}

export class ServerRepo {
  constructor(
    private readonly db: Db,
    private readonly key: Buffer,
  ) {}

  list(): ServerView[] {
    const rows = this.db.prepare("SELECT * FROM servers ORDER BY name").all() as Row[];
    return rows.map(toView);
  }

  get(id: string): ServerView | undefined {
    const row = this.db.prepare("SELECT * FROM servers WHERE id = ?").get(id) as Row | undefined;
    return row && toView(row);
  }

  /** Descifra el token. Solo lo llama el registro de clientes, nunca una ruta HTTP. */
  secrets(id: string): ServerSecrets | undefined {
    const row = this.db.prepare("SELECT * FROM servers WHERE id = ?").get(id) as Row | undefined;
    if (!row) return undefined;
    return {
      token: open(this.key, row.token_enc, row.id),
      caCert: row.ca_cert ?? undefined,
      insecure: row.insecure === 1,
    };
  }

  create(input: CreateServerInput, now = Date.now()): ServerView {
    const id = randomUUID();
    this.db
      .prepare(
        `INSERT INTO servers (id, name, base_url, token_enc, ca_cert, insecure, capability, created_at, updated_at)
         VALUES (?, ?, ?, ?, ?, ?, 'unknown', ?, ?)`,
      )
      .run(
        id,
        input.name,
        normalizeUrl(input.baseUrl),
        seal(this.key, input.token, id),
        input.caCert ?? null,
        input.insecure ? 1 : 0,
        now,
        now,
      );
    return this.get(id)!;
  }

  update(id: string, input: UpdateServerInput, now = Date.now()): ServerView | undefined {
    const current = this.db.prepare("SELECT * FROM servers WHERE id = ?").get(id) as Row | undefined;
    if (!current) return undefined;

    // Un token nuevo no hereda la capacidad del anterior: hasta sondearlo, no se sabe
    // si puede ejecutar comandos. Dar por buena la del viejo es cómo un token revocado
    // acaba pareciendo válido.
    const capability = input.token !== undefined ? "unknown" : current.capability;

    this.db
      .prepare(
        `UPDATE servers SET name = ?, base_url = ?, token_enc = ?, ca_cert = ?, insecure = ?,
                            capability = ?, updated_at = ?
         WHERE id = ?`,
      )
      .run(
        input.name ?? current.name,
        input.baseUrl ? normalizeUrl(input.baseUrl) : current.base_url,
        input.token !== undefined ? seal(this.key, input.token, id) : current.token_enc,
        input.caCert === null ? null : (input.caCert ?? current.ca_cert),
        input.insecure === undefined ? current.insecure : input.insecure ? 1 : 0,
        capability,
        now,
        id,
      );
    return this.get(id);
  }

  setCapability(id: string, capability: TokenCapability): void {
    this.db.prepare("UPDATE servers SET capability = ? WHERE id = ?").run(capability, id);
  }

  delete(id: string): boolean {
    return this.db.prepare("DELETE FROM servers WHERE id = ?").run(id).changes > 0;
  }
}

function toView(row: Row): ServerView {
  return {
    id: row.id,
    name: row.name,
    baseUrl: row.base_url,
    hasCaCert: row.ca_cert !== null,
    insecure: row.insecure === 1,
    capability: row.capability as TokenCapability,
    createdAt: row.created_at,
    updatedAt: row.updated_at,
  };
}

function normalizeUrl(raw: string): string {
  return raw.trim().replace(/\/+$/, "");
}
