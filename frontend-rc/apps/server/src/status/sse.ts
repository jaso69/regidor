import type { FastifyReply, FastifyRequest } from "fastify";

/** Un proxy silencioso mata una conexión ociosa mucho antes que el intervalo de sondeo. */
const HEARTBEAT_MS = 20_000;

/** Sugerencia de reconexión para un `EventSource`. Nuestro cliente usa su propio backoff. */
const RETRY_MS = 2_000;

export interface SseStream {
  send(event: string, data: unknown): void;
  /** Cierra el flujo desde el servidor. Idempotente. */
  close(): void;
  onClose(handler: () => void): void;
}

/**
 * Abre un flujo SSE sobre la respuesta cruda. Fastify se aparta con `hijack()`: a partir
 * de ahí nadie más va a escribir en este socket.
 */
export function openSseStream(request: FastifyRequest, reply: FastifyReply): SseStream {
  reply.hijack();
  reply.raw.writeHead(200, {
    "content-type": "text/event-stream; charset=utf-8",
    "cache-control": "no-cache, no-transform",
    connection: "keep-alive",
    // nginx bufferiza `text/event-stream` por defecto y el flujo no llega nunca al cliente.
    "x-accel-buffering": "no",
  });
  reply.raw.write(`retry: ${RETRY_MS}\n\n`);

  const handlers: (() => void)[] = [];
  let closed = false;

  const heartbeat = setInterval(() => {
    if (!closed) reply.raw.write(": ping\n\n");
  }, HEARTBEAT_MS);

  const close = () => {
    if (closed) return;
    closed = true;
    clearInterval(heartbeat);
    for (const handler of handlers) handler();
    reply.raw.end();
  };

  // La tablet se apaga, se va el wifi, o el servidor cierra: los tres acaban aquí.
  request.raw.on("close", close);
  reply.raw.on("error", close);

  return {
    send(event, data) {
      if (closed) return;
      reply.raw.write(`event: ${event}\ndata: ${JSON.stringify(data)}\n\n`);
    },
    close,
    onClose(handler) {
      handlers.push(handler);
    },
  };
}
