import { randomUUID } from "node:crypto";
import { layoutSchema, upgradeLayout, type Layout } from "@jaso-panel/shared";
import type { Db } from "../db/index.js";

export interface LayoutRecord {
  id: string;
  name: string;
  layout: Layout;
  createdAt: number;
  updatedAt: number;
}

interface Row {
  id: string;
  name: string;
  doc: string;
  created_at: number;
  updated_at: number;
}

export class LayoutRepo {
  constructor(private readonly db: Db) {}

  list(): LayoutRecord[] {
    const rows = this.db.prepare("SELECT * FROM layouts ORDER BY name").all() as Row[];
    return rows.map(toRecord);
  }

  get(id: string): LayoutRecord | undefined {
    const row = this.db.prepare("SELECT * FROM layouts WHERE id = ?").get(id) as Row | undefined;
    return row && toRecord(row);
  }

  create(layout: Layout, now = Date.now()): LayoutRecord {
    const id = randomUUID();
    this.db
      .prepare("INSERT INTO layouts (id, name, doc, created_at, updated_at) VALUES (?, ?, ?, ?, ?)")
      .run(id, layout.name, JSON.stringify(layout), now, now);
    return this.get(id)!;
  }

  update(id: string, layout: Layout, now = Date.now()): LayoutRecord | undefined {
    const changes = this.db
      .prepare("UPDATE layouts SET name = ?, doc = ?, updated_at = ? WHERE id = ?")
      .run(layout.name, JSON.stringify(layout), now, id).changes;
    return changes > 0 ? this.get(id) : undefined;
  }

  /** Falla si algún panel lo usa: la clave foránea es RESTRICT a propósito. */
  delete(id: string): boolean {
    return this.db.prepare("DELETE FROM layouts WHERE id = ?").run(id).changes > 0;
  }
}

function toRecord(row: Row): LayoutRecord {
  return {
    id: row.id,
    name: row.name,
    // Se validó al guardarlo. `upgradeLayout` sube en caliente un doc de una versión anterior
    // (los de las tablets colgadas de la pared se guardaron como v1). Si aun así falla, es que
    // alguien tocó la base de datos a mano: mejor enterarse ahora.
    layout: layoutSchema.parse(upgradeLayout(JSON.parse(row.doc))),
    createdAt: row.created_at,
    updatedAt: row.updated_at,
  };
}
