import type { CommandParams, CommandResult, DeviceStatus, DeviceView } from "@jaso-panel/shared";
import { Agent, fetch as undiciFetch, type Dispatcher } from "undici";
import { JasoRcError, errorFromResponse } from "./errors.js";

/** Timeouts del backend: `status` 5 s, comando 10 s (§4.4, §4.5). Los nuestros van por encima. */
const STATUS_TIMEOUT_MS = 7_000;
const COMMAND_TIMEOUT_MS = 12_000;
const DEFAULT_TIMEOUT_MS = 5_000;

/**
 * Nombre de comando que no existe en ningún equipo. Sirve para averiguar si un token es
 * `readonly` sin encender ni apagar nada: jaso-rc comprueba el permiso antes de mirar si
 * el comando está configurado, así que un token de solo lectura recibe **403** y uno
 * completo recibe **502** («comando no configurado»). Ninguno de los dos toca el equipo.
 */
const PROBE_COMMAND = "__jaso_panel_probe__";

export type TokenCapability = "full" | "readonly" | "unknown";

export interface JasoRcClientOptions {
  baseUrl: string;
  token: string;
  /** Certificado de la CA en PEM. Para el autofirmado que genera `jaso-rc -gen-cert`. */
  caCert?: string | undefined;
  /** Acepta cualquier certificado. Explícito y visible en la UI; nunca por defecto. */
  insecureSkipVerify?: boolean | undefined;
}

export class JasoRcClient {
  private readonly baseUrl: string;
  private readonly token: string;
  private readonly dispatcher: Dispatcher | undefined;

  constructor(opts: JasoRcClientOptions) {
    this.baseUrl = opts.baseUrl.replace(/\/+$/, "");
    this.token = opts.token;
    this.dispatcher = buildDispatcher(opts);
  }

  async close(): Promise<void> {
    await this.dispatcher?.close();
  }

  /** Único endpoint abierto, pero `allow_cidrs` también lo corta (§4.1). */
  async health(): Promise<{ status: string }> {
    return this.request("/health", { timeoutMs: DEFAULT_TIMEOUT_MS });
  }

  async listDevices(): Promise<DeviceView[]> {
    const body = await this.request<{ devices: DeviceView[] }>("/api/devices", {
      timeoutMs: DEFAULT_TIMEOUT_MS,
    });
    return body.devices ?? [];
  }

  async getDevice(id: string): Promise<DeviceView> {
    return this.request(`/api/devices/${encodeURIComponent(id)}`, { timeoutMs: DEFAULT_TIMEOUT_MS });
  }

  async getStatus(id: string): Promise<DeviceStatus> {
    const body = await this.request<{ id: string; status: DeviceStatus }>(
      `/api/devices/${encodeURIComponent(id)}/status`,
      { timeoutMs: STATUS_TIMEOUT_MS },
    );
    return body.status ?? {};
  }

  /**
   * Siempre por POST: en GET todos los parámetros llegarían al driver como strings
   * (`"200"`, no `200`) y los drivers que esperan un número fallarían (§4.5).
   */
  async runCommand(id: string, command: string, params?: CommandParams): Promise<CommandResult> {
    const body = await this.request<{ id: string; command: string; result: CommandResult }>(
      `/api/devices/${encodeURIComponent(id)}/commands/${encodeURIComponent(command)}`,
      { method: "POST", body: params, timeoutMs: COMMAND_TIMEOUT_MS },
    );
    return body.result ?? {};
  }

  /**
   * Averigua si el token puede ejecutar comandos, sin ejecutar ninguno.
   *
   * Necesita al menos un equipo dado de alta: el sondeo va contra un comando inexistente
   * de un equipo existente. Si la instalación está vacía devuelve `"unknown"`, y entonces
   * la capacidad se descubre sola al primer 403 de un comando real.
   */
  async probeTokenCapability(deviceId: string): Promise<TokenCapability> {
    try {
      await this.runCommand(deviceId, PROBE_COMMAND);
      return "full"; // No debería ocurrir: el comando no existe.
    } catch (err) {
      if (!(err instanceof JasoRcError)) throw err;
      if (err.kind === "readonly") return "readonly";
      if (err.kind === "device_error") return "full";
      throw err;
    }
  }

  private async request<T>(
    path: string,
    opts: { method?: "GET" | "POST"; body?: unknown; timeoutMs: number },
  ): Promise<T> {
    const method = opts.method ?? "GET";
    let response: Awaited<ReturnType<typeof undiciFetch>>;

    try {
      response = await undiciFetch(this.baseUrl + path, {
        method,
        headers: {
          authorization: `Bearer ${this.token}`,
          ...(opts.body !== undefined ? { "content-type": "application/json" } : {}),
        },
        ...(opts.body !== undefined ? { body: JSON.stringify(opts.body) } : {}),
        signal: AbortSignal.timeout(opts.timeoutMs),
        // Una redirección desde una URL que teclea un administrador es un vector de SSRF,
        // y jaso-rc no redirige nunca. Un 3xx es una anomalía, no un salto que seguir.
        redirect: "manual",
        ...(this.dispatcher ? { dispatcher: this.dispatcher } : {}),
      });
    } catch (cause) {
      throw new JasoRcError("unreachable", { cause });
    }

    const contentType = response.headers.get("content-type") ?? "";
    const text = await response.text();

    if (!response.ok) throw errorFromResponse(response.status, contentType, text);

    if (!contentType.includes("json")) {
      throw new JasoRcError("server_error", {
        status: response.status,
        detail: `se esperaba JSON y llegó "${contentType}"`,
      });
    }

    try {
      return JSON.parse(text) as T;
    } catch (cause) {
      throw new JasoRcError("server_error", { status: response.status, detail: "JSON ilegible", cause });
    }
  }
}

function buildDispatcher(opts: JasoRcClientOptions): Dispatcher | undefined {
  if (!opts.baseUrl.startsWith("https:")) return undefined;
  if (opts.insecureSkipVerify) return new Agent({ connect: { rejectUnauthorized: false } });
  if (opts.caCert) return new Agent({ connect: { ca: opts.caCert } });
  return undefined;
}
