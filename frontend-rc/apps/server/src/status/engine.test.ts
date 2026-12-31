import type { DeviceRef, DeviceStatus, StatusSnapshot } from "@jaso-panel/shared";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { JasoRcError } from "../jasorc/errors.js";
import { StatusEngine, type StatusSource } from "./engine.js";

const INTERVAL = 40;
const proyector: DeviceRef = { serverId: "s1", deviceId: "proyector" };
const luz: DeviceRef = { serverId: "s1", deviceId: "luz" };

/** Cuenta lecturas por equipo y deja al test decidir qué contesta cada una. */
function fakeSource(): StatusSource & { reads: Record<string, number>; answer: (ref: DeviceRef) => Promise<DeviceStatus> } {
  const self = {
    reads: {} as Record<string, number>,
    answer: (_ref: DeviceRef): Promise<DeviceStatus> => Promise.resolve({ reachable: true, power: "on" }),
    read(ref: DeviceRef) {
      self.reads[ref.deviceId] = (self.reads[ref.deviceId] ?? 0) + 1;
      return self.answer(ref);
    },
  };
  return self;
}

let source: ReturnType<typeof fakeSource>;
let engine: StatusEngine;

beforeEach(() => {
  vi.useFakeTimers();
  source = fakeSource();
  // Sin dispersión: el jitter existe para descorrelacionar equipos en producción, no para
  // que un test tenga que adivinar cuándo cae el siguiente ciclo.
  engine = new StatusEngine(source, { intervalMs: INTERVAL, random: () => 0 });
});

afterEach(async () => {
  await engine.close();
  vi.useRealTimers();
});

/** Recoge lo que le llega a un suscriptor. */
function collector(): ((s: StatusSnapshot) => void) & { seen: StatusSnapshot[] } {
  const seen: StatusSnapshot[] = [];
  const fn = (s: StatusSnapshot) => void seen.push(s);
  return Object.assign(fn, { seen });
}

describe("un sondeo por equipo y ciclo", () => {
  it("veinte tablets mirando la misma sala son un GET /status, no veinte", async () => {
    const clients = Array.from({ length: 20 }, () => collector());
    for (const client of clients) engine.subscribe([proyector], client);

    await vi.advanceTimersByTimeAsync(0);
    expect(source.reads["proyector"]).toBe(1);

    await vi.advanceTimersByTimeAsync(INTERVAL * 3);
    expect(source.reads["proyector"]).toBe(4);

    // Y las veinte recibieron las cuatro lecturas: compartir el sondeo no es servir menos.
    for (const client of clients) expect(client.seen).toHaveLength(4);
  });

  it("dos equipos del mismo panel se sondean cada uno lo suyo", async () => {
    engine.subscribe([proyector, luz], collector());
    await vi.advanceTimersByTimeAsync(0);

    expect(source.reads).toEqual({ proyector: 1, luz: 1 });
  });

  it("un ref repetido en el layout no se sondea dos veces", async () => {
    engine.subscribe([proyector, proyector], collector());
    await vi.advanceTimersByTimeAsync(0);

    expect(source.reads["proyector"]).toBe(1);
  });
});

describe("el ciclo se para cuando nadie mira", () => {
  it("la última baja apaga el sondeo", async () => {
    const unsubscribe = engine.subscribe([proyector], collector());
    await vi.advanceTimersByTimeAsync(0);
    expect(source.reads["proyector"]).toBe(1);

    unsubscribe();
    await vi.advanceTimersByTimeAsync(INTERVAL * 10);

    // Un panel descolgado de la pared deja de costarle nada a jaso-rc.
    expect(source.reads["proyector"]).toBe(1);
  });

  it("mientras quede un cliente, el ciclo sigue", async () => {
    const unsubscribe = engine.subscribe([proyector], collector());
    const quedan = collector();
    engine.subscribe([proyector], quedan);

    await vi.advanceTimersByTimeAsync(0);
    unsubscribe();
    await vi.advanceTimersByTimeAsync(INTERVAL);

    expect(source.reads["proyector"]).toBe(2);
    expect(quedan.seen).toHaveLength(2);
  });
});

describe("la última lectura se guarda", () => {
  it("el que llega tarde se engancha a lo cacheado, sin provocar una lectura", async () => {
    engine.subscribe([proyector], collector());
    await vi.advanceTimersByTimeAsync(0);

    engine.subscribe([proyector], collector());
    await vi.advanceTimersByTimeAsync(0);

    expect(source.reads["proyector"]).toBe(1);
    expect(engine.known([proyector])[0]!.status).toEqual({ reachable: true, power: "on" });
  });

  it("volver con la caché fresca espera lo que quedaba de ciclo", async () => {
    const unsubscribe = engine.subscribe([proyector], collector());
    await vi.advanceTimersByTimeAsync(0);
    unsubscribe();

    await vi.advanceTimersByTimeAsync(INTERVAL - 10);
    engine.subscribe([proyector], collector());
    await vi.advanceTimersByTimeAsync(0);
    expect(source.reads["proyector"]).toBe(1);

    await vi.advanceTimersByTimeAsync(10);
    expect(source.reads["proyector"]).toBe(2);
  });

  it("volver con la caché rancia lee ya: la pantalla no puede quedarse en blanco", async () => {
    const unsubscribe = engine.subscribe([proyector], collector());
    await vi.advanceTimersByTimeAsync(0);
    unsubscribe();

    await vi.advanceTimersByTimeAsync(INTERVAL * 5);
    engine.subscribe([proyector], collector());
    await vi.advanceTimersByTimeAsync(0);

    expect(source.reads["proyector"]).toBe(2);
  });

  it("un equipo que nadie ha leído todavía se anuncia sin estado, no se inventa", () => {
    expect(engine.known([proyector])).toEqual([{ ref: proyector, at: 0, status: null }]);
  });
});

describe("«no pude preguntar» y «el equipo está caído» son cosas distintas", () => {
  it("reachable:false es una respuesta: llega como estado, sin error", async () => {
    source.answer = () => Promise.resolve({ reachable: false, error: "dial tcp: connection refused" });
    engine.subscribe([proyector], collector());
    await vi.advanceTimersByTimeAsync(0);

    const [snapshot] = engine.known([proyector]);
    expect(snapshot!.status).toMatchObject({ reachable: false });
    expect(snapshot!.error).toBeUndefined();
  });

  it("un fallo de red no deja un estado rancio en pantalla", async () => {
    source.answer = () => Promise.resolve({ reachable: true, power: "on" });
    engine.subscribe([proyector], collector());
    await vi.advanceTimersByTimeAsync(0);

    source.answer = () => Promise.reject(new JasoRcError("unreachable"));
    await vi.advanceTimersByTimeAsync(INTERVAL);

    // Enseñar «encendido» de hace un ciclo junto a un aviso de fallo llevaría a alguien a
    // pulsar «apagar» sobre un proyector que ya está apagado.
    const [snapshot] = engine.known([proyector]);
    expect(snapshot!.status).toBeNull();
    expect(snapshot!.error).toEqual({
      kind: "unreachable",
      message: expect.stringContaining("No se puede contactar"),
      retryable: true,
    });
  });

  it("el ciclo sobrevive al error: sigue reintentando", async () => {
    source.answer = () => Promise.reject(new JasoRcError("device_error"));
    const client = collector();
    engine.subscribe([proyector], client);

    await vi.advanceTimersByTimeAsync(INTERVAL * 2);
    expect(source.reads["proyector"]).toBe(3);
    expect(client.seen).toHaveLength(3);
  });

  it("un servidor borrado mientras un panel lo mira no tumba el motor", async () => {
    // `registry.client()` lanza síncronamente, no rechaza una promesa.
    source.answer = () => {
      throw new Error("servidor desconocido: s1");
    };
    engine.subscribe([proyector], collector());
    await vi.advanceTimersByTimeAsync(0);

    expect(engine.known([proyector])[0]!.error).toMatchObject({ kind: "server_error", retryable: false });
  });
});
