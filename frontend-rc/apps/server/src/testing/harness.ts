import { randomBytes } from "node:crypto";
import { MockJasoRc, type MockDevice } from "@jaso-panel/mock-jaso-rc";
import Database from "better-sqlite3";
import type { FastifyInstance } from "fastify";
import type { AssetRepo } from "../assets/repo.js";
import { buildApp, buildDeps } from "../app.js";
import { createSession } from "../auth/sessions.js";
import type { Config } from "../config.js";
import { migrate } from "../db/index.js";
import type { LayoutRepo } from "../layouts/repo.js";

export interface Harness {
  app: FastifyInstance;
  mock: MockJasoRc;
  /** Cabecera de sesión del editor. */
  cookie: string;
  /** Repos, para asertar contra el estado sin pasar por HTTP. */
  layouts: LayoutRepo;
  assets: AssetRepo;
  close(): Promise<void>;
}

export async function makeHarness(
  devices?: MockDevice[],
  overrides: Partial<Config> = {},
): Promise<Harness> {
  const mock = new MockJasoRc();
  await mock.listen(0);
  if (devices) mock.setDevices(devices);

  const db = new Database(":memory:");
  migrate(db);

  const config: Config = {
    host: "127.0.0.1",
    port: 0,
    dataDir: "/tmp",
    dbPath: ":memory:",
    sessionTtlMs: 3600_000,
    secret: randomBytes(32),
    secureCookies: false,
    statusPollIntervalMs: 5_000,
    ...overrides,
  };

  const deps = buildDeps(db, config);
  const app = await buildApp(deps);

  return {
    app,
    mock,
    cookie: `jaso_panel_session=${createSession(db, config.sessionTtlMs)}`,
    layouts: deps.layouts,
    assets: deps.assets,
    async close() {
      await app.close();
      await mock.close();
    },
  };
}
