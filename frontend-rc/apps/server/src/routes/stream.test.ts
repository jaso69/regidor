import { LAYOUT_SCHEMA_VERSION, type Layout, type StatusSnapshot } from "@jaso-panel/shared";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import type { Config } from "../config.js";
import { makeHarness, type Harness } from "../testing/harness.js";

let h: Harness;
let origin: string;
let serverId: string;

const at = { x: 0, y: 0, w: 1, h: 1 };

async function arrancar(overrides: Partial<Config> = {}): Promise<void> {
  h = await makeHarness(
    [
      { id: "proyector", driver: "pjlink", host: "192.168.1.50", port: 4352, commands: ["power_on"], status: { power: "on", lamp: "1200 1" } },
      { id: "luz", driver: "dali-load", host: "", port: 0, commands: ["on", "level"], status: { level: 200 } },
      { id: "auditorio-proy", driver: "pjlink", host: "192.168.1.99", port: 4352, commands: ["power_off"] },
    ],
    overrides,
  );

  serverId = (
    await h.app.inject({
      method: "POST",
      url: "/api/servers",
      headers: { cookie: h.cookie },
      payload: { name: "planta-1", baseUrl: h.mock.baseUrl, token: h.mock.token },
    })
  ).json().id;

  origin = await h.app.listen({ port: 0, host: "127.0.0.1" });
}

afterEach(async () => {
  for (const client of abiertos) client.close();
  abiertos.length = 0;
  await h.close();
});

function aula3(): Layout {
  return {
    schemaVersion: LAYOUT_SCHEMA_VERSION,
    name: "Aula 3",
    pages: [
      {
        id: "p1",
        title: "Principal",
        columns: 6,
        widgets: [
          { ...at, id: "encender", kind: "button", label: "Encender", ref: { serverId, deviceId: "proyector" }, command: "power_on" },
          { ...at, id: "estado", kind: "status", ref: { serverId, deviceId: "proyector" } },
          { ...at, id: "nivel", kind: "slider", label: "Luz", ref: { serverId, deviceId: "luz" }, command: "level", param: "value", min: 0, max: 254, step: 1, display: "percent" },
        ],
      },
    ],
  };
}

async function emparejar(layout: Layout, nombre = "tablet"): Promise<string> {
  const layoutId = (
    await h.app.inject({ method: "POST", url: "/api/layouts", headers: { cookie: h.cookie }, payload: layout })
  ).json().id;

  const panelId = (
    await h.app.inject({ method: "POST", url: "/api/panels", headers: { cookie: h.cookie }, payload: { name: nombre, layoutId } })
  ).json().id;

  const code = (
    await h.app.inject({ method: "POST", url: `/api/panels/${panelId}/pairing-code`, headers: { cookie: h.cookie } })
  ).json().code;

  return (await h.app.inject({ method: "POST", url: "/api/panel/pair", payload: { code } })).json().credential;
}

// ---------------------------------------------------------------------------
// Un cliente SSE de verdad. Parsea el formato del cable a mano, sin reutilizar el
// del navegador: si el servidor deja de emitir marcos válidos, este test se entera.
// ---------------------------------------------------------------------------

interface Frame {
  event: string;
  data: {
    type: string;
    devices?: StatusSnapshot[];
    device?: StatusSnapshot;
    busy?: boolean | { deviceId: string }[];
    ref?: { deviceId: string };
  };
}

const abiertos: Stream[] = [];

/** Abre el flujo y resuelve cuando ya han llegado las cabeceras. Lee en segundo plano. */
async function conectar(credential: string): Promise<Stream> {
  const controller = new AbortController();
  const response = await fetch(`${origin}/api/panel/stream`, {
    headers: { authorization: `Bearer ${credential}` },
    signal: controller.signal,
  });

  const stream: Stream = {
    status: response.status,
    frames: [],
    close: () => controller.abort(),
    esperar(done) {
      if (done(stream.frames)) return Promise.resolve();
      return new Promise((resolve, reject) => {
        const timer = setTimeout(() => reject(new Error("el flujo no emitió lo esperado a tiempo")), 4_000);
        waiters.push(() => {
          if (!done(stream.frames)) return false;
          clearTimeout(timer);
          resolve();
          return true;
        });
      });
    },
  };

  const waiters: (() => boolean)[] = [];
  if (response.status !== 200 || !response.body) return stream;

  void (async () => {
    const decoder = new TextDecoder();
    let buffer = "";
    try {
      for await (const chunk of response.body as unknown as AsyncIterable<Uint8Array>) {
        buffer += decoder.decode(chunk, { stream: true });
        let cut: number;
        while ((cut = buffer.indexOf("\n\n")) >= 0) {
          const frame = parseFrame(buffer.slice(0, cut));
          buffer = buffer.slice(cut + 2);
          if (!frame) continue;
          stream.frames.push(frame);
          for (let i = waiters.length - 1; i >= 0; i--) if (waiters[i]!()) waiters.splice(i, 1);
        }
      }
    } catch {
      // `abort()` en el afterEach, o el servidor cerrando. Ninguna de las dos es un fallo.
    }
  })();

  return stream;
}

interface Stream {
  status: number;
  frames: Frame[];
  close(): void;
  esperar(done: (frames: Frame[]) => boolean): Promise<void>;
}

function parseFrame(raw: string): Frame | undefined {
  let event: string | undefined;
  let data: string | undefined;
  for (const line of raw.split("\n")) {
    if (line.startsWith(":")) continue; // latido
    if (line.startsWith("event:")) event = line.slice(6).trim();
    if (line.startsWith("data:")) data = line.slice(5).trim();
  }
  if (!event || data === undefined) return undefined; // el `retry:` inicial
  return { event, data: JSON.parse(data) as Frame["data"] };
}

const bearer = (credential: string) => ({ authorization: `Bearer ${credential}` });

const cuenta = (frames: Frame[], event: string) => frames.filter((f) => f.event === event).length;

const actualizacionesDe = (frames: Frame[], deviceId: string): StatusSnapshot[] =>
  frames.flatMap((f) => (f.event === "update" && f.data.device?.ref.deviceId === deviceId ? [f.data.device] : []));

const ultimoDe = (frames: Frame[], deviceId: string): StatusSnapshot | undefined =>
  actualizacionesDe(frames, deviceId).at(-1);

// ---------------------------------------------------------------------------

describe("el flujo de estado", () => {
  beforeEach(() => arrancar());

  it("el primer marco es el estado que ya se conocía, sin sondear nada", async () => {
    const credential = await emparejar(aula3());
    h.mock.resetStats();

    const stream = await conectar(credential);
    abiertos.push(stream);
    await stream.esperar((f) => f.length >= 1);

    expect(stream.frames[0]!.event).toBe("snapshot");
    // Nadie ha mirado esta sala todavía: se anuncia sin estado en vez de inventárselo.
    expect(stream.frames[0]!.data.devices!.every((d) => d.status === null && d.at === 0)).toBe(true);
  });

  it("el flujo solo habla de los equipos del layout de esa tablet", async () => {
    const credential = await emparejar(aula3());
    const stream = await conectar(credential);
    abiertos.push(stream);
    await stream.esperar((f) => cuenta(f, "update") >= 2);

    const vistos = new Set(stream.frames.flatMap((f) => (f.data.device ? [f.data.device.ref.deviceId] : [])));
    expect([...vistos].sort()).toEqual(["luz", "proyector"]);
    // El proyector del auditorio existe en jaso-rc y el token puede leerlo. La tablet del
    // aula no lo ve porque no está en su layout, no porque se lo hayamos escondido.
    expect(h.mock.getStats().status["auditorio-proy"]).toBeUndefined();
  });

  it("el estado del equipo llega entero: el badge y el resto del mapa", async () => {
    const credential = await emparejar(aula3());
    const stream = await conectar(credential);
    abiertos.push(stream);
    await stream.esperar((f) => ultimoDe(f, "proyector") !== undefined);

    expect(ultimoDe(stream.frames, "proyector")!.status).toEqual({
      reachable: true,
      power: "on",
      lamp: "1200 1",
    });
  });

  it("sin credencial no hay flujo", async () => {
    await emparejar(aula3());
    const response = await fetch(`${origin}/api/panel/stream`);
    expect(response.status).toBe(401);
    await response.body?.cancel();
  });

  it("una credencial revocada no abre el flujo", async () => {
    const credential = await emparejar(aula3());
    const panelId = (await h.app.inject({ method: "GET", url: "/api/panels", headers: { cookie: h.cookie } })).json().panels[0].id;
    await h.app.inject({ method: "POST", url: `/api/panels/${panelId}/revoke`, headers: { cookie: h.cookie } });

    const response = await fetch(`${origin}/api/panel/stream`, { headers: { authorization: `Bearer ${credential}` } });
    expect(response.status).toBe(401);
    await response.body?.cancel();
  });
});

describe("el equipo ocupado viaja por el flujo, a todas las tablets", () => {
  beforeEach(() => arrancar());

  const busyDe = (frames: Frame[], deviceId: string): boolean[] =>
    frames.flatMap((f) => (f.event === "busy" && f.data.ref?.deviceId === deviceId ? [f.data.busy as boolean] : []));

  it("una tablet ve ocuparse y liberarse el equipo que pulsa otra", async () => {
    const credential = await emparejar(aula3());

    // La tablet A solo mira. La tablet B pulsa el botón.
    const mirando = await conectar(credential);
    abiertos.push(mirando);
    await mirando.esperar((f) => cuenta(f, "snapshot") === 1);

    await h.app.inject({ method: "POST", url: "/api/panel/widgets/encender/execute", headers: bearer(credential) });

    // A, que no tocó nada, se enteró de las dos transiciones del equipo.
    await mirando.esperar((f) => busyDe(f, "proyector").length >= 2);
    expect(busyDe(mirando.frames, "proyector")).toEqual([true, false]);
  });

  it("el flujo solo anuncia los equipos del propio layout", async () => {
    const credential = await emparejar(aula3());
    const stream = await conectar(credential);
    abiertos.push(stream);
    await stream.esperar((f) => cuenta(f, "snapshot") === 1);

    await h.app.inject({ method: "POST", url: "/api/panel/widgets/encender/execute", headers: bearer(credential) });
    await stream.esperar((f) => cuenta(f, "busy") >= 2);

    // Nunca un `busy` de un equipo que no está en el layout de esta tablet.
    const ajenos = stream.frames.filter(
      (f) => f.event === "busy" && f.data.ref?.deviceId !== "proyector" && f.data.ref?.deviceId !== "luz",
    );
    expect(ajenos).toEqual([]);
  });

  it("la tablet que llega con un comando ya en vuelo lo ve en el snapshot", async () => {
    h.mock.setDevices([
      { id: "proyector", driver: "pjlink", host: "192.168.1.50", port: 4352, commands: ["power_on"], commandDelayMs: 300 },
      { id: "luz", driver: "dali-load", host: "", port: 0, commands: ["on", "level"] },
    ]);
    const credential = await emparejar(aula3());

    // Se lanza un comando lento y, sin esperarlo, se conecta una tablet nueva.
    const enVuelo = h.app.inject({ method: "POST", url: "/api/panel/widgets/encender/execute", headers: bearer(credential) });
    await new Promise((r) => setTimeout(r, 50)); // que el comando arranque y tome el candado

    const tarde = await conectar(credential);
    abiertos.push(tarde);
    await tarde.esperar((f) => cuenta(f, "snapshot") === 1);

    const snapshot = tarde.frames.find((f) => f.event === "snapshot")!;
    const ocupados = (snapshot.data.busy as { deviceId: string }[]).map((r) => r.deviceId);
    expect(ocupados).toEqual(["proyector"]);

    await enVuelo;
  });
});

describe("un equipo caído", () => {
  beforeEach(() => arrancar());

  it("`reachable:false` es una respuesta, no un error del flujo", async () => {
    const credential = await emparejar(aula3());
    h.mock.setDevices([
      { id: "proyector", driver: "pjlink", host: "h", port: 1, commands: ["power_on"], down: "status_unreachable" },
      { id: "luz", driver: "dali-load", host: "", port: 0, commands: ["on", "level"] },
    ]);

    const stream = await conectar(credential);
    abiertos.push(stream);
    await stream.esperar((f) => ultimoDe(f, "proyector") !== undefined);

    const snapshot = ultimoDe(stream.frames, "proyector")!;
    expect(snapshot.status).toMatchObject({ reachable: false });
    expect(snapshot.error).toBeUndefined();
  });

  it("un 502 sí es un error, y no arrastra un estado rancio", async () => {
    const credential = await emparejar(aula3());
    h.mock.setDevices([
      { id: "proyector", driver: "pjlink", host: "h", port: 1, commands: ["power_on"], down: "http_502" },
      { id: "luz", driver: "dali-load", host: "", port: 0, commands: ["on", "level"] },
    ]);

    const stream = await conectar(credential);
    abiertos.push(stream);
    await stream.esperar((f) => ultimoDe(f, "proyector") !== undefined);

    const snapshot = ultimoDe(stream.frames, "proyector")!;
    expect(snapshot.status).toBeNull();
    expect(snapshot.error).toMatchObject({ kind: "device_error", retryable: true });
  });
});

describe("un GET /status por equipo y ciclo, lo miren veinte tablets o una", () => {
  const CICLO = 100;
  // En producción el ciclo son 5 s. Contar `update`s recibidos no serviría para vigilar
  // esto: si cada tablet encendiese su propio sondeo, los veinte disparos caerían en el
  // mismo tic y cada uno emitiría también su `update`. Lo único que los distingue es el
  // reloj: veinte sondeos por ciclo o uno.
  beforeEach(() => arrancar({ statusPollIntervalMs: CICLO }));

  it("las diecinueve que llegan después se enganchan a la lectura de la primera", async () => {
    const credential = await emparejar(aula3());
    h.mock.resetStats();

    // La primera enciende el ciclo. Se espera a que las dos lecturas hayan ocurrido.
    const primera = await conectar(credential);
    abiertos.push(primera);
    await primera.esperar((f) => cuenta(f, "update") >= 2);
    expect(h.mock.getStats().status).toEqual({ proyector: 1, luz: 1 });

    // Y ahora las otras diecinueve, dentro del mismo ciclo.
    const resto = await Promise.all(Array.from({ length: 19 }, () => conectar(credential)));
    abiertos.push(...resto);
    await Promise.all(resto.map((s) => s.esperar((f) => cuenta(f, "snapshot") === 1)));

    // jaso-rc no se ha enterado de que han llegado, y ninguna pinta una sala en blanco.
    expect(h.mock.getStats().status).toEqual({ proyector: 1, luz: 1 });
    for (const stream of resto) {
      const devices = stream.frames.find((f) => f.event === "snapshot")!.data.devices!;
      expect(devices.map((d) => d.ref.deviceId).sort()).toEqual(["luz", "proyector"]);
      expect(devices.every((d) => d.status?.reachable === true)).toBe(true);
    }

    // Tres ciclos más de reloj, con las veinte colgadas del flujo.
    await new Promise((resolve) => setTimeout(resolve, CICLO * 3.4));

    // Aquí está el motivo de que exista el servidor intermedio: veinte tablets × cuatro
    // ciclos serían ochenta peticiones. El jitter del 10 % deja el margen de este rango.
    const lecturas = h.mock.getStats().status["proyector"]!;
    expect(lecturas).toBeGreaterThanOrEqual(3);
    expect(lecturas).toBeLessThanOrEqual(5);

    // Y compartir el sondeo no es servir menos: cada tablet vio **todas** las lecturas.
    // Las diecinueve tardías se perdieron la primera como `update`, pero la traían en el
    // `snapshot`, que es justamente por lo que no hubo que repetirla.
    expect(actualizacionesDe(primera.frames, "proyector")).toHaveLength(lecturas);
    for (const stream of resto) {
      expect(actualizacionesDe(stream.frames, "proyector")).toHaveLength(lecturas - 1);
    }
  });
});

describe("el sondeo se para cuando la última tablet cuelga", () => {
  beforeEach(() => arrancar({ statusPollIntervalMs: 60 }));

  it("cuando cuelgan todas, jaso-rc deja de recibir peticiones", async () => {
    const credential = await emparejar(aula3());
    const streams = await Promise.all(Array.from({ length: 3 }, () => conectar(credential)));
    await Promise.all(streams.map((s) => s.esperar((f) => cuenta(f, "update") >= 2)));

    for (const stream of streams) stream.close();
    // El `close` del socket viaja; hay que dejarle llegar antes de contar.
    await new Promise((resolve) => setTimeout(resolve, 100));
    h.mock.resetStats();
    await new Promise((resolve) => setTimeout(resolve, 300)); // cinco ciclos

    // Un panel descolgado de la pared deja de costarle nada a jaso-rc.
    expect(h.mock.getStats().status).toEqual({});
  });
});
