import { SqliteError } from "better-sqlite3";
import type { FastifyInstance } from "fastify";
import { z } from "zod";
import type { AppDeps } from "../app.js";

const idParams = z.object({ id: z.string().min(1) });
const createBody = z.object({ name: z.string().trim().min(1), layoutId: z.string().min(1) });
const patchBody = z.object({ layoutId: z.string().min(1) });

/** Administración de paneles. El runtime de la tablet vive en `panel.ts`. */
export function registerPanelAdminRoutes(app: FastifyInstance, { panels, layouts }: AppDeps): void {
  const admin = { preHandler: app.requireAdmin };

  app.get("/api/panels", admin, async (_request, reply) => reply.send({ panels: panels.list() }));

  app.post("/api/panels", admin, async (request, reply) => {
    const parsed = createBody.safeParse(request.body);
    if (!parsed.success) return reply.code(400).send({ error: "nombre y layoutId obligatorios" });
    if (!layouts.get(parsed.data.layoutId)) return reply.code(400).send({ error: "ese layout no existe" });

    try {
      return reply.code(201).send(panels.create(parsed.data.name, parsed.data.layoutId));
    } catch (err) {
      if (err instanceof SqliteError && err.code === "SQLITE_CONSTRAINT_UNIQUE") {
        return reply.code(409).send({ error: "ya existe un panel con ese nombre" });
      }
      throw err;
    }
  });

  app.patch("/api/panels/:id", admin, async (request, reply) => {
    const { id } = idParams.parse(request.params);
    const parsed = patchBody.safeParse(request.body);
    if (!parsed.success) return reply.code(400).send({ error: "layoutId obligatorio" });
    if (!layouts.get(parsed.data.layoutId)) return reply.code(400).send({ error: "ese layout no existe" });

    if (!panels.setLayout(id, parsed.data.layoutId)) {
      return reply.code(404).send({ error: "panel no encontrado" });
    }
    return reply.send(panels.get(id)!);
  });

  app.delete("/api/panels/:id", admin, async (request, reply) => {
    const { id } = idParams.parse(request.params);
    if (!panels.delete(id)) return reply.code(404).send({ error: "panel no encontrado" });
    return reply.code(204).send();
  });

  /**
   * El código se muestra **una sola vez** en el editor, como el token de `jaso-rc -gen-token`.
   * Vive diez minutos y solo sirve una vez.
   */
  app.post("/api/panels/:id/pairing-code", admin, async (request, reply) => {
    const { id } = idParams.parse(request.params);
    if (!panels.get(id)) return reply.code(404).send({ error: "panel no encontrado" });

    panels.purgeExpiredCodes();
    return reply.send(panels.createPairingCode(id));
  });

  /** La tablet arrancada de la pared deja de valer, y las demás siguen funcionando. */
  app.post("/api/panels/:id/revoke", admin, async (request, reply) => {
    const { id } = idParams.parse(request.params);
    if (!panels.revoke(id)) return reply.code(404).send({ error: "panel no encontrado" });
    return reply.send(panels.get(id)!);
  });
}
