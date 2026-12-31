import { layoutSchema } from "@jaso-panel/shared";
import { SqliteError } from "better-sqlite3";
import type { FastifyInstance } from "fastify";
import { z } from "zod";
import { validateLayout } from "../layouts/validate.js";
import type { AppDeps } from "../app.js";

const idParams = z.object({ id: z.string().min(1) });

export function registerLayoutRoutes(app: FastifyInstance, { layouts, servers, registry }: AppDeps): void {
  const admin = { preHandler: app.requireAdmin };

  app.get("/api/layouts", admin, async (_request, reply) =>
    reply.send({ layouts: layouts.list().map(({ layout: _, ...meta }) => meta) }),
  );

  app.get("/api/layouts/:id", admin, async (request, reply) => {
    const { id } = idParams.parse(request.params);
    const record = layouts.get(id);
    if (!record) return reply.code(404).send({ error: "layout no encontrado" });
    return reply.send(record);
  });

  app.post("/api/layouts", admin, async (request, reply) => {
    const parsed = layoutSchema.safeParse(request.body);
    if (!parsed.success) return reply.code(400).send({ error: firstIssue(parsed.error) });

    try {
      return reply.code(201).send(layouts.create(parsed.data));
    } catch (err) {
      if (isUniqueViolation(err)) return reply.code(409).send({ error: "ya existe un layout con ese nombre" });
      throw err;
    }
  });

  app.put("/api/layouts/:id", admin, async (request, reply) => {
    const { id } = idParams.parse(request.params);
    const parsed = layoutSchema.safeParse(request.body);
    if (!parsed.success) return reply.code(400).send({ error: firstIssue(parsed.error) });

    try {
      const updated = layouts.update(id, parsed.data);
      if (!updated) return reply.code(404).send({ error: "layout no encontrado" });
      return reply.send(updated);
    } catch (err) {
      if (isUniqueViolation(err)) return reply.code(409).send({ error: "ya existe un layout con ese nombre" });
      throw err;
    }
  });

  app.delete("/api/layouts/:id", admin, async (request, reply) => {
    const { id } = idParams.parse(request.params);
    try {
      if (!layouts.delete(id)) return reply.code(404).send({ error: "layout no encontrado" });
      return reply.code(204).send();
    } catch (err) {
      // La clave foránea es RESTRICT: borrar el layout de una tablet colgada en la pared
      // la dejaría inservible sin que nadie se entere hasta la mañana siguiente.
      if (err instanceof SqliteError && err.code === "SQLITE_CONSTRAINT_FOREIGNKEY") {
        return reply.code(409).send({ error: "hay paneles usando este layout" });
      }
      throw err;
    }
  });

  /** Qué widgets apuntan a equipos o comandos que ya no existen. */
  app.get("/api/layouts/:id/validation", admin, async (request, reply) => {
    const { id } = idParams.parse(request.params);
    const record = layouts.get(id);
    if (!record) return reply.code(404).send({ error: "layout no encontrado" });

    return reply.send(await validateLayout(record.layout, servers, registry));
  });
}

function isUniqueViolation(err: unknown): boolean {
  return err instanceof SqliteError && err.code === "SQLITE_CONSTRAINT_UNIQUE";
}

function firstIssue(error: z.ZodError): string {
  const issue = error.issues[0];
  return issue ? `${issue.path.join(".")}: ${issue.message}` : "layout inválido";
}
