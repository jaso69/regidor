import type { Canvas, Page, Widget } from "@jaso-panel/shared";

/** Lienzo de diseño por defecto de una página nueva: 16:10 horizontal, el formato de una tablet. */
export const DEFAULT_CANVAS: Canvas = { w: 1280, h: 800 };

/**
 * Identificador nuevo (UUID v4).
 *
 * `crypto.randomUUID()` solo existe en **contextos seguros**: HTTPS o `localhost`. El
 * aparato sirve la interfaz por HTTP en la IP de la LAN (una tablet de pared no acepta
 * un certificado sin dueño), y allí esa función no existe: crear un layout, una página o
 * un elemento fallaba con un `TypeError` que no se veía en ninguna parte.
 *
 * `crypto.getRandomValues()` sí está disponible en contextos inseguros, así que el UUID
 * se arma a mano con la misma forma (versión 4 y variante RFC 4122).
 */
export const newId = (): string => {
  if (typeof crypto.randomUUID === "function") return crypto.randomUUID();

  const bytes = crypto.getRandomValues(new Uint8Array(16));
  bytes[6] = (bytes[6]! & 0x0f) | 0x40; // versión 4
  bytes[8] = (bytes[8]! & 0x3f) | 0x80; // variante RFC 4122
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
};

export function clamp(value: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, value));
}

/** Un rectángulo centrado en el lienzo, del tamaño pedido. El punto de partida de un elemento nuevo. */
export function centeredBox(canvas: Canvas, w: number, h: number): { x: number; y: number; w: number; h: number } {
  return {
    x: Math.round((canvas.w - w) / 2),
    y: Math.round((canvas.h - h) / 2),
    w: Math.min(w, canvas.w),
    h: Math.min(h, canvas.h),
  };
}

/**
 * Convierte una página de **rejilla** (v1, sin `canvas`) en una de **lienzo**, repartiendo sus
 * widgets en un flujo por columnas. Es una aproximación de una sola vez: la rejilla no guarda
 * posición real (el runtime los auto-colocaba en orden), así que aquí se les da una de partida
 * y el autor los recoloca. Una página que ya es de lienzo se devuelve intacta.
 */
export function convertPageToCanvas(page: Page, canvas: Canvas = DEFAULT_CANVAS): Page {
  if (page.canvas) return page;

  const columns = page.columns || 6;
  const cellW = Math.floor(canvas.w / columns);
  const cellH = 120;

  const widgets: Widget[] = page.widgets.map((el, i) => ({
    ...el,
    x: (i % columns) * cellW,
    y: Math.floor(i / columns) * cellH,
    w: clamp((el.w || 1) * cellW, 40, canvas.w),
    h: clamp((el.h || 1) * cellH, 40, canvas.h),
  }));

  return { ...page, canvas, widgets };
}

/** Texto corto para las listas del editor: qué es cada elemento de un vistazo. */
export function elementSummary(widget: Widget): string {
  switch (widget.kind) {
    case "button":
    case "macro":
    case "slider":
      return `${widget.kind} · ${widget.label}`;
    case "label":
      return `etiqueta · ${widget.text || "—"}`;
    case "icon":
      return `icono · ${widget.iconId}`;
    case "image":
      return "imagen";
    case "status":
      return `estado · ${widget.ref.deviceId}`;
    case "text":
      return `texto · ${widget.text}`;
    case "spacer":
      return "espaciador";
  }
}
