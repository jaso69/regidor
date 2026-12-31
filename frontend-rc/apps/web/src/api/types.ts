import type { ControlStep, DeviceView, Layout } from "@jaso-panel/shared";

export type TokenCapability = "full" | "readonly" | "unknown";

export interface ServerView {
  id: string;
  name: string;
  baseUrl: string;
  hasCaCert: boolean;
  insecure: boolean;
  capability: TokenCapability;
}

export interface LayoutMeta {
  id: string;
  name: string;
  createdAt: number;
  updatedAt: number;
}

export interface LayoutRecord extends LayoutMeta {
  layout: Layout;
}

export interface PanelView {
  id: string;
  name: string;
  layoutId: string;
  paired: boolean;
  pairedAt: number | null;
  lastSeenAt: number | null;
}

export interface AssetView {
  id: string;
  name: string;
  mime: string;
  bytes: number;
  sha256: string;
  createdAt: number;
}

export interface WidgetProblem {
  widgetId: string;
  kind: "unknown_server" | "unknown_device" | "unknown_command";
  message: string;
}

export interface PanelSession {
  panel: { id: string; name: string };
  layout: Layout;
  brokenWidgets: WidgetProblem[];
  capabilities: Record<string, TokenCapability>;
  /** Los pasos de las macros de la sala que hay en el mando, por servidor y macro. Ausente en un servidor anterior. */
  macros?: Record<string, Record<string, ControlStep[]>>;
}

export interface Diagnostics {
  baseUrl: string;
  tls: { https: boolean; certificateVerified: boolean; customCa: boolean };
  health: { ok: boolean; kind?: string; message?: string; detail?: string };
  devices: { ok: true; count: number } | { ok: false; kind: string; message: string; detail?: string };
  capability: TokenCapability;
}

export type { DeviceView, Layout };
