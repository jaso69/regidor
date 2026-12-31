import { existsSync, mkdirSync } from "node:fs";
import { resolve } from "node:path";
import { MIN_POLL_INTERVAL_MS } from "./status/engine.js";

export interface Config {
  host: string;
  port: number;
  dataDir: string;
  dbPath: string;
  /** Caducidad **absoluta** de la sesión del editor, no deslizante. */
  sessionTtlMs: number;
  /**
   * Clave de 32 bytes que cifra los tokens de jaso-rc en reposo (AES-256-GCM).
   * Sin ella el servidor no arranca: mejor caído que guardando credenciales en claro.
   */
  secret: Buffer;
  /** `Secure` en la cookie de sesión. Debe estar activo tras un proxy TLS. */
  secureCookies: boolean;
  /** Cada cuánto se relee el estado de un equipo que alguien está mirando. */
  statusPollIntervalMs: number;
}

export function loadConfig(env: NodeJS.ProcessEnv = process.env): Config {
  const dataDir = resolve(env["JASO_PANEL_DATA_DIR"] ?? "./data");
  if (!existsSync(dataDir)) mkdirSync(dataDir, { recursive: true, mode: 0o700 });

  return {
    host: env["JASO_PANEL_HOST"] ?? "127.0.0.1",
    port: Number(env["JASO_PANEL_PORT"] ?? 8090),
    dataDir,
    dbPath: resolve(dataDir, "jaso-panel.db"),
    sessionTtlMs: Number(env["JASO_PANEL_SESSION_TTL_HOURS"] ?? 12) * 3600_000,
    secret: readSecret(env["JASO_PANEL_SECRET"]),
    secureCookies: env["JASO_PANEL_SECURE_COOKIES"] === "true",
    statusPollIntervalMs: readPollInterval(env["JASO_PANEL_POLL_SECONDS"]),
  };
}

/**
 * El suelo de 5 s se aplica aquí, en el borde: un administrador con prisa que ponga `1`
 * no puede convertir una sala de veinte equipos en una tormenta contra jaso-rc. El motor
 * acepta cualquier intervalo; quien lo configura, no.
 */
function readPollInterval(raw: string | undefined): number {
  const seconds = Number(raw ?? 5);
  if (!Number.isFinite(seconds)) return MIN_POLL_INTERVAL_MS;
  return Math.max(MIN_POLL_INTERVAL_MS, seconds * 1000);
}

function readSecret(raw: string | undefined): Buffer {
  if (!raw) {
    throw new Error(
      "Falta JASO_PANEL_SECRET. Genera una con: npm run admin:secret -w @jaso-panel/server",
    );
  }
  const secret = Buffer.from(raw, "base64");
  if (secret.length !== 32) {
    throw new Error(`JASO_PANEL_SECRET debe ser 32 bytes en base64, tiene ${secret.length}`);
  }
  return secret;
}
