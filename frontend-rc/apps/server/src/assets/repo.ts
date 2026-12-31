import { createHash, randomUUID } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { resolve } from "node:path";
import { assetIdsOf } from "@jaso-panel/shared";
import type { Db } from "../db/index.js";
import type { LayoutRepo } from "../layouts/repo.js";

/** Un asset recién subido, sin sus bytes: lo que se le enseña a un navegador o al editor. */
export interface AssetView {
  id: string;
  name: string;
  mime: string;
  bytes: number;
  sha256: string;
  createdAt: number;
}

interface Row {
  id: string;
  name: string;
  mime: string;
  bytes: number;
  sha256: string;
  created_at: number;
}

/**
 * Un asset huérfano subido hace menos de esto no se recoge: entre subir la imagen y guardar
 * el layout que la usa pasa un rato, y borrarla en medio dejaría el editor apuntando a un 404.
 */
export const ASSET_GC_GRACE_MS = 60 * 60_000;

export class AssetRepo {
  private readonly dir: string;

  constructor(
    private readonly db: Db,
    dataDir: string,
  ) {
    this.dir = resolve(dataDir, "assets");
    if (!existsSync(this.dir)) mkdirSync(this.dir, { recursive: true, mode: 0o700 });
  }

  list(): AssetView[] {
    const rows = this.db.prepare("SELECT * FROM assets ORDER BY created_at DESC").all() as Row[];
    return rows.map(toView);
  }

  get(id: string): AssetView | undefined {
    const row = this.db.prepare("SELECT * FROM assets WHERE id = ?").get(id) as Row | undefined;
    return row && toView(row);
  }

  /** Los bytes del asset, o `undefined` si no existe (o si el fichero desapareció del disco). */
  read(id: string): Buffer | undefined {
    if (!this.get(id)) return undefined;
    const path = resolve(this.dir, id);
    return existsSync(path) ? readFileSync(path) : undefined;
  }

  /**
   * Guarda una imagen. Deduplica por contenido: subir dos veces la misma imagen devuelve el
   * asset que ya existía (mismo `id`), sin escribir otro fichero. Así un `assetId` es estable.
   */
  create(input: { name: string; mime: string; data: Buffer }, now = Date.now()): AssetView {
    const sha256 = createHash("sha256").update(input.data).digest("hex");
    const existing = this.db.prepare("SELECT * FROM assets WHERE sha256 = ?").get(sha256) as Row | undefined;
    if (existing) return toView(existing);

    const id = randomUUID();
    writeFileSync(resolve(this.dir, id), input.data, { mode: 0o600 });
    this.db
      .prepare("INSERT INTO assets (id, name, mime, bytes, sha256, created_at) VALUES (?, ?, ?, ?, ?, ?)")
      .run(id, input.name, input.mime, input.data.length, sha256, now);
    return this.get(id)!;
  }

  delete(id: string): boolean {
    const changes = this.db.prepare("DELETE FROM assets WHERE id = ?").run(id).changes;
    if (changes > 0) rmSync(resolve(this.dir, id), { force: true });
    return changes > 0;
  }

  /**
   * Borra los assets que ningún layout referencia y que llevan más de `graceMs` subidos.
   * Devuelve cuántos quitó. La ventana de gracia protege una imagen recién subida que aún no
   * se ha guardado en ningún layout.
   */
  collectGarbage(referenced: Set<string>, graceMs = ASSET_GC_GRACE_MS, now = Date.now()): number {
    const rows = this.db.prepare("SELECT * FROM assets").all() as Row[];
    let removed = 0;
    for (const row of rows) {
      if (referenced.has(row.id)) continue;
      if (now - row.created_at < graceMs) continue;
      if (this.delete(row.id)) removed++;
    }
    return removed;
  }
}

/** Todos los assets que cualquier layout guardado referencia. Alimenta la recogida de huérfanos. */
export function referencedAssetIds(layouts: LayoutRepo): Set<string> {
  const ids = new Set<string>();
  for (const record of layouts.list()) {
    for (const id of assetIdsOf(record.layout)) ids.add(id);
  }
  return ids;
}

function toView(row: Row): AssetView {
  return {
    id: row.id,
    name: row.name,
    mime: row.mime,
    bytes: row.bytes,
    sha256: row.sha256,
    createdAt: row.created_at,
  };
}
