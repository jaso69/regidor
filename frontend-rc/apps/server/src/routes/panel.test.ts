import { LAYOUT_SCHEMA_VERSION, type Layout } from "@jaso-panel/shared";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { makeHarness, type Harness } from "../testing/harness.js";

let h: Harness;
let serverId: string;

const at = { x: 0, y: 0, w: 1, h: 1 };

beforeEach(async () => {
  h = await makeHarness([
    {
      id: "proyector",
      driver: "pjlink",
      host: "192.168.1.50",
      port: 4352,
      commands: ["power_on", "power_off"],
    },
    { id: "luz", driver: "dali-load", host: "", port: 0, commands: ["on", "off", "level"] },
    { id: "auditorio-proy", driver: "pjlink", host: "192.168.1.99", port: 4352, commands: ["power_off"] },
    {
      id: "camara",
      driver: "generic-tcp",
      host: "192.168.1.60",
      port: 5678,
      commands: ["preset_recall_1", "preset_store_1", "tilt_up", "ptz_stop"],
    },
  ]);

  const res = await h.app.inject({
    method: "POST",
    url: "/api/servers",
    headers: { cookie: h.cookie },
    payload: { name: "planta-1", baseUrl: h.mock.baseUrl, token: h.mock.token },
  });
  serverId = res.json().id;
});

afterEach(async () => {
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
          {
            ...at,
            id: "nivel",
            kind: "slider",
            label: "Luz",
            ref: { serverId, deviceId: "luz" },
            command: "level",
            param: "value",
            min: 0,
            max: 254,
            step: 1,
            display: "percent",
          },
          {
            ...at,
            id: "apagar-todo",
            kind: "macro",
            label: "Apagar sala",
            steps: [
              { ref: { serverId, deviceId: "proyector" }, command: "power_off" },
              { ref: { serverId, deviceId: "luz" }, command: "off" },
            ],
          },
          { ...at, id: "rotulo", kind: "text", text: "Aula 3", size: "title" },
        ],
      },
    ],
  };
}

async function crearLayout(layout: Layout = aula3()): Promise<string> {
  const res = await h.app.inject({ method: "POST", url: "/api/layouts", headers: { cookie: h.cookie }, payload: layout });
  expect(res.statusCode).toBe(201);
  return res.json().id;
}

async function emparejar(layoutId: string): Promise<string> {
  const panel = await h.app.inject({
    method: "POST",
    url: "/api/panels",
    headers: { cookie: h.cookie },
    payload: { name: "tablet-aula-3", layoutId },
  });
  const panelId = panel.json().id;

  const code = await h.app.inject({
    method: "POST",
    url: `/api/panels/${panelId}/pairing-code`,
    headers: { cookie: h.cookie },
  });

  const paired = await h.app.inject({
    method: "POST",
    url: "/api/panel/pair",
    payload: { code: code.json().code },
  });
  expect(paired.statusCode).toBe(200);
  return paired.json().credential;
}

const bearer = (credential: string) => ({ authorization: `Bearer ${credential}` });

describe("emparejamiento", () => {
  it("una tablet canjea el código y recibe su layout", async () => {
    const credential = await emparejar(await crearLayout());

    const me = await h.app.inject({ method: "GET", url: "/api/panel/me", headers: bearer(credential) });
    expect(me.statusCode).toBe(200);
    expect(me.json().panel.name).toBe("tablet-aula-3");
    expect(me.json().layout.name).toBe("Aula 3");
    expect(me.json().brokenWidgets).toEqual([]);
  });

  it("el código es de un solo uso", async () => {
    const layoutId = await crearLayout();
    const panelId = (
      await h.app.inject({
        method: "POST",
        url: "/api/panels",
        headers: { cookie: h.cookie },
        payload: { name: "tablet", layoutId },
      })
    ).json().id;

    const code = (
      await h.app.inject({ method: "POST", url: `/api/panels/${panelId}/pairing-code`, headers: { cookie: h.cookie } })
    ).json().code;

    expect((await h.app.inject({ method: "POST", url: "/api/panel/pair", payload: { code } })).statusCode).toBe(200);
    // Dos tablets con el mismo papel no se emparejan las dos.
    expect((await h.app.inject({ method: "POST", url: "/api/panel/pair", payload: { code } })).statusCode).toBe(401);
  });

  it("un código inventado no vale", async () => {
    await crearLayout();
    const res = await h.app.inject({ method: "POST", url: "/api/panel/pair", payload: { code: "ABCD2345" } });
    expect(res.statusCode).toBe(401);
  });

  it("sin credencial no se ve nada", async () => {
    await crearLayout();
    const res = await h.app.inject({ method: "GET", url: "/api/panel/me" });
    expect(res.statusCode).toBe(401);
    expect(res.headers["www-authenticate"]).toContain("Bearer");
  });

  it("la cookie del editor NO autentica un panel", async () => {
    await crearLayout();
    // El mismo principio que separa /api de /ui en jaso-rc: dos clientes, dos mecanismos.
    const res = await h.app.inject({ method: "GET", url: "/api/panel/me", headers: { cookie: h.cookie } });
    expect(res.statusCode).toBe(401);
  });

  it("revocar un panel deja su credencial inservible", async () => {
    const layoutId = await crearLayout();
    const credential = await emparejar(layoutId);
    const panelId = (await h.app.inject({ method: "GET", url: "/api/panels", headers: { cookie: h.cookie } })).json()
      .panels[0].id;

    await h.app.inject({ method: "POST", url: `/api/panels/${panelId}/revoke`, headers: { cookie: h.cookie } });

    const res = await h.app.inject({ method: "GET", url: "/api/panel/me", headers: bearer(credential) });
    expect(res.statusCode).toBe(401);
  });

  it("volver a emparejar rota la credencial: la tablet robada deja de valer", async () => {
    const layoutId = await crearLayout();
    const vieja = await emparejar(layoutId);
    const panelId = (await h.app.inject({ method: "GET", url: "/api/panels", headers: { cookie: h.cookie } })).json()
      .panels[0].id;

    const code = (
      await h.app.inject({ method: "POST", url: `/api/panels/${panelId}/pairing-code`, headers: { cookie: h.cookie } })
    ).json().code;
    const nueva = (await h.app.inject({ method: "POST", url: "/api/panel/pair", payload: { code } })).json().credential;

    expect(nueva).not.toBe(vieja);
    expect((await h.app.inject({ method: "GET", url: "/api/panel/me", headers: bearer(vieja) })).statusCode).toBe(401);
    expect((await h.app.inject({ method: "GET", url: "/api/panel/me", headers: bearer(nueva) })).statusCode).toBe(200);
  });
});

describe("ejecución", () => {
  it("pulsa un botón y el comando llega al equipo", async () => {
    const credential = await emparejar(await crearLayout());
    h.mock.resetStats();

    const res = await h.app.inject({
      method: "POST",
      url: "/api/panel/widgets/encender/execute",
      headers: bearer(credential),
    });

    expect(res.statusCode).toBe(200);
    expect(h.mock.getStats().commands["proyector power_on"]).toBe(1);
  });

  it("una macro ejecuta sus pasos en orden", async () => {
    const credential = await emparejar(await crearLayout());
    h.mock.resetStats();

    const res = await h.app.inject({
      method: "POST",
      url: "/api/panel/widgets/apagar-todo/execute",
      headers: bearer(credential),
    });

    expect(res.statusCode).toBe(200);
    expect(res.json().results).toHaveLength(2);
    expect(h.mock.getStats().commands).toEqual({ "proyector power_off": 1, "luz off": 1 });
  });

  it("una macro no aborta cuando un equipo no responde: apaga lo que pueda y da el parte", async () => {
    const credential = await emparejar(await crearLayout());
    // El proyector está desenchufado de la pared; la luz, no.
    h.mock.setDevices([
      { id: "proyector", driver: "pjlink", host: "h", port: 1, commands: ["power_off"], down: "http_502" },
      { id: "luz", driver: "dali-load", host: "", port: 0, commands: ["on", "off", "level"] },
    ]);
    h.mock.resetStats();

    const res = await h.app.inject({
      method: "POST",
      url: "/api/panel/widgets/apagar-todo/execute",
      headers: bearer(credential),
    });

    // 200, no 502: la macro hizo lo que pudo. Un equipo muerto no deja la luz encendida.
    expect(res.statusCode).toBe(200);
    const results = res.json().results;
    expect(results[0]).toMatchObject({ step: 0, ok: false, error: { kind: "device_error", retryable: true } });
    expect(results[1]).toMatchObject({ step: 1, ok: true });
    // Y la luz se apagó de verdad, pese a que el paso anterior falló.
    expect(h.mock.getStats().commands["luz off"]).toBe(1);
  });

  it("un slider manda el valor con su tipo JSON", async () => {
    const credential = await emparejar(await crearLayout());

    const res = await h.app.inject({
      method: "POST",
      url: "/api/panel/widgets/nivel/execute",
      headers: bearer(credential),
      payload: { value: 200 },
    });
    expect(res.statusCode).toBe(200);
  });

  it("un texto no ejecuta nada", async () => {
    const credential = await emparejar(await crearLayout());
    const res = await h.app.inject({
      method: "POST",
      url: "/api/panel/widgets/rotulo/execute",
      headers: bearer(credential),
    });
    expect(res.statusCode).toBe(400);
  });

  it("el 502 se presenta como «el equipo no respondió», con reintento", async () => {
    const credential = await emparejar(await crearLayout());
    h.mock.setDevices([
      { id: "proyector", driver: "pjlink", host: "h", port: 1, commands: ["power_on"], down: "http_502" },
    ]);

    const res = await h.app.inject({
      method: "POST",
      url: "/api/panel/widgets/encender/execute",
      headers: bearer(credential),
    });

    expect(res.statusCode).toBe(502);
    expect(res.json()).toMatchObject({ kind: "device_error", retryable: true });
    expect(res.json().error).toContain("no respondió");
  });
});

/** Una cámara PTZ: preset que se graba manteniendo pulsado y flecha que se para al soltar. */
function camara(): Layout {
  const cam = { serverId, deviceId: "camara" };
  return {
    schemaVersion: LAYOUT_SCHEMA_VERSION,
    name: "Cámara",
    pages: [
      {
        id: "p1",
        title: "Cámara",
        columns: 6,
        widgets: [
          {
            ...at,
            id: "preset1",
            kind: "button",
            label: "Preset 1",
            ref: cam,
            command: "preset_recall_1",
            hold: { ms: 2000, action: { ref: cam, command: "preset_store_1" } },
          },
          {
            ...at,
            id: "arriba",
            kind: "icon",
            iconId: "camera",
            action: { ref: cam, command: "tilt_up" },
            release: { ref: cam, command: "ptz_stop" },
          },
          { ...at, id: "encender", kind: "button", label: "Encender", ref: { serverId, deviceId: "proyector" }, command: "power_on" },
        ],
      },
    ],
  };
}

describe("gestos: mantener y soltar", () => {
  const ejecutar = (credential: string, widgetId: string, payload?: object) =>
    h.app.inject({
      method: "POST",
      url: `/api/panel/widgets/${widgetId}/execute`,
      headers: bearer(credential),
      ...(payload ? { payload } : {}),
    });

  it("un toque recupera el preset y mantener lo graba, nunca los dos", async () => {
    const credential = await emparejar(await crearLayout(camara()));
    h.mock.resetStats();

    expect((await ejecutar(credential, "preset1")).statusCode).toBe(200);
    expect(h.mock.getStats().commands).toEqual({ "camara preset_recall_1": 1 });

    h.mock.resetStats();
    expect((await ejecutar(credential, "preset1", { trigger: "hold" })).statusCode).toBe(200);
    expect(h.mock.getStats().commands).toEqual({ "camara preset_store_1": 1 });
  });

  it("pulsar mueve la cámara y soltar la para", async () => {
    const credential = await emparejar(await crearLayout(camara()));
    h.mock.resetStats();

    expect((await ejecutar(credential, "arriba", { trigger: "press" })).statusCode).toBe(200);
    expect((await ejecutar(credential, "arriba", { trigger: "release" })).statusCode).toBe(200);
    expect(h.mock.getStats().commands).toEqual({ "camara tilt_up": 1, "camara ptz_stop": 1 });
  });

  it("un gesto que el elemento no declara no ejecuta nada, tampoco su toque", async () => {
    const credential = await emparejar(await crearLayout(camara()));
    h.mock.resetStats();

    // «Soltar» sobre un botón sin release no puede caer en su acción de toque: volvería a
    // encender el proyector cada vez que alguien levanta el dedo.
    expect((await ejecutar(credential, "encender", { trigger: "release" })).statusCode).toBe(400);
    expect((await ejecutar(credential, "encender", { trigger: "hold" })).statusCode).toBe(400);
    expect((await ejecutar(credential, "preset1", { trigger: "release" })).statusCode).toBe(400);
    expect(h.mock.getStats().commands).toEqual({});
  });

  it("un gesto inventado es un cuerpo inválido", async () => {
    const credential = await emparejar(await crearLayout(camara()));
    h.mock.resetStats();

    const res = await ejecutar(credential, "preset1", { trigger: "doble-toque" });
    expect(res.statusCode).toBe(400);
    expect(h.mock.getStats().commands).toEqual({});
  });

  it("un slider o una macro no aceptan gestos", async () => {
    const credential = await emparejar(await crearLayout());
    h.mock.resetStats();

    expect((await ejecutar(credential, "nivel", { trigger: "hold", value: 10 })).statusCode).toBe(400);
    expect((await ejecutar(credential, "apagar-todo", { trigger: "release" })).statusCode).toBe(400);
    expect(h.mock.getStats().commands).toEqual({});
  });

  it("si la cámara deja de publicar el comando de grabar, el preset sale roto", async () => {
    const credential = await emparejar(await crearLayout(camara()));

    h.mock.setDevices([
      { id: "proyector", driver: "pjlink", host: "h", port: 1, commands: ["power_on"] },
      { id: "camara", driver: "generic-tcp", host: "h", port: 1, commands: ["preset_recall_1", "tilt_up", "ptz_stop"] },
    ]);
    await h.app.inject({ method: "GET", url: `/api/servers/${serverId}/devices?refresh=1`, headers: { cookie: h.cookie } });

    const me = await h.app.inject({ method: "GET", url: "/api/panel/me", headers: bearer(credential) });
    expect(me.json().brokenWidgets).toEqual([
      { widgetId: "preset1", kind: "unknown_command", message: expect.stringContaining("preset_store_1") },
    ]);
  });
});

describe("autorización: un panel solo toca lo que hay en su layout", () => {
  it("no puede ejecutar un widget que no es suyo", async () => {
    const credential = await emparejar(await crearLayout());
    const res = await h.app.inject({
      method: "POST",
      url: "/api/panel/widgets/no-existe/execute",
      headers: bearer(credential),
    });
    expect(res.statusCode).toBe(404);
  });

  it("no puede apagar el proyector del auditorio, que no está en su panel", async () => {
    // El auditorio existe en jaso-rc y el token tiene permiso para apagarlo. Lo único que
    // lo impide es que la tablet del Aula 3 no puede nombrar un equipo: solo pulsa widgets
    // de su propio layout. Por eso la API no acepta un `deviceId`.
    const credential = await emparejar(await crearLayout());
    h.mock.resetStats();

    for (const url of [
      "/api/panel/widgets/auditorio-proy/execute",
      "/api/panel/widgets/power_off/execute",
      `/api/panel/widgets/${encodeURIComponent(`${serverId} auditorio-proy`)}/execute`,
    ]) {
      expect((await h.app.inject({ method: "POST", url, headers: bearer(credential) })).statusCode).toBe(404);
    }

    expect(h.mock.getStats().commands).toEqual({});
  });

  it("un slider no acepta un valor fuera del rango que declaró el editor", async () => {
    const credential = await emparejar(await crearLayout());
    h.mock.resetStats();

    // `null`, `""` y `false` se convierten en 0 con Number(): mandar `null` a un
    // slider de luz la apagaría si el servidor coaccionara el tipo.
    for (const value of [-1, 255, 10_000, "mucho", null, "", false, [], "200"]) {
      const res = await h.app.inject({
        method: "POST",
        url: "/api/panel/widgets/nivel/execute",
        headers: bearer(credential),
        payload: { value },
      });
      expect(res.statusCode).toBe(400);
    }

    expect(h.mock.getStats().commands).toEqual({});
  });

  it("una credencial de otro panel no sirve para este layout", async () => {
    const layoutA = await crearLayout();
    const credencialA = await emparejar(layoutA);

    const soloLuz: Layout = {
      schemaVersion: LAYOUT_SCHEMA_VERSION,
      name: "Pasillo",
      pages: [
        {
          id: "p1",
          title: "Pasillo",
          columns: 6,
          widgets: [{ ...at, id: "luz-on", kind: "button", label: "Luz", ref: { serverId, deviceId: "luz" }, command: "on" }],
        },
      ],
    };
    const layoutB = (
      await h.app.inject({ method: "POST", url: "/api/layouts", headers: { cookie: h.cookie }, payload: soloLuz })
    ).json().id;

    await h.app.inject({
      method: "POST",
      url: "/api/panels",
      headers: { cookie: h.cookie },
      payload: { name: "tablet-pasillo", layoutId: layoutB },
    });

    // La tablet del aula no puede pulsar el botón del pasillo aunque sepa su id.
    const res = await h.app.inject({
      method: "POST",
      url: "/api/panel/widgets/luz-on/execute",
      headers: bearer(credencialA),
    });
    expect(res.statusCode).toBe(404);
  });
});

describe("widgets rotos", () => {
  it("un equipo que desaparece del registro deja el widget marcado", async () => {
    const credential = await emparejar(await crearLayout());

    // El integrador borra el proyector de jaso-rc mientras la tablet sigue colgada.
    h.mock.setDevices([{ id: "luz", driver: "dali-load", host: "", port: 0, commands: ["on", "off", "level"] }]);
    await h.app.inject({ method: "GET", url: `/api/servers/${serverId}/devices?refresh=1`, headers: { cookie: h.cookie } });

    const me = await h.app.inject({ method: "GET", url: "/api/panel/me", headers: bearer(credential) });
    const rotos = me.json().brokenWidgets as { widgetId: string; kind: string }[];

    expect(rotos.map((p) => p.widgetId).sort()).toEqual(["apagar-todo", "encender"]);
    expect(rotos.every((p) => p.kind === "unknown_device")).toBe(true);
  });

  it("un comando que el equipo deja de publicar también", async () => {
    const credential = await emparejar(await crearLayout());

    h.mock.setDevices([
      { id: "proyector", driver: "pjlink", host: "h", port: 1, commands: ["power_off"] }, // sin power_on
      { id: "luz", driver: "dali-load", host: "", port: 0, commands: ["on", "off", "level"] },
    ]);
    await h.app.inject({ method: "GET", url: `/api/servers/${serverId}/devices?refresh=1`, headers: { cookie: h.cookie } });

    const me = await h.app.inject({ method: "GET", url: "/api/panel/me", headers: bearer(credential) });
    expect(me.json().brokenWidgets).toEqual([
      { widgetId: "encender", kind: "unknown_command", message: expect.stringContaining("power_on") },
    ]);
  });

  it("un servidor que no responde no marca los widgets como rotos", async () => {
    // El servidor se da de alta con jaso-rc ya inaccesible: así su caché de equipos nunca
    // llega a calentarse. Apagar la red *después* del alta no probaría nada, porque la
    // lista cacheada seguiría contestando y este camino no se ejercitaría.
    h.mock.setForbidNetwork(true);
    const caido = (
      await h.app.inject({
        method: "POST",
        url: "/api/servers",
        headers: { cookie: h.cookie },
        payload: { name: "planta-2", baseUrl: h.mock.baseUrl, token: h.mock.token },
      })
    ).json().id;

    const layoutId = await crearLayout({
      schemaVersion: LAYOUT_SCHEMA_VERSION,
      name: "Aula 4",
      pages: [
        {
          id: "p1",
          title: "Principal",
          columns: 6,
          widgets: [
            { ...at, id: "encender", kind: "button", label: "Encender", ref: { serverId: caido, deviceId: "proyector" }, command: "power_on" },
          ],
        },
      ],
    });
    const credential = await emparejar(layoutId);

    // No saber si un equipo existe no es lo mismo que saber que no existe. Atenuar media
    // pantalla porque una instancia está reiniciando sería peor que dejarla intentarlo.
    const me = await h.app.inject({ method: "GET", url: "/api/panel/me", headers: bearer(credential) });
    expect(me.json().brokenWidgets).toEqual([]);

    // Y el editor sí distingue las dos cosas: el widget no está roto, está sin verificar.
    const validation = (
      await h.app.inject({ method: "GET", url: `/api/layouts/${layoutId}/validation`, headers: { cookie: h.cookie } })
    ).json();
    expect(validation.problems).toEqual([]);
    expect(validation.unverifiedServers.map((s: { serverId: string }) => s.serverId)).toEqual([caido]);
  });
});
