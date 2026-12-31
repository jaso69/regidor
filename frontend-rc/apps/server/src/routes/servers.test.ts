import { randomBytes } from "node:crypto";
import Database from "better-sqlite3";
import { MockJasoRc } from "@jaso-panel/mock-jaso-rc";
import type { FastifyInstance } from "fastify";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { buildApp, buildDeps } from "../app.js";
import { createSession } from "../auth/sessions.js";
import type { Config } from "../config.js";
import { migrate } from "../db/index.js";

let mock: MockJasoRc;
let app: FastifyInstance;
let cookie: string;

beforeEach(async () => {
  mock = new MockJasoRc();
  await mock.listen(0);

  const db = new Database(":memory:");
  migrate(db);

  const config: Config = {
    host: "127.0.0.1",
    port: 0,
    dataDir: "/tmp",
    dbPath: ":memory:",
    sessionTtlMs: 3600_000,
    secret: randomBytes(32),
    secureCookies: false,
  };

  app = await buildApp(buildDeps(db, config));
  cookie = `jaso_panel_session=${createSession(db, config.sessionTtlMs)}`;
});

afterEach(async () => {
  await app.close();
  await mock.close();
});

async function createServer(overrides: Record<string, unknown> = {}) {
  return app.inject({
    method: "POST",
    url: "/api/servers",
    headers: { cookie },
    payload: { name: "planta-1", baseUrl: mock.baseUrl, token: mock.token, ...overrides },
  });
}

describe("autenticación", () => {
  it("sin sesión no se ve nada", async () => {
    const res = await app.inject({ method: "GET", url: "/api/servers" });
    expect(res.statusCode).toBe(401);
  });
});

describe("alta", () => {
  it("crea, sondea el token y no devuelve el token", async () => {
    const res = await createServer();
    expect(res.statusCode).toBe(201);

    const body = res.json();
    expect(body.name).toBe("planta-1");
    expect(body.capability).toBe("full");

    // Lo que este test protege: el token no debe salir jamás hacia un navegador.
    expect(JSON.stringify(body)).not.toContain(mock.token);
  });

  it("guarda el servidor aunque esté caído, y lo marca unknown", async () => {
    const res = await createServer({ baseUrl: "http://127.0.0.1:1" });
    expect(res.statusCode).toBe(201);
    expect(res.json().capability).toBe("unknown");
  });

  it("detecta un token de solo lectura", async () => {
    const res = await createServer({ token: mock.readonlyToken });
    expect(res.json().capability).toBe("readonly");
  });

  it("rechaza un nombre repetido", async () => {
    await createServer();
    const res = await createServer({ baseUrl: mock.baseUrl });
    expect(res.statusCode).toBe(409);
  });

  it("rechaza una URL que no es http(s)", async () => {
    const res = await createServer({ baseUrl: "ftp://equipo" });
    expect(res.statusCode).toBe(400);
  });

  it("la lista nunca incluye tokens", async () => {
    await createServer();
    const res = await app.inject({ method: "GET", url: "/api/servers", headers: { cookie } });
    expect(JSON.stringify(res.json())).not.toContain(mock.token);
    expect(res.json().servers[0].capability).toBe("full");
  });
});

describe("caché de equipos", () => {
  it("no vuelve a preguntar dentro del TTL", async () => {
    const id = (await createServer()).json().id;
    mock.resetStats();

    await app.inject({ method: "GET", url: `/api/servers/${id}/devices`, headers: { cookie } });
    await app.inject({ method: "GET", url: `/api/servers/${id}/devices`, headers: { cookie } });

    expect(mock.getStats().devices).toBe(0); // servidas de la caché que dejó el alta
  });

  it("refresh=1 fuerza la consulta y ve el registro cambiado en caliente", async () => {
    const id = (await createServer()).json().id;

    mock.setDevices([
      { id: "nuevo", driver: "generic-tcp", host: "10.0.0.1", port: 23, commands: ["on"] },
    ]);

    const cached = await app.inject({ method: "GET", url: `/api/servers/${id}/devices`, headers: { cookie } });
    expect(cached.json().devices[0].id).toBe("proyector-sala1"); // aún la vieja

    const fresh = await app.inject({
      method: "GET",
      url: `/api/servers/${id}/devices?refresh=1`,
      headers: { cookie },
    });
    expect(fresh.json().devices).toHaveLength(1);
    expect(fresh.json().devices[0].id).toBe("nuevo");
  });

  it("diez peticiones simultáneas hacen una sola llamada a jaso-rc", async () => {
    const id = (await createServer()).json().id;
    mock.resetStats();

    await Promise.all(
      Array.from({ length: 10 }, () =>
        app.inject({ method: "GET", url: `/api/servers/${id}/devices?refresh=1`, headers: { cookie } }),
      ),
    );

    expect(mock.getStats().devices).toBe(1);
  });

  it("un fallo devuelve 502 y no descarta lo que ya sabía", async () => {
    const id = (await createServer()).json().id;
    mock.setForbidNetwork(true);

    const res = await app.inject({
      method: "GET",
      url: `/api/servers/${id}/devices?refresh=1`,
      headers: { cookie },
    });
    expect(res.statusCode).toBe(502);
    expect(res.json().kind).toBe("forbidden_network");

    mock.setForbidNetwork(false);
    const cached = await app.inject({ method: "GET", url: `/api/servers/${id}/devices`, headers: { cookie } });
    expect(cached.json().devices).toHaveLength(2);
  });
});

describe("diagnóstico", () => {
  it("con todo bien", async () => {
    const id = (await createServer()).json().id;
    const res = await app.inject({ method: "GET", url: `/api/servers/${id}/diagnostics`, headers: { cookie } });

    expect(res.json()).toMatchObject({
      health: { ok: true },
      devices: { ok: true, count: 2 },
      capability: "full",
      tls: { https: false, certificateVerified: true, customCa: false },
    });
  });

  it("distingue «no estás en la lista blanca» de «token inválido»", async () => {
    const id = (await createServer()).json().id;
    mock.setForbidNetwork(true);

    const res = await app.inject({ method: "GET", url: `/api/servers/${id}/diagnostics`, headers: { cookie } });
    const body = res.json();

    // El 403 de `allow_cidrs` llega en texto plano. Un cliente ingenuo lo confunde
    // con un problema de credencial y manda al integrador a regenerar un token sano.
    expect(body.health).toMatchObject({ ok: false, kind: "forbidden_network" });
    expect(body.health.message).toContain("lista blanca");
  });

  it("un token inválido se dice por su nombre", async () => {
    const id = (await createServer({ token: "inventado" })).json().id;
    const res = await app.inject({ method: "GET", url: `/api/servers/${id}/diagnostics`, headers: { cookie } });

    expect(res.json().health).toMatchObject({ ok: true }); // /health no exige token
    expect(res.json().devices).toMatchObject({ ok: false, kind: "unauthorized" });
  });

  it("no da por buena la capacidad de un token que ya no vale", async () => {
    const id = (await createServer()).json().id;

    await app.inject({
      method: "PATCH",
      url: `/api/servers/${id}`,
      headers: { cookie },
      payload: { token: "ya-no-vale" },
    });

    // Con `full` heredado del token anterior, el editor ofrecería botones de acción
    // sobre una credencial revocada.
    const res = await app.inject({ method: "GET", url: `/api/servers/${id}/diagnostics`, headers: { cookie } });
    expect(res.json().capability).toBe("unknown");
    expect((await app.inject({ method: "GET", url: `/api/servers/${id}`, headers: { cookie } })).json().capability).toBe(
      "unknown",
    );
  });

  it("con la instalación vacía la capacidad queda unknown, no full", async () => {
    mock.setDevices([]);
    const id = (await createServer()).json().id;

    const res = await app.inject({ method: "GET", url: `/api/servers/${id}/diagnostics`, headers: { cookie } });
    expect(res.json()).toMatchObject({ devices: { ok: true, count: 0 }, capability: "unknown" });
  });

  it("un servidor caído no es un token roto", async () => {
    const id = (await createServer({ baseUrl: "http://127.0.0.1:1" })).json().id;
    const res = await app.inject({ method: "GET", url: `/api/servers/${id}/diagnostics`, headers: { cookie } });

    expect(res.json().health).toMatchObject({ ok: false, kind: "unreachable" });
  });
});

describe("edición y baja", () => {
  it("cambiar el token invalida el cliente cacheado", async () => {
    const id = (await createServer()).json().id;

    await app.inject({
      method: "PATCH",
      url: `/api/servers/${id}`,
      headers: { cookie },
      payload: { token: "ya-no-vale" },
    });

    const res = await app.inject({
      method: "GET",
      url: `/api/servers/${id}/devices?refresh=1`,
      headers: { cookie },
    });
    expect(res.json().kind).toBe("unauthorized");
  });

  it("editar sin token conserva el vigente", async () => {
    const id = (await createServer()).json().id;

    const patched = await app.inject({
      method: "PATCH",
      url: `/api/servers/${id}`,
      headers: { cookie },
      payload: { name: "planta-baja" },
    });
    expect(patched.json().name).toBe("planta-baja");

    const res = await app.inject({ method: "GET", url: `/api/servers/${id}/devices`, headers: { cookie } });
    expect(res.statusCode).toBe(200);
  });

  it("borra y deja de existir", async () => {
    const id = (await createServer()).json().id;

    expect((await app.inject({ method: "DELETE", url: `/api/servers/${id}`, headers: { cookie } })).statusCode).toBe(204);
    expect((await app.inject({ method: "GET", url: `/api/servers/${id}`, headers: { cookie } })).statusCode).toBe(404);
  });
});
