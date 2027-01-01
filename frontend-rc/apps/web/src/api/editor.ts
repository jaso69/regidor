import type { Layout } from "@jaso-panel/shared";
import { ApiError, api } from "./client.js";
import type {
  AssetView,
  Diagnostics,
  DeviceView,
  LayoutMeta,
  LayoutRecord,
  PanelView,
  ServerView,
  WidgetProblem,
} from "./types.js";
import { tr } from "../idioma.js";

export const auth = {
  login: (password: string) => api<{ ok: true }>("/api/auth/login", { method: "POST", body: { password } }),
  logout: () => api<{ ok: true }>("/api/auth/logout", { method: "POST" }),
  me: () => api<{ authenticated: true }>("/api/auth/me"),
  /** Vacía, la quita: solo se podrá entrar desde el propio equipo. */
  setPassword: (password: string) => api<{ hasPassword: boolean }>("/api/auth/password", { method: "PUT", body: { password } }),
};

export interface SystemInfo {
  /** Hay un jaso-rc en este mismo equipo, y su interfaz se sirve en `/ui`. */
  integrated: boolean;
  hasPassword: boolean;
  version: string;
  port: number;
  addresses: string[];
}

/** Lo que trae una copia. `soloEquipos`: de antes de la 0.13.0, sin mandos ni tablets. */
export interface BackupSummary {
  creada: number;
  equipos: number;
  mandos: string[];
  tablets: string[];
  soloEquipos: boolean;
}

export const backup = {
  url: "/api/backup",
  check: (file: File) => sendBackup(file, "?probar=1"),
  restore: (file: File) => sendBackup(file, ""),
};

async function sendBackup(file: File, query: string): Promise<BackupSummary> {
  const response = await fetch(`/api/backup${query}`, { method: "POST", headers: { "content-type": "application/octet-stream" }, body: file });
  const body = (await response.json().catch(() => ({}))) as BackupSummary & { error?: string };
  if (!response.ok) throw new ApiError(response.status, body.error ?? tr("No se ha podido leer la copia.", "The backup could not be read."));
  return body;
}

export const system = { get: () => api<SystemInfo>("/api/system") };

export const servers = {
  list: () => api<{ servers: ServerView[] }>("/api/servers").then((r) => r.servers),
  create: (body: { name: string; baseUrl: string; token: string; insecure?: boolean; caCert?: string }) =>
    api<ServerView>("/api/servers", { method: "POST", body }),
  remove: (id: string) => api<void>(`/api/servers/${id}`, { method: "DELETE" }),
  devices: (id: string, refresh = false) =>
    api<{ devices: DeviceView[] }>(`/api/servers/${id}/devices${refresh ? "?refresh=1" : ""}`).then((r) => r.devices),
  diagnostics: (id: string) => api<Diagnostics>(`/api/servers/${id}/diagnostics`),
};

export const layouts = {
  list: () => api<{ layouts: LayoutMeta[] }>("/api/layouts").then((r) => r.layouts),
  get: (id: string) => api<LayoutRecord>(`/api/layouts/${id}`),
  create: (layout: Layout) => api<LayoutRecord>("/api/layouts", { method: "POST", body: layout }),
  save: (id: string, layout: Layout) => api<LayoutRecord>(`/api/layouts/${id}`, { method: "PUT", body: layout }),
  remove: (id: string) => api<void>(`/api/layouts/${id}`, { method: "DELETE" }),
  validation: (id: string) =>
    api<{ problems: WidgetProblem[]; unverifiedServers: { serverId: string; reason: string }[] }>(
      `/api/layouts/${id}/validation`,
    ),
};

export const assets = {
  list: () => api<{ assets: AssetView[] }>("/api/assets").then((r) => r.assets),
  /**
   * Sube el fichero como cuerpo binario crudo (no multipart): el servidor lo buferiza por su
   * `Content-Type` (P6.2). Por eso no pasa por `api()`, que siempre serializa JSON.
   */
  upload: async (file: File): Promise<AssetView> => {
    const res = await fetch(`/api/assets?name=${encodeURIComponent(file.name)}`, {
      method: "POST",
      headers: { "content-type": file.type },
      body: file,
    });
    if (!res.ok) {
      const err = (await res.json().catch(() => ({}))) as { error?: string };
      throw new ApiError(res.status, err.error ?? tr("no se pudo subir la imagen", "the image could not be uploaded"));
    }
    return (await res.json()) as AssetView;
  },
  remove: (id: string) => api<void>(`/api/assets/${id}`, { method: "DELETE" }),
};

export const panels = {
  list: () => api<{ panels: PanelView[] }>("/api/panels").then((r) => r.panels),
  create: (name: string, layoutId: string) => api<PanelView>("/api/panels", { method: "POST", body: { name, layoutId } }),
  remove: (id: string) => api<void>(`/api/panels/${id}`, { method: "DELETE" }),
  revoke: (id: string) => api<PanelView>(`/api/panels/${id}/revoke`, { method: "POST" }),
  pairingCode: (id: string) => api<{ code: string; expiresAt: number }>(`/api/panels/${id}/pairing-code`, { method: "POST" }),
};
