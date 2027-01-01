import { deviceRefsOf, findWidget, refKey, refsOfWidget, triggerSchema, type StepResult } from "@jaso-panel/shared";
import type { FastifyInstance, FastifyReply, FastifyRequest } from "fastify";
import { z } from "zod";
import { WidgetExecutionError, executeWidget } from "../commands/execute.js";
import { validateLayout } from "../layouts/validate.js";
import type { PanelView } from "../panels/repo.js";
import { openSseStream, type SseStream } from "../status/sse.js";
import type { AppDeps } from "../app.js";

const pairBody = z.object({ code: z.string().trim().min(1) });
const executeBody = z.object({ value: z.unknown().optional(), trigger: triggerSchema.optional(), commands: z.array(z.string()).optional() });
const widgetParams = z.object({ widgetId: z.string().min(1) });

declare module "fastify" {
  interface FastifyRequest {
    panel?: PanelView;
  }
}

/**
 * La API que consume una tablet de pared. No usa la cookie del editor: una credencial
 * propia, opaca y revocable por panel. Una tablet solo puede leer su layout y ejecutar
 * los widgets que ese layout contiene.
 */
export function registerPanelRoutes(app: FastifyInstance, deps: AppDeps): void {
  const { panels, layouts, servers, registry, lock, status } = deps;

  /** Un flujo SSE nunca está ocioso, así que `app.close()` lo esperaría para siempre. */
  const openStreams = new Set<SseStream>();
  app.addHook("onClose", async () => {
    for (const stream of [...openStreams]) stream.close();
  });

  const requirePanel = async (request: FastifyRequest, reply: FastifyReply) => {
    const header = request.headers.authorization;
    const credential = header?.startsWith("Bearer ") ? header.slice("Bearer ".length) : undefined;
    const panel = credential ? panels.authenticate(credential) : undefined;

    if (!panel) {
      await reply
        .code(401)
        .header("WWW-Authenticate", 'Bearer realm="jaso-panel"')
        .send({ error: "panel no emparejado" });
      return;
    }
    request.panel = panel;
  };

  /** Único endpoint del runtime sin credencial: es el que la entrega. */
  app.post("/api/panel/pair", async (request, reply) => {
    const parsed = pairBody.safeParse(request.body);
    if (!parsed.success) return reply.code(400).send({ error: "falta el código" });

    const redeemed = panels.redeemPairingCode(parsed.data.code);
    if (!redeemed) return reply.code(401).send({ error: "código no válido o caducado" });

    const panel = panels.get(redeemed.panelId)!;
    request.log.info({ panelId: panel.id }, "panel emparejado");
    return reply.send({ credential: redeemed.credential, panel });
  });

  app.get("/api/panel/me", { preHandler: requirePanel }, async (request, reply) => {
    const panel = request.panel!;
    const record = layouts.get(panel.layoutId);
    if (!record) return reply.code(500).send({ error: "el panel no tiene layout" });

    const validation = await validateLayout(record.layout, servers, registry);
    return reply.send({
      panel: { id: panel.id, name: panel.name },
      layout: record.layout,
      // El runtime pinta deshabilitados los widgets rotos y no lanza la petición.
      brokenWidgets: validation.problems,
      capabilities: capabilitiesFor(record.layout, servers),
    });
  });

  /**
   * Estado en vivo de los equipos del panel. No lleva `:id`: la tablet se identifica por
   * su credencial, como en todo el runtime, y así no puede pedir el flujo de otra sala.
   *
   * Veinte tablets abren veinte flujos y jaso-rc sigue viendo un `GET /status` por equipo
   * y ciclo. El motor lo garantiza; este endpoint solo reparte.
   */
  app.get("/api/panel/stream", { preHandler: requirePanel }, async (request, reply) => {
    const panel = request.panel!;
    const record = layouts.get(panel.layoutId);
    if (!record) return reply.code(500).send({ error: "el panel no tiene layout" });

    const refs = deviceRefsOf(record.layout);
    const own = new Set(refs.map(refKey));
    const stream = openSseStream(request, reply);
    openStreams.add(stream);

    // Lo primero, todo lo que ya se sabe: la tablet número veinte pinta la sala entera
    // —incluido qué equipos están ocupados ahora mismo— sin que jaso-rc se entere de que
    // ha llegado.
    stream.send("snapshot", {
      type: "snapshot",
      devices: status.known(refs),
      busy: lock.busyRefs().filter((ref) => own.has(refKey(ref))),
    });

    const unsubscribe = status.subscribe(refs, (device) => stream.send("update", { type: "update", device }));
    // El candado es global: se filtra a los equipos de este layout, o la tablet del Aula 3
    // se enteraría de que el auditorio está ocupado.
    const stopBusy = lock.onBusyChange((ref, busy) => {
      if (own.has(refKey(ref))) stream.send("busy", { type: "busy", ref, busy });
    });
    stream.onClose(() => {
      unsubscribe();
      stopBusy();
      openStreams.delete(stream);
    });
  });

  app.post(
    "/api/panel/widgets/:widgetId/execute",
    { preHandler: requirePanel },
    async (request, reply) => {
      const panel = request.panel!;
      const { widgetId } = widgetParams.parse(request.params);
      const parsed = executeBody.safeParse(request.body ?? {});
      if (!parsed.success) return reply.code(400).send({ error: "cuerpo inválido" });

      const record = layouts.get(panel.layoutId);
      if (!record) return reply.code(500).send({ error: "el panel no tiene layout" });

      let results: StepResult[];
      try {
        results = await executeWidget(record.layout, widgetId, parsed.data, { registry, lock });
      } catch (err) {
        if (err instanceof WidgetExecutionError) {
          return reply.code(err.code === "not_found" ? 404 : 400).send({ error: err.message });
        }
        throw err;
      }

      // Un botón o un slider son una sola acción: si el equipo no respondió, la petición no
      // hizo nada y se dice con un 502 «el equipo no respondió», no con un 200 a medias. Una
      // macro, o una matriz, siempre responde 200 con el parte: apagó lo que pudo, y no callar lo que no.
      const widget = findWidget(record.layout, widgetId)!;
      const fallo = widget.kind !== "macro" && widget.kind !== "matrix" && !results[0]!.ok ? results[0] : undefined;
      if (fallo && !fallo.ok) {
        return reply.code(502).send({
          error: fallo.error.message,
          kind: fallo.error.kind,
          retryable: fallo.error.retryable,
        });
      }

      return reply.send({ results });
    },
  );
}

/**
 * Qué puede hacer el panel en cada servidor que su layout toca. Un token `readonly` no
 * ejecuta comandos (§3.2): el runtime esconde las acciones en vez de fallar con un 403.
 */
function capabilitiesFor(
  layout: Parameters<typeof validateLayout>[0],
  servers: AppDeps["servers"],
): Record<string, string> {
  const capabilities: Record<string, string> = {};
  for (const page of layout.pages) {
    for (const widget of page.widgets) {
      for (const ref of refsOfWidget(widget)) {
        const server = servers.get(ref.serverId);
        if (server) capabilities[ref.serverId] = server.capability;
      }
    }
  }
  return capabilities;
}
