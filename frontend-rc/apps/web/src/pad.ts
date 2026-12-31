import type { Widget } from "@jaso-panel/shared";

/** La cruceta de una cámara: dónde va cada botón, en columnas y filas. Se pulsa mirando la imagen, no el botón. */
const PLACES: Record<string, { x: number; y: number; h: number }> = {
  ptz_up: { x: 1, y: 0, h: 1 },
  ptz_left: { x: 0, y: 1, h: 1 },
  ptz_home: { x: 1, y: 1, h: 1 },
  ptz_right: { x: 2, y: 1, h: 1 },
  ptz_down: { x: 1, y: 2, h: 1 },
  zoom_in: { x: 3, y: 0, h: 1.5 },
  zoom_out: { x: 3, y: 1.5, h: 1.5 },
};
const ARROWS = ["ptz_up", "ptz_left", "ptz_right", "ptz_down"];

/** Los que forman la cruceta, o ninguno: sin las cuatro flechas son botones sueltos. */
export function padOf<T extends { command: string }>(list: T[]): T[] {
  return ARROWS.every((a) => list.some((c) => c.command === a)) ? list.filter((c) => c.command in PLACES) : [];
}

/** Las cajas de la cruceta en un rectángulo. */
export function padBoxes(commands: string[], area: { x: number; y: number; w: number; h: number }, gap: number) {
  const columns = commands.some((c) => c.startsWith("zoom_")) ? 4 : 3;
  const w = (area.w - (columns - 1) * gap) / columns;
  const row = (area.h - 2 * gap) / 3;
  return commands.map((command) => {
    const p = PLACES[command]!;
    const y = area.y + p.y * (row + gap);
    return { x: Math.round(area.x + p.x * (w + gap)), y: Math.round(y), w: Math.floor(w), h: Math.floor(p.h * (row + gap) - gap) };
  });
}

/** Una flecha o una lupa se entienden solas: su nombre es solo para el lector de pantalla. */
export const iconOnly = (w: Widget) => w.kind === "button" && w.icon !== undefined && ["up", "down", "left", "right", "center", "zoomin", "zoomout"].includes(w.icon);
