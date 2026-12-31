import cookie from "@fastify/cookie";
import Fastify, { type FastifyInstance, type FastifyReply, type FastifyRequest } from "fastify";
import { AssetRepo } from "./assets/repo.js";
import { SESSION_COOKIE, isSessionValid } from "./auth/sessions.js";
import { DeviceLock } from "./commands/lock.js";
import type { Config } from "./config.js";
import type { Db } from "./db/index.js";
import { LayoutRepo } from "./layouts/repo.js";
import { PanelRepo } from "./panels/repo.js";
import { registerAssetRoutes } from "./routes/assets.js";
import { registerAuthRoutes } from "./routes/auth.js";
import { registerLayoutRoutes } from "./routes/layouts.js";
import { registerPanelRoutes } from "./routes/panel.js";
import { registerPanelAdminRoutes } from "./routes/panels.js";
import { registerServerRoutes } from "./routes/servers.js";
import { ServerRegistry } from "./servers/registry.js";
import { ServerRepo } from "./servers/repo.js";
import { StatusEngine, registrySource } from "./status/engine.js";

export interface AppDeps {
  db: Db;
  config: Config;
  servers: ServerRepo;
  registry: ServerRegistry;
  layouts: LayoutRepo;
  panels: PanelRepo;
  assets: AssetRepo;
  lock: DeviceLock;
  status: StatusEngine;
}

declare module "fastify" {
  interface FastifyInstance {
    requireAdmin: (request: FastifyRequest, reply: FastifyReply) => Promise<void>;
  }
}

export function buildDeps(db: Db, config: Config): AppDeps {
  const servers = new ServerRepo(db, config.secret);
  const registry = new ServerRegistry(servers);
  return {
    db,
    config,
    servers,
    registry,
    layouts: new LayoutRepo(db),
    panels: new PanelRepo(db),
    assets: new AssetRepo(db, config.dataDir),
    lock: new DeviceLock(),
    status: new StatusEngine(registrySource(registry), { intervalMs: config.statusPollIntervalMs }),
  };
}

export async function buildApp(deps: AppDeps): Promise<FastifyInstance> {
  const app = Fastify({
    logger: { level: process.env["JASO_PANEL_LOG_LEVEL"] ?? "info" },
    // No se confía en `X-Forwarded-For`: `request.ip` debe ser la IP real del cliente,
    // porque el freno del login se apoya en ella. Ponerlo a `true` sin un proxy de
    // confianza delante permitiría a cualquiera falsear su IP y esquivar el bloqueo.
    trustProxy: false,
  });

  await app.register(cookie);

  app.decorate("requireAdmin", async (request: FastifyRequest, reply: FastifyReply) => {
    const sessionId = request.cookies[SESSION_COOKIE];
    if (!sessionId || !isSessionValid(deps.db, sessionId)) {
      await reply.code(401).send({ error: "sesión no válida o caducada" });
    }
  });

  app.get("/api/health", async () => ({ status: "ok" }));

  registerAuthRoutes(app, deps);
  registerServerRoutes(app, deps);
  registerLayoutRoutes(app, deps);
  registerAssetRoutes(app, deps);
  registerPanelAdminRoutes(app, deps);
  registerPanelRoutes(app, deps);

  app.addHook("onClose", async () => {
    await deps.status.close();
    await deps.registry.closeAll();
  });

  return app;
}
