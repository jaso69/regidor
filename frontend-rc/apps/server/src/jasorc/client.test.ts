import { MockJasoRc } from "@jaso-panel/mock-jaso-rc";
import { afterAll, beforeAll, beforeEach, describe, expect, it } from "vitest";
import { JasoRcClient } from "./client.js";
import { JasoRcError } from "./errors.js";

let mock: MockJasoRc;
let client: JasoRcClient;

beforeAll(async () => {
  mock = new MockJasoRc();
  await mock.listen(0);
  client = new JasoRcClient({ baseUrl: mock.baseUrl, token: mock.token });
});

afterAll(async () => {
  await client.close();
  await mock.close();
});

beforeEach(() => {
  mock.resetStats();
  mock.setForbidNetwork(false);
  mock.setDevices([
    {
      id: "proyector-sala1",
      driver: "pjlink",
      host: "192.168.1.50",
      port: 4352,
      commands: ["power_on", "power_off"],
      status: { power: "on", input: "31" },
    },
  ]);
});

/** Falla el test si la promesa no rechaza con un `JasoRcError` del tipo esperado. */
async function expectKind(promise: Promise<unknown>, kind: string): Promise<JasoRcError> {
  try {
    await promise;
  } catch (err) {
    expect(err).toBeInstanceOf(JasoRcError);
    expect((err as JasoRcError).kind).toBe(kind);
    return err as JasoRcError;
  }
  throw new Error(`se esperaba un JasoRcError "${kind}" y no hubo error`);
}

describe("camino feliz", () => {
  it("consulta /health", async () => {
    expect(await client.health()).toEqual({ status: "ok" });
  });

  it("lista equipos", async () => {
    const devices = await client.listDevices();
    expect(devices).toHaveLength(1);
    expect(devices[0]!.commands).toEqual(["power_on", "power_off"]);
  });

  it("lee el estado", async () => {
    expect(await client.getStatus("proyector-sala1")).toEqual({
      reachable: true,
      power: "on",
      input: "31",
    });
  });

  it("ejecuta un comando", async () => {
    expect(await client.runCommand("proyector-sala1", "power_on")).toEqual({ raw: "OK power_on" });
  });
});

describe("los dos 403, que significan cosas opuestas", () => {
  it("texto plano sin JSON => problema de red, no de token", async () => {
    mock.setForbidNetwork(true);

    // El fallo que este test previene: `res.json()` a ciegas revienta con un cuerpo
    // que no es JSON, y el operador acaba persiguiendo un token que estaba bien.
    const err = await expectKind(client.listDevices(), "forbidden_network");
    expect(err.detail).toBe("origen no autorizado");
    expect(err.retryable).toBe(false);
  });

  it("JSON => token de solo lectura", async () => {
    const readonly = new JasoRcClient({ baseUrl: mock.baseUrl, token: mock.readonlyToken });
    const err = await expectKind(readonly.runCommand("proyector-sala1", "power_on"), "readonly");
    expect(err.detail).toContain("solo lectura");
    await readonly.close();
  });

  it("un token de solo lectura sí puede leer", async () => {
    const readonly = new JasoRcClient({ baseUrl: mock.baseUrl, token: mock.readonlyToken });
    expect(await readonly.listDevices()).toHaveLength(1);
    await readonly.close();
  });

  it("allow_cidrs corta incluso /health", async () => {
    mock.setForbidNetwork(true);
    await expectKind(client.health(), "forbidden_network");
  });
});

describe("errores restantes", () => {
  it("401 sin token válido", async () => {
    const anon = new JasoRcClient({ baseUrl: mock.baseUrl, token: "inventado" });
    await expectKind(anon.listDevices(), "unauthorized");
    await anon.close();
  });

  it("404 con un equipo que no existe", async () => {
    await expectKind(client.getStatus("no-existo"), "not_found");
  });

  it("502 con un comando no configurado, no 404", async () => {
    const err = await expectKind(client.runCommand("proyector-sala1", "inventado"), "device_error");
    expect(err.retryable).toBe(true);
  });

  it("502 con un equipo que falla duro", async () => {
    mock.setDevices([
      { id: "p", driver: "pjlink", host: "h", port: 1, commands: ["on"], down: "http_502" },
    ]);
    await expectKind(client.getStatus("p"), "device_error");
  });

  it("unreachable si no hay servidor al otro lado", async () => {
    const caido = new JasoRcClient({ baseUrl: "http://127.0.0.1:1", token: "x" });
    const err = await expectKind(caido.health(), "unreachable");
    expect(err.retryable).toBe(true);
    await caido.close();
  });
});

describe("equipo caído", () => {
  it("reachable:false llega como éxito, no como error", async () => {
    // La trampa del §4.4: la mayoría de drivers devuelven **200** con `reachable:false`.
    // Un cliente que solo mire el código HTTP se cree que el proyector está encendido.
    mock.setDevices([
      { id: "p", driver: "pjlink", host: "h", port: 1, commands: ["on"], down: "status_unreachable" },
    ]);

    const status = await client.getStatus("p");
    expect(status.reachable).toBe(false);
    expect(status.error).toContain("connection refused");
  });
});

describe("capacidad del token", () => {
  it("detecta un token completo sin tocar el equipo", async () => {
    expect(await client.probeTokenCapability("proyector-sala1")).toBe("full");

    // Lo importante: el sondeo no ejecutó ningún comando real del equipo.
    const stats = mock.getStats();
    expect(stats.commands["proyector-sala1 power_on"]).toBeUndefined();
    expect(stats.commands["proyector-sala1 power_off"]).toBeUndefined();
  });

  it("detecta un token de solo lectura", async () => {
    const readonly = new JasoRcClient({ baseUrl: mock.baseUrl, token: mock.readonlyToken });
    expect(await readonly.probeTokenCapability("proyector-sala1")).toBe("readonly");
    await readonly.close();
  });
});
