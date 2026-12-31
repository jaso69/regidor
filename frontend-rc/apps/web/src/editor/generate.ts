import { LAYOUT_SCHEMA_VERSION, type DeviceControl, type DeviceView, type Layout, type MacroStep, type Page, type Widget } from "@jaso-panel/shared";
import { buttonIcon, titleIcon } from "../icons/auto.js";
import { MACROS } from "../macros.js";
import { padBoxes, padOf } from "../pad.js";
import { DEFAULT_CANVAS, newId } from "./canvas.js";

/** Un equipo y el servidor que lo lleva. */
export interface RoomDevice {
  serverId: string;
  device: DeviceView;
}

export const MARGIN = 40;
export const GAP = 32;
export const BUTTON_H = 72;
export const SLIDER_H = 104;
export const INNER = 12;
const TITLE_H = 44;
const PAD_H = 240;
const NOTE_H = 20;
const TOP = 128;
/** Lo que cabe en un bloque del lienzo. Un equipo con más, como una mesa, ocupa varios. */
const MAX_PER_BLOCK = 16;

/** `proyector-aula_3` → `Proyector aula 3`. */
export function deviceTitle(id: string): string {
  if (id === MACROS) return "Macros";
  const text = id.replace(/[-_]+/g, " ").trim();
  return text === "" ? id : text[0]!.toUpperCase() + text.slice(1);
}

/** Un jaso-rc anterior no publica los controles: se enseñan sus comandos tal cual. */
export function controlsOf(device: DeviceView): DeviceControl[] {
  return device.controls ?? device.commands.map((command) => ({ command, label: command, kind: "button" }));
}

/** El elemento de un control, en su sitio. */
export function controlWidget(
  { serverId, device }: RoomDevice,
  control: DeviceControl,
  box: { x: number; y: number; w: number; h: number },
): Widget {
  const base = { id: newId(), label: control.label, ref: { serverId, deviceId: device.id }, command: control.command, ...box };
  const icon = buttonIcon(control.label, control.command);
  const action = (command: string) => ({ ref: { serverId, deviceId: device.id }, command });
  const gestures = {
    ...(control.release ? { release: action(control.release) } : {}),
    ...(control.hold ? { hold: { message: `${control.label} guardado`, action: action(control.hold) } } : {}),
  };
  if (control.kind === "button") return { ...base, kind: "button", ...gestures, ...(icon ? { icon } : {}), ...(control.statusKey ? { statusKey: control.statusKey } : {}) };
  return {
    ...base,
    kind: "slider",
    param: "value",
    min: control.min ?? 0,
    max: control.max ?? 100,
    step: control.step ?? 1,
    display: control.display ?? "percent",
    ...(control.mute ? { mute: control.mute } : {}),
    ...(control.statusKey ? { statusKey: control.statusKey } : {}),
  };
}

/** Un bloque del mando: su título y sus controles. */
export interface Chunk {
  title: string;
  controls: DeviceControl[];
}

/**
 * Los controles de un equipo, repartidos en bloques parejos. En una matriz, cada salida es un bloque con
 * su nombre. Lo demás va con el del equipo: los faders seguidos y antes que sus botones, que son las
 * escenas y los grupos.
 */
export function deviceChunks(device: DeviceView): Chunk[] {
  const title = deviceTitle(device.id);
  const every = controlsOf(device);
  const groups = new Map<string, DeviceControl[]>();
  for (const c of every) if (c.group) groups.set(c.group, [...(groups.get(c.group) ?? []), c]);
  // «Salida 1» a secas no dice de qué; con el nombre que se le ha puesto, sobra el de la matriz.
  const outputs = [...groups].map(([name, controls]) => ({ title: /^Salida \d+$/.test(name) ? `${title} · ${name}` : name, controls }));
  const all = every.filter((c) => !c.group);
  if (all.length === 0 && outputs.length > 0) return outputs;
  // En una cámara, con la cruceta va lo que quepa debajo: los presets, que son lo que más se usa.
  const pad = padOf(all);
  const rest = all.filter((c) => !pad.includes(c));
  let room = pad.length > 0 ? 9 : 0;
  const beside = rest.filter((c) => (room -= c.kind === "slider" ? 2 : 1) >= 0);
  const chunks = split(rest.filter((c) => !beside.includes(c)));
  if (pad.length > 0) chunks.unshift([...pad, ...beside]);
  const own = chunks.filter((c) => c.length > 0).map((controls, i) => ({ title: `${title}${i > 0 ? ` · ${i + 1}` : ""}`, controls }));
  return [...outputs, ...own];
}

function split(all: DeviceControl[]): DeviceControl[][] {
  const strips = all.filter((c) => c.mute);
  const rest = all.filter((c) => !c.mute);
  const parts = (list: DeviceControl[]) => {
    const n = Math.ceil(list.length / MAX_PER_BLOCK);
    const size = Math.ceil(list.length / Math.max(1, n));
    return Array.from({ length: n }, (_, i) => list.slice(i * size, (i + 1) * size));
  };
  return all.length <= MAX_PER_BLOCK ? [[...strips, ...rest]] : [...parts(strips), ...parts(rest)];
}

/** Un bloque: el nombre del equipo, sus botones de dos en dos y sus niveles, desde `(0, 0)`. */
export function deviceBlock(entry: RoomDevice, width: number, controls = controlsOf(entry.device), title = deviceTitle(entry.device.id)): { widgets: Widget[]; height: number } {
  const pad = padOf(controls);
  const halves = controls.filter((c) => !pad.includes(c)).filter((c) => c.kind === "button" || c.mute);
  const sliders = controls.filter((c) => c.kind === "slider" && !c.mute);
  // Con muchos se estrechan para que quepan en el lienzo; en la tablet se vuelven a repartir.
  const rows = Math.ceil(halves.length / 2);
  const saves = halves.some((c) => c.hold);
  const above = TITLE_H + INNER + (pad.length > 0 ? PAD_H + INNER : 0) + (saves ? NOTE_H + INNER : 0);
  const room = DEFAULT_CANVAS.h - TOP - MARGIN - above - sliders.length * (SLIDER_H + INNER);
  const buttonH = Math.min(BUTTON_H, Math.floor(room / Math.max(1, rows)) - INNER);
  const half = Math.floor((width - INNER) / 2);

  const icon = titleIcon(title, entry.device.driver);
  const widgets: Widget[] = [
    {
      id: newId(), kind: "label", text: title, ...(icon ? { icon } : {}), x: 0, y: 0, w: width, h: TITLE_H,
      style: { fontSize: 22, fontWeight: "bold", align: "left" },
    },
  ];
  padBoxes(pad.map((c) => c.command), { x: 0, y: TITLE_H + INNER, w: width, h: PAD_H }, INNER).forEach((box, i) => widgets.push(controlWidget(entry, pad[i]!, box)));
  if (saves) {
    widgets.push({
      id: newId(), kind: "label", text: "Presets: toca para ir, mantén 2 s para guardar", x: 0, y: above - NOTE_H - INNER, w: width, h: NOTE_H,
      style: { fontSize: 14, color: "#98a2b0", align: "left" },
    });
  }
  let y = above;
  halves.forEach((control, i) => {
    const alone = i % 2 === 0 && i === halves.length - 1;
    widgets.push(controlWidget(entry, control, { x: i % 2 === 0 ? 0 : half + INNER, y, w: alone ? width : half, h: buttonH }));
    if (i % 2 === 1 || alone) y += buttonH + INNER;
  });
  for (const control of sliders) {
    widgets.push(controlWidget(entry, control, { x: 0, y, w: width, h: SLIDER_H }));
    y += SLIDER_H + INNER;
  }
  return { widgets, height: y - INNER };
}

/**
 * Un mando ya hecho con los equipos de la sala: cada uno en su bloque, y arriba «Encender todo» y
 * «Apagar todo» si hay más de uno que se encienda. Lo que no cabe va a otra página. Es un punto de
 * partida: se mueve, se cambia y se borra como lo demás.
 */
export function generateLayout(name: string, devices: RoomDevice[]): Layout {
  // Las macros, lo primero: es lo que más se usa.
  const usable = devices.filter((d) => controlsOf(d.device).length > 0).sort((a, b) => Number(b.device.id === MACROS) - Number(a.device.id === MACROS));
  const blocks = usable.flatMap((entry) => deviceChunks(entry.device).map((chunk) => ({ entry, ...chunk })));
  const columns = Math.max(1, Math.min(3, blocks.length));
  const width = Math.min(560, Math.floor((DEFAULT_CANVAS.w - 2 * MARGIN - (columns - 1) * GAP) / columns));
  const left = Math.floor((DEFAULT_CANVAS.w - columns * width - (columns - 1) * GAP) / 2);

  const pages: Page[] = [];
  let heights: number[] = [];
  const addPage = () => {
    pages.push({ id: newId(), title: pages.length === 0 ? "Principal" : `Página ${pages.length + 1}`, columns: 6, canvas: DEFAULT_CANVAS, widgets: [] });
    heights = Array.from({ length: columns }, () => TOP);
  };
  addPage();

  const all = [allOf(usable, "on"), allOf(usable, "off")].filter((m) => m !== null);
  const macroW = 200;
  const titleW = DEFAULT_CANVAS.w - 2 * left - all.length * (macroW + INNER);
  pages[0]!.widgets.push({
    id: newId(), kind: "label", text: name, x: left, y: 28, w: titleW, h: BUTTON_H, style: { fontSize: 34, fontWeight: "bold", align: "left" },
  });
  all.forEach((macro, i) =>
    pages[0]!.widgets.push({ ...macro, x: DEFAULT_CANVAS.w - left - (all.length - i) * macroW - (all.length - 1 - i) * INNER, y: 28, w: macroW, h: BUTTON_H }),
  );

  for (const { entry, controls, title } of blocks) {
    const { widgets, height } = deviceBlock(entry, width, controls, title);
    let column = heights.indexOf(Math.min(...heights));
    if (heights[column]! + height > DEFAULT_CANVAS.h - MARGIN && pages.at(-1)!.widgets.some((w) => w.kind !== "label" && w.kind !== "macro")) {
      addPage();
      // Sin el título del mando, las páginas siguientes empiezan arriba.
      heights = heights.map(() => MARGIN);
      column = 0;
    }
    const x = left + column * (width + GAP);
    const y = heights[column]!;
    pages.at(-1)!.widgets.push(...widgets.map((w) => ({ ...w, x: w.x + x, y: w.y + y })));
    heights[column] = y + height + GAP;
  }
  return { schemaVersion: LAYOUT_SCHEMA_VERSION, name, pages };
}

/** La orden de encender o apagar de un equipo. */
export const powerCommand = (device: DeviceView, to: "on" | "off") => (device.id === MACROS ? undefined : [`power_${to}`, to].find((n) => device.commands.includes(n)));

export function allOf(devices: RoomDevice[], to: "on" | "off"): Omit<Extract<Widget, { kind: "macro" }>, "x" | "y" | "w" | "h"> | null {
  const steps: MacroStep[] = devices.flatMap(({ serverId, device }) => {
    const command = powerCommand(device, to);
    return command ? [{ ref: { serverId, deviceId: device.id }, command }] : [];
  });
  if (steps.length < 2) return null;
  const base = { id: newId(), kind: "macro" as const, icon: "power", steps };
  return to === "on" ? { ...base, label: "Encender todo" } : { ...base, label: "Apagar todo", confirm: "¿Apagar todos los equipos de la sala?" };
}
