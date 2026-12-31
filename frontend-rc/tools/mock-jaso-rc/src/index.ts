import { createServer, type IncomingMessage, type Server, type ServerResponse } from "node:http";
import type { AddressInfo } from "node:net";

/**
 * jaso-rc falso. Reproduce la superficie de la API de `jaso-rc/README.md` y, sobre todo,
 * **todos sus caminos de error** (§5), que un backend real no da a demanda.
 *
 * Además cuenta las peticiones: así se puede afirmar en un test que veinte paneles
 * mirando el mismo equipo generan **un** `GET /status` por ciclo, no veinte.
 *
 * El namespace `/__mock/**` no existe en el jaso-rc real y sirve para conducirlo.
 */

export type FailMode =
  /** El driver responde 200 con `reachable:false`. Es lo que hace la mayoría (§4.4). */
  | "status_unreachable"
  /** El driver falla duro: 502. También ocurre. */
  | "http_502";

export interface MockDevice {
  id: string;
  driver: string;
  host: string;
  port: number;
  commands: string[];
  /** Claves extra de `status` cuando el equipo va bien. Mapa abierto. */
  status?: Record<string, unknown>;
  down?: FailMode;
  /** Retardo de `status`, para probar el timeout de 5 s del backend real. */
  statusDelayMs?: number;
  /** Retardo de un comando, para observar un equipo «ocupado» mientras dura. */
  commandDelayMs?: number;
}

export interface MockOptions {
  token?: string;
  readonlyToken?: string;
  devices?: MockDevice[];
  /** Simula una IP fuera de `allow_cidrs`: 403 en texto plano en **todo**, incluido `/health`. */
  forbidNetwork?: boolean;
  serialPorts?: string[];
}

export interface MockStats {
  /** `GET /api/devices/{id}/status` por equipo. */
  status: Record<string, number>;
  /** `POST|GET /api/devices/{id}/commands/{cmd}` por `"{id} {cmd}"`. */
  commands: Record<string, number>;
  devices: number;
  health: number;
}

const DEFAULT_DEVICES: MockDevice[] = [
  {
    id: "proyector-sala1",
    driver: "pjlink",
    host: "192.168.1.50",
    port: 4352,
    commands: ["power_on", "power_off", "input_hdmi1"],
    status: { power: "on", input: "31", lamp: "1200 1" },
  },
  {
    id: "luz-sala1",
    driver: "dali-load",
    host: "",
    port: 0,
    commands: ["on", "off", "level", "scene"],
    status: { target: "A5", level: 200, power: true },
  },
];

export class MockJasoRc {
  readonly token: string;
  readonly readonlyToken: string;

  private devices: MockDevice[];
  private forbidNetwork: boolean;
  private serialPorts: string[];
  private stats: MockStats = { status: {}, commands: {}, devices: 0, health: 0 };
  private server: Server;

  constructor(opts: MockOptions = {}) {
    this.token = opts.token ?? "token-de-prueba";
    this.readonlyToken = opts.readonlyToken ?? "token-solo-lectura";
    this.devices = opts.devices ?? structuredClone(DEFAULT_DEVICES);
    this.forbidNetwork = opts.forbidNetwork ?? false;
    this.serialPorts = opts.serialPorts ?? ["/dev/ttyUSB0", "/dev/ttyS1"];
    this.server = createServer((req, res) => {
      this.handle(req, res).catch((err: unknown) => {
        sendJson(res, 500, { error: String(err) });
      });
    });
  }

  async listen(port = 0): Promise<number> {
    await new Promise<void>((resolve) => this.server.listen(port, "127.0.0.1", resolve));
    return (this.server.address() as AddressInfo).port;
  }

  async close(): Promise<void> {
    await new Promise<void>((resolve, reject) => {
      this.server.close((err) => (err ? reject(err) : resolve()));
    });
  }

  get baseUrl(): string {
    const addr = this.server.address() as AddressInfo;
    return `http://127.0.0.1:${addr.port}`;
  }

  /** El registro cambia en caliente en el jaso-rc real (§6.4). Aquí también. */
  setDevices(devices: MockDevice[]): void {
    this.devices = structuredClone(devices);
  }

  setForbidNetwork(on: boolean): void {
    this.forbidNetwork = on;
  }

  getStats(): MockStats {
    return structuredClone(this.stats);
  }

  resetStats(): void {
    this.stats = { status: {}, commands: {}, devices: 0, health: 0 };
  }

  private async handle(req: IncomingMessage, res: ServerResponse): Promise<void> {
    const url = new URL(req.url ?? "/", "http://localhost");
    const path = url.pathname;

    if (path.startsWith("/__mock/")) return this.handleMockControl(req, res, path);

    // `allow_cidrs` filtra API y UI a la vez, y responde **texto plano**, no JSON (§3.3).
    // Corta incluso `/health`, que por lo demás es el único endpoint abierto.
    if (this.forbidNetwork) {
      res.writeHead(403, { "content-type": "text/plain; charset=utf-8" });
      res.end("origen no autorizado");
      return;
    }

    if (path === "/health") {
      if (req.method !== "GET") return sendStatusOnly(res, 405);
      this.stats.health++;
      return sendJson(res, 200, { status: "ok" });
    }

    if (!path.startsWith("/api/")) return sendStatusOnly(res, 404);

    const auth = this.authenticate(req, url);
    if (auth === null) {
      res.setHeader("WWW-Authenticate", 'Bearer realm="jaso-rc"');
      return sendJson(res, 401, { error: "token no válido o ausente" });
    }

    if (path === "/api/serial-ports") {
      if (req.method !== "GET") return sendStatusOnly(res, 405);
      return sendJson(res, 200, { ports: this.serialPorts });
    }

    if (path === "/api/devices") {
      if (req.method !== "GET") return sendStatusOnly(res, 405);
      this.stats.devices++;
      return sendJson(res, 200, { devices: this.devices.map(toDeviceView) });
    }

    const segments = path.split("/").filter(Boolean); // api devices {id} [status|commands {cmd}]
    if (segments[0] !== "api" || segments[1] !== "devices" || segments.length < 3) {
      return sendStatusOnly(res, 404);
    }

    const id = decodeURIComponent(segments[2]!);
    const device = this.devices.find((d) => d.id === id);
    if (!device) return sendJson(res, 404, { error: "equipo no encontrado" });

    if (segments.length === 3) {
      if (req.method !== "GET") return sendStatusOnly(res, 405);
      return sendJson(res, 200, toDeviceView(device));
    }

    if (segments.length === 4 && segments[3] === "status") {
      if (req.method !== "GET") return sendStatusOnly(res, 405);
      return this.handleStatus(res, device);
    }

    if (segments.length === 5 && segments[3] === "commands") {
      const cmd = decodeURIComponent(segments[4]!);
      return this.handleCommand(req, res, device, cmd, auth.readonly);
    }

    return sendStatusOnly(res, 404);
  }

  private async handleStatus(res: ServerResponse, device: MockDevice): Promise<void> {
    this.stats.status[device.id] = (this.stats.status[device.id] ?? 0) + 1;

    if (device.statusDelayMs) await sleep(device.statusDelayMs);

    if (device.down === "http_502") {
      return sendJson(res, 502, { error: "el equipo no responde: i/o timeout" });
    }
    if (device.down === "status_unreachable") {
      // 200 con reachable:false. La trampa del §4.4: un equipo caído no siempre es un error HTTP.
      return sendJson(res, 200, {
        id: device.id,
        status: { reachable: false, error: "dial tcp: connection refused" },
      });
    }
    return sendJson(res, 200, {
      id: device.id,
      status: { reachable: true, ...(device.status ?? {}) },
    });
  }

  private async handleCommand(
    req: IncomingMessage,
    res: ServerResponse,
    device: MockDevice,
    cmd: string,
    readonly: boolean,
  ): Promise<void> {
    if (req.method !== "GET" && req.method !== "POST") return sendStatusOnly(res, 405);

    if (readonly) {
      return sendJson(res, 403, { error: "token de solo lectura: no puede ejecutar comandos" });
    }

    if (req.method === "POST") {
      const body = await readBody(req);
      if (body.length > 0) {
        try {
          JSON.parse(body);
        } catch (err) {
          return sendJson(res, 400, { error: `cuerpo JSON inválido: ${String(err)}` });
        }
      }
    }

    this.stats.commands[`${device.id} ${cmd}`] = (this.stats.commands[`${device.id} ${cmd}`] ?? 0) + 1;

    if (device.commandDelayMs) await sleep(device.commandDelayMs);

    // Un comando no configurado da **502**, no 404 (§5).
    if (!device.commands.includes(cmd)) {
      return sendJson(res, 502, { error: `comando no configurado: ${cmd}` });
    }
    if (device.down) {
      return sendJson(res, 502, { error: "el equipo no responde: i/o timeout" });
    }

    return sendJson(res, 200, { id: device.id, command: cmd, result: { raw: `OK ${cmd}` } });
  }

  /** `null` = 401. jaso-rc admite `Authorization: Bearer` y `?token=` (§3.1). */
  private authenticate(req: IncomingMessage, url: URL): { readonly: boolean } | null {
    const header = req.headers.authorization;
    let presented: string | null = null;

    if (header?.startsWith("Bearer ")) presented = header.slice("Bearer ".length);
    else if (url.searchParams.has("token")) presented = url.searchParams.get("token");

    if (presented === this.token) return { readonly: false };
    if (presented === this.readonlyToken) return { readonly: true };
    return null;
  }

  private async handleMockControl(
    req: IncomingMessage,
    res: ServerResponse,
    path: string,
  ): Promise<void> {
    if (path === "/__mock/stats" && req.method === "GET") {
      return sendJson(res, 200, this.getStats());
    }
    if (path === "/__mock/stats/reset" && req.method === "POST") {
      this.resetStats();
      return sendStatusOnly(res, 204);
    }
    if (path === "/__mock/devices" && req.method === "PUT") {
      this.setDevices(JSON.parse(await readBody(req)) as MockDevice[]);
      return sendStatusOnly(res, 204);
    }
    if (path === "/__mock/forbid-network" && req.method === "POST") {
      const { on } = JSON.parse(await readBody(req)) as { on: boolean };
      this.setForbidNetwork(on);
      return sendStatusOnly(res, 204);
    }
    return sendStatusOnly(res, 404);
  }
}

function toDeviceView(d: MockDevice) {
  return { id: d.id, driver: d.driver, host: d.host, port: d.port, commands: d.commands };
}

function sendJson(res: ServerResponse, status: number, body: unknown): void {
  res.writeHead(status, { "content-type": "application/json; charset=utf-8" });
  res.end(JSON.stringify(body));
}

function sendStatusOnly(res: ServerResponse, status: number): void {
  res.writeHead(status);
  res.end();
}

function readBody(req: IncomingMessage): Promise<string> {
  return new Promise((resolve, reject) => {
    const chunks: Buffer[] = [];
    req.on("data", (c: Buffer) => chunks.push(c));
    req.on("end", () => resolve(Buffer.concat(chunks).toString("utf8")));
    req.on("error", reject);
  });
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}
