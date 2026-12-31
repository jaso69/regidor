import type { FastifyBaseLogger, FastifyInstance, FastifyReply } from "fastify";
import { z } from "zod";
import { JasoRcError } from "../jasorc/errors.js";
import type { TokenCapability } from "../jasorc/client.js";
import type { AppDeps } from "../app.js";

const baseUrlSchema = z
  .string()
  .trim()
  .refine((raw) => {
    try {
      const url = new URL(raw);
      return url.protocol === "http:" || url.protocol === "https:";
    } catch {
      return false;
    }
  }, "la URL debe ser http:// o https://");

const createBody = z.object({
  name: z.string().trim().min(1),
  baseUrl: baseUrlSchema,
  token: z.string().min(1),
  caCert: z.string().optional(),
  insecure: z.boolean().optional(),
});

const updateBody = z.object({
  name: z.string().trim().min(1).optional(),
  baseUrl: baseUrlSchema.optional(),
  token: z.string().min(1).optional(),
  caCert: z.string().nullable().optional(),
  insecure: z.boolean().optional(),
});

const idParams = z.object({ id: z.string().min(1) });

export function registerServerRoutes(app: FastifyInstance, { servers, registry }: AppDeps): void {
  const admin = { preHandler: app.requireAdmin };

  app.get("/api/servers", admin, async (_request, reply) => reply.send({ servers: servers.list() }));

  app.get("/api/servers/:id", admin, async (request, reply) => {
    const { id } = idParams.parse(request.params);
    const server = servers.get(id);
    if (!server) return reply.code(404).send({ error: "servidor no encontrado" });
    return reply.send(server);
  });

  app.post("/api/servers", admin, async (request, reply) => {
    const parsed = createBody.safeParse(request.body);
    if (!parsed.success) return reply.code(400).send({ error: firstIssue(parsed.error) });

    if (servers.list().some((s) => s.name === parsed.data.name)) {
      return reply.code(409).send({ error: "ya existe un servidor con ese nombre" });
    }

    const server = servers.create(parsed.data);
    // El alta no falla si el servidor está caído: se guarda y el diagnóstico lo dirá.
    // Un integrador da de alta la sala antes de que el equipo esté enchufado.
    const capability = await probeCapability(request.log, servers, registry, server.id);
    return reply.code(201).send({ ...servers.get(server.id)!, capability });
  });

  app.patch("/api/servers/:id", admin, async (request, reply) => {
    const { id } = idParams.parse(request.params);
    const parsed = updateBody.safeParse(request.body);
    if (!parsed.success) return reply.code(400).send({ error: firstIssue(parsed.error) });

    const updated = servers.update(id, parsed.data);
    if (!updated) return reply.code(404).send({ error: "servidor no encontrado" });

    // La URL, el token o el TLS pueden haber cambiado: el cliente cacheado ya no sirve.
    registry.invalidate(id);
    await probeCapability(request.log, servers, registry, id);
    return reply.send(servers.get(id)!);
  });

  app.delete("/api/servers/:id", admin, async (request, reply) => {
    const { id } = idParams.parse(request.params);
    if (!servers.delete(id)) return reply.code(404).send({ error: "servidor no encontrado" });
    registry.invalidate(id);
    return reply.code(204).send();
  });

  app.get("/api/servers/:id/devices", admin, async (request, reply) => {
    const { id } = idParams.parse(request.params);
    if (!servers.get(id)) return reply.code(404).send({ error: "servidor no encontrado" });

    const force = (request.query as { refresh?: string }).refresh === "1";
    try {
      return reply.send({ devices: await registry.devices(id, { force }) });
    } catch (err) {
      return sendJasoRcError(reply, err);
    }
  });

  /**
   * Por qué existe: un 403 puede significar «tu IP no está en `allow_cidrs`» o «tu token es
   * de solo lectura», y un 401 puede parecer un servidor caído. Sin esta pantalla, el
   * integrador persigue el fallo equivocado. Aquí cada cosa se dice por su nombre.
   */
  app.get("/api/servers/:id/diagnostics", admin, async (request, reply) => {
    const { id } = idParams.parse(request.params);
    const server = servers.get(id);
    if (!server) return reply.code(404).send({ error: "servidor no encontrado" });

    const health = await attempt(() => registry.client(id).health());
    const devices = await attempt(() => registry.devices(id, { force: true }));

    // El diagnóstico informa de lo que acaba de comprobar, nunca de lo que recuerda.
    // Un token revocado que sigue marcado `full` haría que el editor ofreciera botones
    // de acción sobre una credencial rota.
    const capability: TokenCapability =
      devices.ok && devices.value.length > 0
        ? await probeCapability(request.log, servers, registry, id)
        : "unknown";

    return reply.send({
      baseUrl: server.baseUrl,
      tls: {
        https: server.baseUrl.startsWith("https:"),
        certificateVerified: !server.insecure,
        customCa: server.hasCaCert,
      },
      health: health.ok ? { ok: true } : { ok: false, ...describe(health.error) },
      devices: devices.ok
        ? { ok: true, count: devices.value.length }
        : { ok: false, ...describe(devices.error) },
      capability,
    });
  });
}

/**
 * Sondea si el token puede ejecutar comandos. Necesita al menos un equipo; con la
 * instalación vacía queda `unknown` y se resolverá sola al primer comando real.
 * Nunca hace fallar la petición que lo invoca: es información, no un requisito.
 */
async function probeCapability(
  log: FastifyBaseLogger,
  servers: AppDeps["servers"],
  registry: AppDeps["registry"],
  id: string,
): Promise<TokenCapability> {
  try {
    // Sin `force`: quien llama acaba de invalidar la caché o de refrescarla.
    const devices = await registry.devices(id);
    if (devices.length === 0) return "unknown";

    const capability = await registry.client(id).probeTokenCapability(devices[0]!.id);
    servers.setCapability(id, capability);
    return capability;
  } catch (err) {
    log.warn({ err, serverId: id }, "no se pudo sondear la capacidad del token");
    return "unknown";
  }
}

type Attempt<T> = { ok: true; value: T } | { ok: false; error: unknown };

async function attempt<T>(fn: () => Promise<T>): Promise<Attempt<T>> {
  try {
    return { ok: true, value: await fn() };
  } catch (error) {
    return { ok: false, error };
  }
}

function describe(error: unknown): { kind: string; message: string; detail?: string } {
  if (error instanceof JasoRcError) {
    return {
      kind: error.kind,
      message: error.message,
      ...(error.detail ? { detail: error.detail } : {}),
    };
  }
  return { kind: "server_error", message: String(error) };
}

function sendJasoRcError(reply: FastifyReply, err: unknown) {
  if (err instanceof JasoRcError) {
    return reply.code(502).send({ error: err.message, ...describe(err) });
  }
  throw err;
}

function firstIssue(error: z.ZodError): string {
  const issue = error.issues[0];
  return issue ? `${issue.path.join(".")}: ${issue.message}` : "petición inválida";
}
