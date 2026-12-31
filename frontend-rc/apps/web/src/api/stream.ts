import type { DeviceRef, StatusEvent, StatusSnapshot } from "@jaso-panel/shared";

/**
 * Escalada de reconexión. Una tablet de pared vive años colgada de un wifi que se cae:
 * el techo tiene que ser bajo, para que vuelva sola en cuanto haya red, y el suelo no
 * tan bajo como para machacar un servidor que está arrancando.
 */
const BACKOFF_MS = [1_000, 2_000, 5_000, 10_000, 30_000];

export interface StreamHandlers {
  onSnapshot(devices: StatusSnapshot[], busy: DeviceRef[]): void;
  onUpdate(device: StatusSnapshot): void;
  /** Un equipo pasa a ocupado o vuelve a estar libre, lo haya pulsado esta tablet o cualquier otra. */
  onBusy(ref: DeviceRef, busy: boolean): void;
  /** El flujo está vivo, o se ha caído. La tablet lo dice en pantalla. */
  onConnected(connected: boolean): void;
  /** La credencial ya no vale: hay que volver a emparejar. */
  onUnauthorized(): void;
}

/**
 * Abre `GET /api/panel/stream` y reconecta sola hasta que se aborte.
 *
 * No usa `EventSource`, que no sabe mandar cabeceras: la credencial tendría que ir en el
 * query string y acabaría en el registro de acceso de cada proxy que haya por el camino.
 * Un lector de SSE sobre `fetch` cuesta veinte líneas y conserva el `Authorization`.
 */
export function openStatusStream(credential: string, handlers: StreamHandlers, signal: AbortSignal): void {
  void (async () => {
    let failures = 0;

    while (!signal.aborted) {
      try {
        const response = await fetch("/api/panel/stream", {
          headers: { authorization: `Bearer ${credential}` },
          signal,
        });

        if (response.status === 401) return handlers.onUnauthorized();
        if (!response.ok || !response.body) throw new Error(`el flujo respondió ${response.status}`);

        failures = 0;
        handlers.onConnected(true);
        await consume(response.body, handlers);

        // El servidor cerró el flujo limpiamente (se está reiniciando): se vuelve a entrar.
      } catch {
        // Abortado, sin red, o el servidor cayó. Los tres se tratan igual: reintentar.
      }

      if (signal.aborted) return;
      handlers.onConnected(false);
      await sleep(BACKOFF_MS[Math.min(failures++, BACKOFF_MS.length - 1)]!, signal);
    }
  })();
}

async function consume(body: ReadableStream<Uint8Array>, handlers: StreamHandlers): Promise<void> {
  const reader = body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";

  for (;;) {
    const { done, value } = await reader.read();
    if (done) return;

    buffer += decoder.decode(value, { stream: true });

    // Los marcos de SSE terminan en una línea en blanco. Un `read()` puede traer medio
    // marco, tres marcos, o un latido; nada garantiza que vengan enteros.
    let cut: number;
    while ((cut = buffer.indexOf("\n\n")) >= 0) {
      const event = parseFrame(buffer.slice(0, cut));
      buffer = buffer.slice(cut + 2);
      if (!event) continue;
      if (event.type === "snapshot") handlers.onSnapshot(event.devices, event.busy);
      else if (event.type === "busy") handlers.onBusy(event.ref, event.busy);
      else handlers.onUpdate(event.device);
    }
  }
}

/** `undefined` para lo que no lleva datos: el `retry:` inicial y los latidos (`: ping`). */
function parseFrame(raw: string): StatusEvent | undefined {
  const data = raw
    .split("\n")
    .find((line) => line.startsWith("data:"))
    ?.slice(5)
    .trim();
  if (data === undefined) return undefined;

  try {
    return JSON.parse(data) as StatusEvent;
  } catch {
    return undefined; // un marco corrupto no tira el flujo entero
  }
}

function sleep(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve) => {
    const timer = setTimeout(resolve, ms);
    signal.addEventListener("abort", () => {
      clearTimeout(timer);
      resolve();
    }, { once: true });
  });
}
