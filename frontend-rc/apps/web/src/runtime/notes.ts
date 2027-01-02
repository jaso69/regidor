import { holdMsOf, refKey, type Widget } from "@jaso-panel/shared";
import { tr } from "../idioma.js";
import { MACROS } from "../macros.js";

/**
 * La indicación que va debajo de los presets de un equipo: cómo se cargan y si se pueden guardar. No es un
 * elemento del mando: sale de lo que hace cada botón, así que vale para los mandos ya hechos y no se queda vieja.
 */
type Button = Extract<Widget, { kind: "button" }>;

const NUMBERED = /^(?:preset|scene|escena|snapshot)_?\d+$/;
/** Un control o un botón que carga algo guardado en el equipo. */
export const isPreset = (c: { command: string; preset?: boolean; hold?: unknown; save?: unknown }) =>
  c.preset === true || c.hold !== undefined || c.save !== undefined || NUMBERED.test(c.command);

/** Los presets de cada equipo entre unos elementos, en su orden. */
export function presetGroups(widgets: Widget[]): Button[][] {
  const groups = new Map<string, Button[]>();
  for (const w of widgets) {
    if (w.kind !== "button" || w.ref.deviceId === MACROS || !isPreset(w)) continue;
    const key = refKey(w.ref);
    groups.set(key, [...(groups.get(key) ?? []), w]);
  }
  return [...groups.values()];
}

export function noteFor(presets: Button[]): string {
  const load = tr("Toca para cargar", "Tap to load");
  const saved = presets.filter((w) => w.hold);
  if (saved.length === 0) return `${load} · ${presets.length === 1 ? tr("No se puede guardar", "It cannot be saved") : tr("No se pueden guardar", "They cannot be saved")}`;
  const s = Math.max(...saved.map((w) => holdMsOf(w.hold!))) / 1000;
  const hold = tr(`Mantén ${s} s para guardar`, `Hold ${s} s to save`);
  if (saved.length === presets.length) return `${load} · ${hold}`;
  return `${load} · ${hold}${saved.length <= 3 ? tr(" solo ", " only ") + saved.map((w) => w.label).join(", ") : tr(" (solo algunos)", " (only some)")}`;
}

/** La que ponía el programa encima de los presets de una cámara hasta la 0.19: la sustituye esta. */
export const isOldNote = (w: Widget) => w.kind === "label" && /^Presets: (?:toca para ir, mantén|tap to recall, hold) 2 s /.test(w.text);

/** En el lienzo cabe justa entre dos filas del mismo bloque. */
export const DRAWN_NOTE_H = 18;
export const DRAWN_NOTE_GAP = 2;

/** Lo que mide en la tablet: en una columna estrecha, más de una línea. */
export const noteHeight = (text: string, width: number) => 20 + 17 * (Math.ceil((text.length * 7) / Math.max(1, width)) - 1);
