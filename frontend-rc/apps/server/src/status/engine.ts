import { refKey, type DeviceRef, type DeviceStatus, type StatusSnapshot } from "@jaso-panel/shared";
import { JasoRcError } from "../jasorc/errors.js";
import type { ServerRegistry } from "../servers/registry.js";

/**
 * jaso-rc habla con los equipos por sockets que serializa uno a uno, y su propio `status`
 * tiene un timeout de 5 s (§4.4). Sondear más rápido que eso no da un dato más fresco:
 * encola peticiones sobre un equipo que aún está contestando a la anterior.
 */
export const MIN_POLL_INTERVAL_MS = 5_000;

/**
 * Los equipos de un panel se suscriben todos en el mismo milisegundo, cuando la tablet
 * abre el flujo. Con un intervalo exacto se quedarían alineados para siempre y jaso-rc
 * recibiría toda la sala en ráfagas. Un 10 % de dispersión los descorrelaciona en pocos
 * ciclos sin que nadie note el retraso.
 */
const JITTER_FRACTION = 0.1;

/** De dónde sale un estado. Un adaptador, para que el motor se pueda probar sin red. */
export interface StatusSource {
  read(ref: DeviceRef): Promise<DeviceStatus>;
}

export function registrySource(registry: ServerRegistry): StatusSource {
  return {
    // `client()` lanza síncronamente si el servidor se borró mientras un panel lo miraba.
    read: async (ref) => registry.client(ref.serverId).getStatus(ref.deviceId),
  };
}

type Listener = (snapshot: StatusSnapshot) => void;

interface Watch {
  ref: DeviceRef;
  listeners: Set<Listener>;
  timer: NodeJS.Timeout | undefined;
}

export interface StatusEngineOptions {
  /** Sin suelo: el suelo lo pone `loadConfig`, y los tests necesitan ciclos de milisegundos. */
  intervalMs: number;
  now?: () => number;
  random?: () => number;
}

/**
 * Sondeo de estado compartido: **un** `GET /status` por equipo y ciclo, lo miren veinte
 * tablets o ninguna.
 *
 * Aquí es donde el servidor intermedio deja de ser un peaje. Veinte tablets de pared
 * mirando la misma sala son veinte clientes que no saben nada unos de otros; si cada una
 * sondease por su cuenta, jaso-rc recibiría veinte peticiones por ciclo sobre el mismo
 * socket serie. El motor cuenta suscriptores por equipo: el primero enciende el ciclo, el
 * último lo apaga, y los diecinueve del medio se enganchan a la última lectura cacheada.
 */
export class StatusEngine {
  private readonly watches = new Map<string, Watch>();
  private readonly snapshots = new Map<string, StatusSnapshot>();
  private readonly intervalMs: number;
  private readonly now: () => number;
  private readonly random: () => number;
  private closed = false;

  constructor(
    private readonly source: StatusSource,
    opts: StatusEngineOptions,
  ) {
    this.intervalMs = opts.intervalMs;
    this.now = opts.now ?? Date.now;
    this.random = opts.random ?? Math.random;
  }

  /**
   * Lo que ya se sabe de esos equipos, sin provocar ninguna lectura. Es lo primero que
   * recibe una tablet al conectarse: la número veinte pinta la sala entera sin que jaso-rc
   * se entere de que ha llegado.
   */
  known(refs: DeviceRef[]): StatusSnapshot[] {
    return refs.map((ref) => this.snapshots.get(refKey(ref)) ?? { ref, at: 0, status: null });
  }

  /** Devuelve la baja. Llamarla dos veces es inofensivo. */
  subscribe(refs: DeviceRef[], listener: Listener): () => void {
    if (this.closed) return () => undefined;

    const watched = new Map<string, Watch>();
    for (const ref of refs) {
      const key = refKey(ref);
      if (watched.has(key)) continue;

      let watch = this.watches.get(key);
      if (!watch) {
        watch = { ref, listeners: new Set(), timer: undefined };
        this.watches.set(key, watch);
      }
      watch.listeners.add(listener);
      watched.set(key, watch);

      // El primero enciende el ciclo. El resto se cuelga del que ya está en marcha.
      if (watch.listeners.size === 1) this.schedule(watch);
    }

    let done = false;
    return () => {
      if (done) return;
      done = true;
      for (const [key, watch] of watched) {
        watch.listeners.delete(listener);
        if (watch.listeners.size > 0) continue;
        // Nadie mira: se para. Un panel descolgado de la pared deja de costarle nada a
        // jaso-rc. La última lectura se conserva para quien vuelva.
        if (watch.timer) clearTimeout(watch.timer);
        this.watches.delete(key);
      }
    };
  }

  async close(): Promise<void> {
    this.closed = true;
    for (const watch of this.watches.values()) {
      if (watch.timer) clearTimeout(watch.timer);
      watch.listeners.clear();
    }
    this.watches.clear();
  }

  private schedule(watch: Watch): void {
    const snapshot = this.snapshots.get(refKey(watch.ref));
    const age = snapshot ? this.now() - snapshot.at : Infinity;

    // Un equipo que se acaba de leer no se relee porque llegue otra tablet: se espera lo
    // que le quedaba de ciclo. Uno frío se lee ya, que la pantalla está en blanco.
    const remaining = Math.max(0, this.intervalMs - age);
    const delay = remaining === 0 ? 0 : remaining + this.random() * this.intervalMs * JITTER_FRACTION;

    watch.timer = setTimeout(() => void this.poll(watch), delay);
    watch.timer.unref();
  }

  private async poll(watch: Watch): Promise<void> {
    watch.timer = undefined;
    if (this.closed || watch.listeners.size === 0) return;

    const snapshot = await this.read(watch.ref);
    const key = refKey(watch.ref);

    // La lectura tarda; en ese hueco el último cliente pudo colgar, o el motor cerrarse.
    // El dato se guarda igualmente: es bueno, y quien vuelva se lo encontrará caliente.
    this.snapshots.set(key, snapshot);
    if (this.closed || this.watches.get(key) !== watch) return;

    for (const listener of [...watch.listeners]) listener(snapshot);
    if (watch.listeners.size > 0) this.schedule(watch);
  }

  private async read(ref: DeviceRef): Promise<StatusSnapshot> {
    try {
      return { ref, at: this.now(), status: await this.source.read(ref) };
    } catch (err) {
      // `reachable: false` **no** llega por aquí: eso es un 200 y es una respuesta (§4.4).
      // Aquí solo cae lo que impide preguntar: la red, el token, un servidor borrado.
      const error =
        err instanceof JasoRcError
          ? { kind: err.kind, message: err.message, retryable: err.retryable }
          : { kind: "server_error" as const, message: "No se pudo consultar el equipo.", retryable: false };

      return { ref, at: this.now(), status: null, error };
    }
  }
}
