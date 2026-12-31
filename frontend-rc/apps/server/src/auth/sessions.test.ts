import Database from "better-sqlite3";
import { beforeEach, describe, expect, it } from "vitest";
import { migrate, type Db } from "../db/index.js";
import { createSession, destroySession, isSessionValid, purgeExpiredSessions } from "./sessions.js";

let db: Db;

beforeEach(() => {
  db = new Database(":memory:");
  migrate(db);
});

describe("sesiones", () => {
  it("acepta la que acaba de crear", () => {
    const id = createSession(db, 3600_000);
    expect(isSessionValid(db, id)).toBe(true);
  });

  it("rechaza una inventada", () => {
    createSession(db, 3600_000);
    expect(isSessionValid(db, "no-existo")).toBe(false);
  });

  it("da un identificador nuevo en cada login", () => {
    expect(createSession(db, 3600_000)).not.toBe(createSession(db, 3600_000));
  });

  it("no guarda el identificador en claro", () => {
    const id = createSession(db, 3600_000);
    const rows = db.prepare("SELECT id_sha256 FROM sessions").all() as { id_sha256: string }[];
    expect(rows).toHaveLength(1);
    expect(rows[0]!.id_sha256).not.toBe(id);
  });

  it("caduca de forma absoluta, aunque se siga usando", () => {
    const now = 1_000_000;
    const id = createSession(db, 1000, now);
    expect(isSessionValid(db, id, now + 999)).toBe(true);
    expect(isSessionValid(db, id, now + 1000)).toBe(false);
  });

  it("el logout la invalida en servidor", () => {
    const id = createSession(db, 3600_000);
    destroySession(db, id);
    expect(isSessionValid(db, id)).toBe(false);
  });

  it("purga solo las caducadas", () => {
    const now = 1_000_000;
    createSession(db, 1000, now);
    const viva = createSession(db, 10_000, now);

    expect(purgeExpiredSessions(db, now + 2000)).toBe(1);
    expect(isSessionValid(db, viva, now + 2000)).toBe(true);
  });
});
