import { LAYOUT_SCHEMA_VERSION, MATRIX_MAX, type DeviceControl, type DeviceView, crossCommand, crossesOf, type Layout, type MacroStep, type MatrixWidget, type Page, type Widget } from "@jaso-panel/shared";
import { buttonIcon, titleIcon } from "../icons/auto.js";
import { MACROS } from "../macros.js";
import { padBoxes, padOf } from "../pad.js";
import { MATRIX_GAP, MATRIX_MID, matrixHeight, matrixSizes } from "../runtime/matrix.js";
import { STRIP_MAX_W, STRIP_MIN, STRIP_W } from "../runtime/adapt.js";
import { DRAWN_NOTE_GAP, DRAWN_NOTE_H, isPreset } from "../runtime/notes.js";
import { DEFAULT_CANVAS, newId } from "./canvas.js";
import { tr } from "../idioma.js";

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
    ...(control.hold ? { hold: { message: tr(`${control.label} guardado`, `${control.label} saved`), action: action(control.hold) } } : {}),
  };
  if (control.kind === "button") return { ...base, kind: "button", ...gestures, ...(isPreset(control) ? { preset: true } : {}), ...(icon ? { icon } : {}), ...(control.statusKey ? { statusKey: control.statusKey } : {}) };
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

const CROSS = /^(out\d+)_(in\d+)$/;
export const isCross = (c: { command: string }) => CROSS.test(c.command);
/** Tapar la imagen de una salida, y volver a enseñarla. */
const COVER = /^(blank\d+)_(on|off)$/;
export const isCover = (c: { command: string }) => COVER.test(c.command);

/** Las entradas y las salidas de unos controles, y las que se pueden tapar, si entre todos hacen una matriz entera. Con una sola salida bastan sus botones. */
export type MatrixParts = Pick<MatrixWidget, "inputs" | "outputs" | "covers">;
export function matrixOf(controls: DeviceControl[]): MatrixParts | null {
  const inputs = new Map<string, string>();
  const outputs = new Map<string, string>();
  const covers = new Map<string, string>();
  const commands = new Set(controls.map((c) => c.command));
  for (const c of controls) {
    const [, cover] = COVER.exec(c.command) ?? [];
    if (cover && c.group && commands.has(`${cover}_on`) && commands.has(`${cover}_off`)) covers.set(cover, c.group);
    const [, output, input] = CROSS.exec(c.command) ?? [];
    if (!output || !input || !c.group) continue;
    inputs.set(input, c.label);
    outputs.set(output, c.group);
  }
  const whole = [...outputs.keys()].every((o) => [...inputs.keys()].every((i) => commands.has(crossCommand(o, i))));
  if (!whole || inputs.size < 2 || outputs.size < 2 || Math.max(inputs.size, outputs.size) > MATRIX_MAX) return null;
  const list = (points: Map<string, string>) =>
    [...points].map(([key, label]) => ({ key, label })).sort((a, b) => Number(a.key.replace(/\D/g, "")) - Number(b.key.replace(/\D/g, "")));
  return { inputs: list(inputs), outputs: list(outputs), ...(covers.size > 0 ? { covers: list(covers) } : {}) };
}

/** Los controles que van dentro de la matriz. Ninguno, si no la hay entera. */
export function matrixControls(controls: DeviceControl[]): DeviceControl[] {
  const matrix = matrixOf(controls);
  if (!matrix) return [];
  const inside = new Set(crossesOf(matrix).map((c) => c.command));
  return controls.filter((c) => inside.has(c.command));
}

/** Un bloque del mando: su título y sus controles. */
export interface Chunk {
  title: string;
  controls: DeviceControl[];
}

/**
 * Los controles de un equipo, repartidos en bloques parejos. Una matriz entera es uno; si le faltan cruces,
 * o solo tiene una salida, cada salida es un bloque de botones con su nombre. Lo demás va con el del equipo: los faders seguidos y antes que sus botones, que son las
 * escenas y los grupos.
 */
export function deviceChunks(device: DeviceView): Chunk[] {
  const title = deviceTitle(device.id);
  const crosses = matrixControls(controlsOf(device));
  if (crosses.length > 0) {
    const others = controlsOf(device).filter((c) => !crosses.includes(c));
    const more = others.length > 0 ? deviceChunks({ ...device, controls: others }) : [];
    return [{ title, controls: crosses }, ...more.map((c) => (c.title === title ? { ...c, title: tr(`${title} · más`, `${title} · more`) } : c))];
  }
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

const STRIP_H = 260;
/** Más bajo, a un fader de pie no le queda recorrido. */
const STRIP_MIN_H = 180;
/** Lo que se pueden estrechar en el lienzo para no ocupar otra columna: cuatro caben en una. */
const STRIP_TIGHT = 85;
/** Los que caben de pie a lo ancho del lienzo. */
const STRIPS_PER_ROW = Math.floor((DEFAULT_CANVAS.w - 2 * MARGIN + INNER) / (STRIP_W + INNER));

/** Cuántos faders de pie por fila, parejas: 7 y 6, no 11 y 2. 0 = son pocos y van tumbados. */
function stripsPerRow(controls: DeviceControl[]): number {
  const n = controls.filter((c) => c.mute).length;
  return n < STRIP_MIN ? 0 : Math.ceil(n / Math.ceil(n / STRIPS_PER_ROW));
}

/** El lado de un botón de una matriz en el lienzo, y el alto que se le da. */
const MATRIX_CELL = 112;
const MATRIX_H = 590;

/** El ancho que pide un bloque: una mesa, el de sus faders de pie, y una matriz, el de sus entradas y sus salidas al lado. */
export const blockWidth = (controls: DeviceControl[], width: number) => {
  const matrix = matrixOf(controls);
  if (!matrix) return stripsWidth(controls, width);
  const cols = (n: number) => Math.ceil(n / Math.min(4, Math.ceil(Math.sqrt(n))));
  const sizes = matrixSizes(matrix);
  const all = sizes.reduce((n, size) => n + cols(size), 0);
  return Math.max(width, Math.min(DEFAULT_CANVAS.w - 2 * MARGIN, all * (MATRIX_CELL + MATRIX_GAP) - sizes.length * MATRIX_GAP + (sizes.length - 1) * MATRIX_MID));
};
const stripsWidth = (controls: DeviceControl[], width: number) => Math.max(width, stripsPerRow(controls) * (STRIP_TIGHT + INNER) - INNER);

/** Un bloque: el nombre del equipo, sus faders de pie, sus botones de dos en dos y sus niveles, desde `(0, 0)`. */
export function deviceBlock(entry: RoomDevice, width: number, controls = controlsOf(entry.device), title = deviceTitle(entry.device.id)): { widgets: Widget[]; height: number } {
  const matrix = matrixOf(controls);
  if (matrix) {
    const icon = titleIcon(title, entry.device.driver);
    const h = matrixHeight(width, MATRIX_H, matrixSizes(matrix));
    return {
      widgets: [
        { id: newId(), kind: "label", text: title, ...(icon ? { icon } : {}), x: 0, y: 0, w: width, h: TITLE_H, style: { fontSize: 22, fontWeight: "bold", align: "left" } },
        { id: newId(), kind: "matrix", ref: { serverId: entry.serverId, deviceId: entry.device.id }, ...matrix, x: 0, y: TITLE_H + INNER, w: width, h },
      ],
      height: TITLE_H + INNER + h,
    };
  }
  const pad = padOf(controls);
  const small = controls.filter((c) => !pad.includes(c)).filter((c) => c.kind === "button" || c.mute);
  const sliders = controls.filter((c) => c.kind === "slider" && !c.mute);
  // Con muchos se estrechan para que quepan en el lienzo; en la tablet se vuelven a repartir.
  // Debajo del último preset va cómo se usan, y lo demás empieza fila.
  const presets = small.findLastIndex((c) => !c.mute && isPreset(c)) + 1;
  const noteH = presets > 0 ? DRAWN_NOTE_H + 2 * DRAWN_NOTE_GAP : 0;
  const above = TITLE_H + INNER + (pad.length > 0 ? PAD_H + INNER : 0);
  const room = DEFAULT_CANVAS.h - TOP - MARGIN - above - noteH - sliders.length * (SLIDER_H + INNER);
  // Los faders, de pie como en la mesa y como los pone la tablet, si queda alto para ellos.
  const perRow = stripsPerRow(controls);
  const standing = perRow > 0 ? small.filter((c) => c.mute) : [];
  const stripRows = Math.ceil(standing.length / Math.max(1, perRow));
  // Debajo de una mesa, que es ancha, los botones van en más columnas.
  const wideCols = Math.max(2, Math.floor((width + INNER) / (180 + INNER)));
  const rowsOf = (list: DeviceControl[], n: number) => {
    const first = presets > 0 ? list.indexOf(small[presets - 1]!) + 1 : 0;
    return Math.ceil(first / n) + Math.ceil((list.length - first) / n);
  };
  const under = rowsOf(small.filter((c) => !standing.includes(c)), wideCols) * (BUTTON_H + INNER);
  const stripH = Math.min(STRIP_H, Math.floor((room - under) / Math.max(1, stripRows)) - INNER);
  const stand = standing.length > 0 && stripH >= STRIP_MIN_H && width >= blockWidth(controls, 0);
  const halves = stand ? small.filter((c) => !c.mute) : small;
  const cols = stand ? wideCols : 2;
  const buttonH = stand ? BUTTON_H : Math.min(BUTTON_H, Math.floor(room / Math.max(1, rowsOf(halves, 2))) - INNER);
  const half = Math.floor((width - (cols - 1) * INNER) / cols);

  const icon = titleIcon(title, entry.device.driver);
  const widgets: Widget[] = [
    {
      id: newId(), kind: "label", text: title, ...(icon ? { icon } : {}), x: 0, y: 0, w: width, h: TITLE_H,
      style: { fontSize: 22, fontWeight: "bold", align: "left" },
    },
  ];
  padBoxes(pad.map((c) => c.command), { x: 0, y: TITLE_H + INNER, w: width, h: PAD_H }, INNER).forEach((box, i) => widgets.push(controlWidget(entry, pad[i]!, box)));
  let y = above;
  if (stand) {
    const w = Math.min(STRIP_MAX_W, Math.floor((width - (perRow - 1) * INNER) / perRow));
    standing.forEach((control, i) => {
      widgets.push(controlWidget(entry, control, { x: (i % perRow) * (w + INNER), y: y + Math.floor(i / perRow) * (stripH + INNER), w, h: stripH }));
    });
    y += stripRows * (stripH + INNER);
  }
  let col = 0;
  halves.forEach((control, i) => {
    const noted = presets > 0 && control === small[presets - 1];
    const last = i === halves.length - 1 || noted;
    const alone = cols === 2 && col === 0 && last;
    widgets.push(controlWidget(entry, control, { x: col * (half + INNER), y, w: alone ? width : half, h: buttonH }));
    col = last ? 0 : (col + 1) % cols;
    if (col === 0) y += buttonH + (noted ? noteH : INNER);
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
  // Una mesa pide más de una columna: el lienzo se reparte en tres aunque esté sola.
  const columns = blocks.some((b) => blockWidth(b.controls, 0) > 560) ? 3 : Math.max(1, Math.min(3, blocks.length));
  const width = Math.min(560, Math.floor((DEFAULT_CANVAS.w - 2 * MARGIN - (columns - 1) * GAP) / columns));
  const left = Math.floor((DEFAULT_CANVAS.w - columns * width - (columns - 1) * GAP) / 2);

  const pages: Page[] = [];
  let heights: number[] = [];
  const addPage = () => {
    pages.push({ id: newId(), title: pages.length === 0 ? tr("Principal", "Main") : tr(`Página ${pages.length + 1}`, `Page ${pages.length + 1}`), columns: 6, canvas: DEFAULT_CANVAS, widgets: [] });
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
    const span = Math.min(columns, Math.ceil((blockWidth(controls, width) + GAP) / (width + GAP)));
    const { widgets, height } = deviceBlock(entry, span * (width + GAP) - GAP, controls, title);
    // Donde antes acabe lo que ya hay en las columnas que ocupa.
    const tops = Array.from({ length: columns - span + 1 }, (_, c) => Math.max(...heights.slice(c, c + span)));
    let column = tops.indexOf(Math.min(...tops));
    if (tops[column]! + height > DEFAULT_CANVAS.h - MARGIN && pages.at(-1)!.widgets.some((w) => w.kind !== "label" && w.kind !== "macro")) {
      addPage();
      // Sin el título del mando, las páginas siguientes empiezan arriba.
      heights = heights.map(() => MARGIN);
      column = 0;
    }
    const x = left + column * (width + GAP);
    const y = Math.max(...heights.slice(column, column + span));
    pages.at(-1)!.widgets.push(...widgets.map((w) => ({ ...w, x: w.x + x, y: w.y + y })));
    heights.fill(y + height + GAP, column, column + span);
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
  return to === "on" ? { ...base, label: tr("Encender todo", "All on") } : { ...base, label: tr("Apagar todo", "All off"), confirm: tr("¿Apagar todos los equipos de la sala?", "Turn off every device in the room?") };
}
