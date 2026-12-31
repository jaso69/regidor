import type { Trigger, WidgetExecution } from "@jaso-panel/shared";
import { api } from "./client.js";
import type { PanelSession } from "./types.js";

/**
 * La credencial del panel vive en el propio dispositivo. No es el token de jaso-rc —ese no
 * sale nunca del servidor—, sino una credencial opaca de este panel, revocable desde el
 * editor sin tocar los demás.
 */
const CREDENTIAL_KEY = "jaso-panel.credential";

export function readCredential(): string | null {
  return localStorage.getItem(CREDENTIAL_KEY);
}

export function storeCredential(credential: string): void {
  localStorage.setItem(CREDENTIAL_KEY, credential);
}

export function forgetCredential(): void {
  localStorage.removeItem(CREDENTIAL_KEY);
}

export async function pair(code: string): Promise<string> {
  const { credential } = await api<{ credential: string }>("/api/panel/pair", {
    method: "POST",
    body: { code },
  });
  storeCredential(credential);
  return credential;
}

export function fetchSession(credential: string): Promise<PanelSession> {
  return api<PanelSession>("/api/panel/me", { credential });
}

/** `trigger` ausente = toque (`press`), que es lo que el servidor asume. */
export function executeWidget(
  credential: string,
  widgetId: string,
  value?: number,
  trigger?: Trigger,
): Promise<WidgetExecution> {
  return api(`/api/panel/widgets/${encodeURIComponent(widgetId)}/execute`, {
    method: "POST",
    credential,
    body: {
      ...(value === undefined ? {} : { value }),
      ...(trigger === undefined || trigger === "press" ? {} : { trigger }),
    },
  });
}
