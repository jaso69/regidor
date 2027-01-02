import { HOLD_MS_SAVE, actionOf, crossCommand, crossesOf, gestureActionsOf, refKey, refsOfWidget, type DeviceControl, type DeviceRef, type Layout, type MacroStep, type MatrixWidget, type Page, type Widget } from "@jaso-panel/shared";
import { MACROS } from "../macros.js";
import { anyOverlap, blocksOf, isStanding, isText } from "../runtime/adapt.js";
import { buttonIcon } from "../icons/auto.js";
import { DEFAULT_CANVAS, newId } from "./canvas.js";
import { BUTTON_H, GAP, INNER, MARGIN, SLIDER_H, allOf, blockWidth, controlWidget, controlsOf, deviceBlock, deviceChunks, isCover, isCross, matrixControls, matrixOf, powerCommand, type MatrixParts, type RoomDevice } from "./generate.js";
import { tr } from "../idioma.js";

/** Cambios en un mando ya hecho. Todo son funciones puras: reciben un mando y devuelven otro. */

/** Lo que ocupa de ancho un equipo añadido: lo mismo que en un mando de tres columnas. */
const BLOCK_W = 378;
/** Hasta dónde crece el lienzo de una página antes de pasar a otra. */
const MAX_H = 1100;

/** Dónde ha quedado lo que se ha añadido. */
export interface Edited {
  layout: Layout;
  pageIndex: number;
}

const refOf = (entry: RoomDevice): DeviceRef => ({ serverId: entry.serverId, deviceId: entry.device.id });
const isOf = (w: Widget, ref: DeviceRef) => w.kind !== "macro" && refsOfWidget(w).some((r) => refKey(r) === refKey(ref));

/** Lo que hace un elemento al tocarlo, mantenerlo o soltarlo. */
function usesOf(w: Widget): { ref: DeviceRef; command?: string }[] {
  const main = w.kind === "button" || w.kind === "slider" ? [{ ref: w.ref, command: w.command }] : w.kind === "status" ? [{ ref: w.ref }] : [];
  if (w.kind === "matrix") return crossesOf(w).map(({ command }) => ({ ref: w.ref, command }));
  const action = actionOf(w);
  return [...main, ...(action ? [action] : [])];
}

/** Si el equipo ya tiene algo en el mando. Estar solo en «Encender todo» no cuenta. */
export function isPresent(layout: Layout, entry: RoomDevice): boolean {
  return layout.pages.some((p) => p.widgets.some((w) => isOf(w, refOf(entry))));
}

/** Las opciones del equipo que no están en ninguna página. */
export function missingControls(layout: Layout, entry: RoomDevice): DeviceControl[] {
  const key = refKey(refOf(entry));
  const used = new Set(layout.pages.flatMap((p) => p.widgets.flatMap(usesOf)).filter((u) => refKey(u.ref) === key).map((u) => u.command));
  return controlsOf(entry.device).filter((c) => !used.has(c.command));
}

/** Los elementos del equipo que se llaman de otra manera que ahora en el equipo. */
export function renamedWidgets(layout: Layout, entry: RoomDevice): Set<string> {
  const labels = new Map(controlsOf(entry.device).map((c) => [c.command, c.label]));
  const out = new Set<string>();
  const names = matrixOf(controlsOf(entry.device));
  for (const w of layout.pages.flatMap((p) => p.widgets)) {
    if (w.kind === "matrix" && names && isOf(w, refOf(entry)) && withNames(w, names) !== w) out.add(w.id);
    if ((w.kind === "button" || w.kind === "slider") && isOf(w, refOf(entry)) && labels.has(w.command) && labels.get(w.command) !== w.label) out.add(w.id);
  }
  return out;
}

/** La matriz con los nombres que tienen ahora sus entradas y sus salidas. La misma, si ya los lleva. */
function withNames(w: MatrixWidget, names: MatrixParts): MatrixWidget {
  const fix = (points: MatrixWidget["inputs"], now: MatrixWidget["inputs"]) =>
    points.map((p) => {
      const label = now.find((n) => n.key === p.key)?.label;
      return label === undefined || label === p.label ? p : { ...p, label };
    });
  const inputs = fix(w.inputs, names.inputs);
  const outputs = fix(w.outputs, names.outputs);
  const covers = w.covers && fix(w.covers, names.covers ?? []);
  const same = [...inputs, ...outputs, ...(covers ?? [])].every((p, i) => p === [...w.inputs, ...w.outputs, ...(w.covers ?? [])][i]);
  return same ? w : { ...w, inputs, outputs, ...(covers ? { covers } : {}) };
}

export function applyNames(layout: Layout, entry: RoomDevice): Layout {
  const renamed = renamedWidgets(layout, entry);
  const controls = new Map(controlsOf(entry.device).map((c) => [c.command, c]));
  const names = matrixOf(controlsOf(entry.device));
  return eachWidget(layout, (w) => {
    if (w.kind === "matrix" && names && isOf(w, refOf(entry))) return withNames(w, names);
    if (!renamed.has(w.id) || (w.kind !== "button" && w.kind !== "slider")) return w;
    const { label } = controls.get(w.command)!;
    if (w.kind === "button" && w.hold?.message) return { ...w, label, hold: { ...w.hold, message: tr(`${label} guardado`, `${label} saved`) } };
    return { ...w, label };
  });
}

const eachWidget = (layout: Layout, fn: (w: Widget) => Widget): Layout => ({
  ...layout,
  pages: layout.pages.map((p) => ({ ...p, widgets: p.widgets.map(fn) })),
});

/** Cambia el nombre, y con él el rótulo que lo lleva, si no se le ha puesto otro texto. */
export const renameLayout = (layout: Layout, name: string): Layout => ({
  ...eachWidget(layout, (w) => (w.kind === "label" && w.text === layout.name && refsOfWidget(w).length === 0 ? { ...w, text: name } : w)),
  name,
});

// ---------- añadir ----------

/** El equipo entero, en su bloque o en los que hagan falta, y dentro de «Encender todo» y «Apagar todo» si los hay. */
export function addDevice(layout: Layout, pageIndex: number, entry: RoomDevice): Edited {
  return placeChunks(withPower(layout, entry), pageIndex, entry, controlsOf(entry.device));
}

/** Unas opciones de un equipo: cada una junto a las que ya tiene; si no hay dónde, en un bloque nuevo. Con `here`, sin irse a otra página a buscarlas. */
export function addControls(layout: Layout, pageIndex: number, entry: RoomDevice, controls: DeviceControl[], here = false): Edited {
  let out: Edited | undefined;
  let current = layout;
  const rest: DeviceControl[] = [];
  const whole = matrixOf(controlsOf(entry.device));
  const inside = new Set(matrixControls(controlsOf(entry.device)).map((c) => c.command));
  const crosses = controls.filter((c) => inside.has(c.command));
  const mine = layout.pages.findIndex((p) => p.widgets.some((w) => w.kind === "matrix" && isOf(w, refOf(entry))));
  if (whole && mine >= 0 && crosses.some((c) => missingControls(layout, entry).some((m) => m.command === c.command))) {
    // Una entrada o una salida nueva: entra en la matriz que ya hay. Con las de tapar pide más sitio, y se vuelve a colocar.
    const old = layout.pages[mine]!.widgets.find((w): w is MatrixWidget => w.kind === "matrix" && isOf(w, refOf(entry)))!;
    if (whole.covers && !old.covers) return addControls(...again(toMatrix(layout, entry)), entry, controls.filter((c) => !inside.has(c.command)), here);
    current = eachWidget(layout, (w) => (w.kind === "matrix" && isOf(w, refOf(entry)) ? { ...w, ...whole } : w));
    out = { layout: current, pageIndex: mine };
    controls = controls.filter((c) => !inside.has(c.command));
  } else if (whole && mine < 0 && crosses.filter(isCross).length > 1 && !hasLooseCrosses(layout, entry)) {
    // Varios cruces de golpe son la matriz. Uno solo es un botón, para tenerlo a mano.
    out = placeChunks(layout, pageIndex, entry, matrixControls(controlsOf(entry.device)));
    current = out.layout;
    controls = controls.filter((c) => !inside.has(c.command));
  }
  for (const control of controls) {
    const next = insertControl(current, pageIndex, entry, control, here);
    if (next) {
      current = next.layout;
      out ??= next;
    } else rest.push(control);
  }
  if (rest.length === 0) return { layout: current, pageIndex: out?.pageIndex ?? pageIndex };
  const placed = placeChunks(current, pageIndex, entry, rest);
  return { layout: placed.layout, pageIndex: out?.pageIndex ?? placed.pageIndex };
}

const again = ({ layout, pageIndex }: Edited): [Layout, number] => [layout, pageIndex];

const looseCrosses = (layout: Layout, entry: RoomDevice) =>
  layout.pages.flatMap((p) => p.widgets).filter((w) => w.kind === "button" && (isCross(w) || isCover(w)) && isOf(w, refOf(entry)));

/** La matriz está puesta como antes, con un botón por cruce. Unos pocos sueltos pueden ser a propósito. */
export function hasLooseCrosses(layout: Layout, entry: RoomDevice): boolean {
  const whole = matrixOf(controlsOf(entry.device));
  if (!whole) return false;
  const loose = looseCrosses(layout, entry);
  return loose.filter((w) => w.kind === "button" && isCross(w)).length >= 2 * whole.inputs.length || hasLooseCovers(layout, entry);
}

/** Tapar las salidas está en botones sueltos, al lado de la matriz. Los de una sola salida pueden ser a propósito. */
export function hasLooseCovers(layout: Layout, entry: RoomDevice): boolean {
  const covers = matrixOf(controlsOf(entry.device))?.covers?.length ?? 0;
  return covers > 0 && looseCrosses(layout, entry).filter((w) => w.kind === "button" && isCover(w)).length >= Math.min(4, 2 * covers);
}

/** Cambia los botones sueltos de los cruces y de tapar, y la matriz que hubiera, por la matriz entera. Las páginas que se vacían, sobran. */
export function toMatrix(layout: Layout, entry: RoomDevice): Edited {
  const old = layout.pages.flatMap((p) => p.widgets).filter((w) => w.kind === "matrix" && isOf(w, refOf(entry)));
  const loose = new Set([...old, ...looseCrosses(layout, entry)].map((w) => w.id));
  const from = Math.max(0, layout.pages.findIndex((p) => p.widgets.some((w) => (old[0] ? w === old[0] : loose.has(w.id)))));
  // El título que se le haya puesto a la matriz se queda.
  const title = old[0] && blocksOf(layout.pages[from]!.widgets).find((b) => b.widgets.includes(old[0]!))?.title;
  const used = new Set(layout.pages.filter((p) => p.widgets.length > 0).map((p) => p.id));
  // Solo los botones: una macro o una etiqueta que use un cruce se queda.
  const pages = layout.pages.map((page) => {
    const kept = page.widgets.filter((w) => !loose.has(w.id));
    const orphans = new Set(
      blocksOf(page.widgets).filter((b) => b.widgets.some((w) => loose.has(w.id)) && b.widgets.every((w) => loose.has(w.id) || isText(w))).flatMap((b) => b.widgets.map((w) => w.id)),
    );
    return { ...page, widgets: kept.filter((w) => !orphans.has(w.id)) };
  });
  const placed = placeChunks({ ...layout, pages }, from, entry, matrixControls(controlsOf(entry.device)), title && "text" in title ? title.text : undefined);
  const target = placed.layout.pages[placed.pageIndex]!.id;
  const left = placed.layout.pages.filter((p) => p.id === target || p.widgets.length > 0 || !used.has(p.id));
  return { layout: { ...placed.layout, pages: left }, pageIndex: left.findIndex((p) => p.id === target) };
}

function placeChunks(layout: Layout, pageIndex: number, entry: RoomDevice, controls: DeviceControl[], title?: string): Edited {
  let out: Edited = { layout, pageIndex };
  let first: number | undefined;
  for (const chunk of deviceChunks({ ...entry.device, controls })) {
    out = placeWidgets(out.layout, out.pageIndex, deviceBlock(entry, blockWidth(chunk.controls, BLOCK_W), chunk.controls, title ?? chunk.title).widgets);
    first ??= out.pageIndex;
  }
  return { ...out, pageIndex: first ?? pageIndex };
}

/** Pone unos elementos, dibujados desde `(0, 0)`, donde haya hueco: en esta página, o en una nueva al final. */
export function placeWidgets(layout: Layout, pageIndex: number, widgets: Widget[]): Edited {
  const w = Math.max(...widgets.map((x) => x.x + x.w));
  const h = Math.max(...widgets.map((x) => x.y + x.h));
  const put = (index: number, page: Page, at: { x: number; y: number }): Edited => ({
    layout: { ...layout, pages: Object.assign([...layout.pages], { [index]: { ...page, widgets: [...page.widgets, ...widgets.map((x) => ({ ...x, x: x.x + at.x, y: x.y + at.y }))] } }) },
    pageIndex: index,
  });
  // Un equipo empieza a la altura de los demás, no en la cabecera: la tablet lo pondría el primero.
  const isDevice = widgets.some((x) => x.kind !== "macro" && refsOfWidget(x).length > 0);
  const fromOf = (page: Page) => {
    const tops = isDevice ? blocksOf(page.widgets).filter((b) => b.refs.some((ref) => ref.deviceId !== MACROS)).map((b) => Math.min(...b.widgets.map((x) => x.y))) : [];
    return tops.length > 0 ? Math.min(...tops) : 0;
  };
  // La página de una tanda anterior que se quedó a medias está al final.
  for (const index of new Set([pageIndex, layout.pages.length - 1])) {
    const page = layout.pages[index]!;
    if (!page.canvas) continue;
    const at = freeSpot(page, w, h, fromOf(page));
    if (at) return put(index, page, at);
    // La tablet recoloca lo dibujado: un lienzo mayor no hace los botones más pequeños.
    if (isDrawnAsIs(page) || page.canvas.h >= MAX_H) continue;
    const bigger = { ...page, canvas: { w: Math.max(page.canvas.w, Math.round(MAX_H * 1.6)), h: MAX_H } };
    const there = freeSpot(bigger, w, h, fromOf(page));
    if (there) return put(index, { ...page, canvas: fitCanvas(page.canvas, there.x + w + MARGIN, there.y + h + MARGIN) }, there);
  }
  const page: Page = { id: newId(), title: tr(`Página ${layout.pages.length + 1}`, `Page ${layout.pages.length + 1}`), columns: 6, canvas: fitCanvas(DEFAULT_CANVAS, w + 2 * MARGIN, h + 2 * MARGIN), widgets: [] };
  return put(layout.pages.length, page, { x: MARGIN, y: MARGIN });
}

/** La página se enseña como está dibujada, y no recolocada: ahí el tamaño del lienzo sí cuenta. */
export const isDrawnAsIs = (page: Page) => page.fixed === true || anyOverlap(page.widgets);

const fitCanvas = (canvas: { w: number; h: number }, w: number, h: number) =>
  w <= canvas.w && h <= canvas.h ? canvas : { w: Math.max(canvas.w, w, Math.round(h * 1.6)), h: Math.max(canvas.h, h, Math.round(w / 1.6)) };

/** El primer hueco, de arriba abajo, sin arrimarse a lo que ya hay: lo que está cerca, la tablet lo junta. */
function freeSpot(page: Page, w: number, h: number, from: number): { x: number; y: number } | undefined {
  const { canvas, widgets } = page;
  const xs = [MARGIN, canvas!.w - MARGIN - w, ...widgets.flatMap((o) => [o.x, o.x + o.w + GAP])].filter((x) => x >= 0 && x + w <= canvas!.w - Math.min(MARGIN, 8));
  const ys = [MARGIN, ...widgets.flatMap((o) => [o.y, o.y + o.h + GAP])].filter((y) => y >= from && y + h <= canvas!.h - Math.min(MARGIN, 8));
  const sorted = (list: number[]) => [...new Set(list)].sort((a, b) => a - b);
  for (const y of sorted(ys)) {
    for (const x of sorted(xs)) {
      if (!widgets.some((o) => x < o.x + o.w + GAP && o.x < x + w + GAP && y < o.y + o.h + GAP && o.y < y + h + GAP)) return { x, y };
    }
  }
  return undefined;
}

/** Una opción, detrás de la que la precede en el equipo. `null` = no hay ninguna suya al lado, o no cabe. */
function insertControl(layout: Layout, pageIndex: number, entry: RoomDevice, control: DeviceControl, here: boolean): Edited | null {
  // Las de una salida de la matriz, con esa salida.
  const siblings = controlsOf(entry.device).filter((c) => c.group === control.group);
  const at = siblings.findIndex((c) => c.command === control.command);
  const order = [...siblings.slice(0, at).reverse(), ...siblings.slice(at + 1)];
  for (const index of new Set([pageIndex, ...(here ? [] : layout.pages.keys())])) {
    const page = layout.pages[index]!;
    if (!page.canvas) continue;
    for (const c of order) {
      const neighbor = page.widgets.find((w) => (w.kind === "button" || w.kind === "slider") && isOf(w, refOf(entry)) && w.command === c.command);
      if (!neighbor) continue;
      const next = insertAfter(page, entry, control, neighbor);
      return next && { layout: { ...layout, pages: layout.pages.map((p, i) => (i === index ? next : p)) }, pageIndex: index };
    }
  }
  return null;
}

const isHalf = (c: { kind: string; mute?: unknown }) => c.kind === "button" || c.mute !== undefined;

function insertAfter(page: Page, entry: RoomDevice, control: DeviceControl, neighbor: Widget): Page | null {
  const block = blocksOf(page.widgets).find((b) => b.widgets.includes(neighbor))!.widgets;
  const left = Math.min(...block.map((w) => w.x));
  const width = Math.max(...block.map((w) => w.x + w.w)) - left;
  // Su fila: lo que está a la misma altura, y lo que está a la altura de eso (una cruceta es una sola).
  const row = [neighbor];
  for (const r of row) row.push(...block.filter((w) => !row.includes(w) && w.y < r.y + r.h && r.y < w.y + w.h));

  if (row.length === 1 && isHalf(control) && isHalf(neighbor as { kind: string }) && neighbor.w >= 240 && neighbor.w >= width - 2) {
    // Estaba solo en su fila: la comparten.
    const half = Math.floor((neighbor.w - INNER) / 2);
    const added = controlWidget(entry, control, { x: neighbor.x + half + INNER, y: neighbor.y, w: half, h: neighbor.h });
    return { ...page, widgets: page.widgets.flatMap((w) => (w === neighbor ? [{ ...w, w: half }, added] : [w])) };
  }

  // Un canal nuevo de una mesa va de pie, a continuación de los demás si queda sitio a la derecha.
  const stands = control.mute !== undefined && isStanding(neighbor);
  if (stands) {
    const x = Math.max(...row.map((w) => w.x + w.w)) + INNER;
    const box = { x, y: neighbor.y, w: neighbor.w, h: neighbor.h };
    const clear = page.widgets.every((o) => block.includes(o) || x >= o.x + o.w + GAP || o.x >= x + box.w + GAP || box.y >= o.y + o.h + GAP || o.y >= box.y + box.h + GAP);
    if (row.every(isStanding) && x + box.w <= page.canvas!.w - Math.min(MARGIN, 8) && clear && !block.some((o) => !row.includes(o) && o.x + o.w > x && o.y < box.y + box.h && box.y < o.y + o.h)) {
      // Detrás del suyo: los siguientes de la fila se corren un sitio.
      const step = neighbor.w + INNER;
      const later = row.filter((w) => w.x > neighbor.x);
      const added = controlWidget(entry, control, { ...box, x: neighbor.x + step });
      const widgets = page.widgets.flatMap((w) => (w === neighbor ? [w, added] : later.includes(w) ? [{ ...w, x: w.x + step }] : [w]));
      if (!anyOverlap(widgets)) return { ...page, widgets };
    }
  }

  const h = stands ? neighbor.h : isHalf(control) ? (isHalf(neighbor as { kind: string }) && !isStanding(neighbor) ? neighbor.h : BUTTON_H) : SLIDER_H;
  const y = Math.max(...row.map((w) => w.y + w.h)) + INNER;
  const added = controlWidget(entry, control, { x: left, y, w: stands ? neighbor.w : Math.max(width, 120), h });
  // Lo de debajo baja, y con ello lo que tenga debajo.
  const under = (o: Widget, box: { x: number; y: number; w: number; h: number }) => o.y + o.h / 2 > box.y && o.x < box.x + box.w && box.x < o.x + o.w;
  const pushed: Widget[] = page.widgets.filter((o) => !row.includes(o) && under(o, added));
  for (const p of pushed) pushed.push(...page.widgets.filter((o) => !row.includes(o) && !pushed.includes(o) && o.y >= p.y + p.h - 2 && under(o, p)));
  const widgets = page.widgets.flatMap((w) => {
    const moved = pushed.includes(w) ? { ...w, y: w.y + h + INNER } : w;
    return w === neighbor ? [moved, added] : [moved];
  });
  const bottom = Math.max(...widgets.map((w) => w.y + w.h));
  const free = !isDrawnAsIs(page);
  if (bottom > (free ? Math.max(MAX_H, page.canvas!.h) : page.canvas!.h)) return null;
  // Si estorba a algo que no estaba debajo, mejor en un bloque aparte.
  if (free && anyOverlap(widgets)) return null;
  return { ...page, canvas: fitCanvas(page.canvas!, 0, bottom), widgets };
}

/** Lo que hace ahora un elemento, si es una sola cosa: su equipo y su opción. */
export function controlOf(w: Widget, room: RoomDevice[]): { entry: RoomDevice; control: DeviceControl } | undefined {
  if (w.kind !== "button" && w.kind !== "slider") return undefined;
  const entry = room.find((e) => refKey(refOf(e)) === refKey(w.ref));
  const control = entry && controlsOf(entry.device).find((c) => c.command === w.command);
  return entry && control && { entry, control };
}

/** El mismo elemento, en su sitio, haciendo otra cosa. El nombre y el icono que se le hayan puesto a mano se quedan. */
export function changeControl(w: Widget, room: RoomDevice[], entry: RoomDevice, control: DeviceControl): Widget {
  if (w.kind !== "button" && w.kind !== "slider" && w.kind !== "macro") return w;
  const next = controlWidget(entry, control, { x: w.x, y: w.y, w: w.w, h: w.h });
  const before = w.kind === "macro" ? undefined : (controlOf(w, room)?.control.label ?? w.command);
  const label = w.label === before ? control.label : w.label;
  const same = { ...next, id: w.id, label, ...(w.z !== undefined ? { z: w.z } : {}) } as Widget;
  if (same.kind === "slider" && w.kind === "slider" && w.orientation) return { ...same, orientation: w.orientation };
  if (same.kind !== "button" || w.kind === "slider") return same;
  const auto = w.kind === "button" ? buttonIcon(w.label, w.command) : undefined;
  const icon = w.icon !== undefined && w.icon !== auto ? w.icon : (buttonIcon(label, control.command) ?? undefined);
  return { ...same, icon, ...(w.confirm ? { confirm: w.confirm } : {}), ...(same.hold ? { hold: { ...same.hold, message: tr(`${label} guardado`, `${label} saved`) } } : {}) };
}

/** Lo que puede grabar un botón al mantenerlo pulsado, esté activado o no. */
export const savesWith = (control: DeviceControl | undefined): string | undefined => control?.hold ?? control?.save;

/**
 * Activa o quita el grabar al mantener pulsado. En una cámara, dos segundos y ya. En lo demás se borra
 * el ajuste de la sala: cuatro segundos, y la tablet pregunta antes.
 */
export function toggleSave(w: Widget, control: DeviceControl, on: boolean): Widget {
  if (w.kind !== "button") return w;
  const { hold: _, ...rest } = w;
  const command = savesWith(control);
  if (!on || command === undefined) return rest;
  const action = { ref: w.ref, command };
  return { ...rest, hold: control.hold ? { message: tr(`${w.label} guardado`, `${w.label} saved`), action } : { ms: HOLD_MS_SAVE, ask: true, action } };
}

/** Una opción suelta, con el tamaño con el que se arrastra al lienzo. En una mesa, como los faders que ya hay. */
export function looseWidget(page: Page, entry: RoomDevice, control: DeviceControl): Widget {
  const standing = control.mute ? page.widgets.filter((w) => isOf(w, refOf(entry)) && isStanding(w)) : [];
  const size = control.kind === "button" ? { w: 183, h: BUTTON_H } : standing.length >= 3 ? { w: standing[0]!.w, h: standing[0]!.h } : { w: 378, h: BUTTON_H };
  return controlWidget(entry, control, { x: 0, y: 0, ...size });
}

/** Un nivel, de pie o tumbado: cambia de forma en el mismo sitio, sin salirse del lienzo. */
export function turn(w: Widget, orientation: "vertical" | "horizontal", canvas: { w: number; h: number }): Widget {
  if (w.kind !== "slider") return w;
  if (isStanding(w) === (orientation === "vertical")) return { ...w, orientation };
  const within = (n: number, lo: number, hi: number) => Math.max(lo, Math.min(hi, n));
  const size = orientation === "vertical" ? { w: within(w.h, 92, 120), h: within(w.w, 220, 300) } : { w: within(w.h, 260, 378), h: BUTTON_H };
  return { ...w, ...size, orientation, x: Math.max(0, Math.min(w.x, canvas.w - size.w)), y: Math.max(0, Math.min(w.y, canvas.h - size.h)) };
}

// ---------- encender y apagar todo ----------

/** Hacia dónde manda una macro a todos sus equipos, si es que solo hace eso. */
function powerOf(w: Widget): "on" | "off" | undefined {
  if (w.kind !== "macro") return undefined;
  const all = (names: string[]) => w.steps.every((s) => names.includes(s.command));
  return all(["power_on", "on"]) ? "on" : all(["power_off", "off"]) ? "off" : undefined;
}

export const hasPowerMacros = (layout: Layout) => layout.pages.some((p) => p.widgets.some((w) => powerOf(w) !== undefined));

function withPower(layout: Layout, entry: RoomDevice): Layout {
  return eachWidget(layout, (w) => {
    const to = powerOf(w);
    if (w.kind !== "macro" || !to) return w;
    const command = powerCommand(entry.device, to);
    if (!command || w.steps.some((s) => refKey(s.ref) === refKey(refOf(entry)))) return w;
    return { ...w, steps: [...w.steps, { ref: refOf(entry), command }] };
  });
}

/** Los botones «Encender todo» y «Apagar todo» de los equipos que hay en el mando. */
export function powerMacros(layout: Layout, room: RoomDevice[]): Widget[] {
  const here = room.filter((entry) => isPresent(layout, entry));
  return [allOf(here, "on"), allOf(here, "off")].filter((m) => m !== null).map((m, i) => ({ ...m, x: i * (200 + INNER), y: 0, w: 200, h: BUTTON_H }));
}

export function addPowerMacros(layout: Layout, room: RoomDevice[]): Edited {
  const macros = powerMacros(layout, room);
  const need = macros.length * (200 + INNER) + GAP;
  // Arriba, al lado del nombre del mando, que ocupa más de lo que necesita.
  const [first, ...others] = layout.pages;
  const name = first!.widgets.find((w) => w.kind === "label" && refsOfWidget(w).length === 0 && w.y < 100 && w.w >= need + 240);
  if (!name) return placeWidgets(layout, 0, macros);
  const pages = [{ ...first!, widgets: first!.widgets.map((w) => (w === name ? { ...w, w: w.w - need } : w)) }, ...others];
  return placeWidgets({ ...layout, pages }, 0, macros);
}

// ---------- quitar y mover ----------

/** Quita lo que use algo de lo dicho: el elemento, el gesto o el paso, y el título que se quede sin nada debajo. */
export function prune(layout: Layout, gone: (ref: DeviceRef, command?: string) => boolean): Layout {
  return { ...layout, pages: layout.pages.map((page) => prunePage(page, gone)) };
}

function prunePage(page: Page, gone: (ref: DeviceRef, command?: string) => boolean): Page {
  const kept = new Map<string, Widget>();
  for (const w of page.widgets) {
    if (w.kind === "macro") {
      const steps: MacroStep[] = w.steps.filter((s) => !gone(s.ref, s.command));
      if (steps.length > 0) kept.set(w.id, steps.length === w.steps.length ? w : { ...w, steps });
      continue;
    }
    if (w.kind === "matrix") {
      const next = withoutCrosses(w, gone);
      if (next) kept.set(w.id, next);
      continue;
    }
    if (isPlain(w)) {
      // Una etiqueta o una imagen con función sigue sirviendo sin ella.
      kept.set(w.id, w.action && gone(w.action.ref, w.action.command) ? { ...w, action: undefined } : w);
      continue;
    }
    if (usesOf(w).some((u) => gone(u.ref, u.command))) continue;
    const broken = gestureActionsOf(w).filter((a) => gone(a.ref, a.command));
    kept.set(w.id, broken.length === 0 ? w : withoutGestures(w, broken.map((a) => a.command)));
  }
  for (const block of blocksOf(page.widgets)) {
    const controls = block.widgets.filter((w) => !isText(w));
    if (controls.length > 0 && controls.every((w) => !kept.has(w.id))) for (const w of block.widgets) kept.delete(w.id);
  }
  return { ...page, widgets: page.widgets.flatMap((w) => kept.get(w.id) ?? []) };
}

/** La matriz con lo que queda. Una salida sobra si no le llega nada; una entrada, si no llega a alguna de las que quedan. */
function withoutCrosses(w: MatrixWidget, gone: (ref: DeviceRef, command?: string) => boolean): MatrixWidget | null {
  const lost = (o: { key: string }, i: { key: string }) => gone(w.ref, crossCommand(o.key, i.key));
  const outputs = w.outputs.filter((o) => !w.inputs.every((i) => lost(o, i)));
  const inputs = w.inputs.filter((i) => !outputs.some((o) => lost(o, i)));
  if (outputs.length === 0 || inputs.length === 0) return null;
  const covers = w.covers?.filter((c) => !["on", "off"].some((to) => gone(w.ref, crossCommand(c.key, to))));
  const { covers: _, ...rest } = w;
  return outputs.length === w.outputs.length && inputs.length === w.inputs.length && covers?.length === w.covers?.length ? w : { ...rest, inputs, outputs, ...(covers?.length ? { covers } : {}) };
}

const isPlain = (w: Widget): w is Extract<Widget, { kind: "label" | "image" | "icon" }> => w.kind === "label" || w.kind === "image" || w.kind === "icon";

function withoutGestures(w: Widget, commands: string[]): Widget {
  const next = { ...w } as Extract<Widget, { kind: "button" }> & { mute?: { on: string; off: string } };
  if (next.hold && commands.includes(next.hold.action.command)) delete next.hold;
  if (next.release && commands.includes(next.release.command)) delete next.release;
  if (next.mute && (commands.includes(next.mute.on) || commands.includes(next.mute.off))) delete next.mute;
  return next as Widget;
}

export const removeDevice = (layout: Layout, ref: DeviceRef) => prune(layout, (r) => refKey(r) === refKey(ref));

/** Dice de cada uso si el equipo o la orden ya no existe. De un servidor que no contesta no se sabe nada. */
export function goneIn(room: { devices: RoomDevice[]; answered: string[]; known: string[] }) {
  const commands = new Map(room.devices.map((e) => [refKey(refOf(e)), new Set(e.device.commands)]));
  return (ref: DeviceRef, command?: string): boolean => {
    if (!room.known.includes(ref.serverId)) return true;
    if (!room.answered.includes(ref.serverId)) return false;
    const has = commands.get(refKey(ref));
    return !has || (command !== undefined && !has.has(command));
  };
}

/** Los elementos con algo que ya no existe. */
export function brokenWidgets(layout: Layout, gone: (ref: DeviceRef, command?: string) => boolean): Set<string> {
  const usesAll = (w: Widget) => [...usesOf(w), ...gestureActionsOf(w), ...(w.kind === "macro" ? w.steps : [])];
  return new Set(layout.pages.flatMap((p) => p.widgets.filter((w) => usesAll(w).some((u) => gone(u.ref, u.command))).map((w) => w.id)));
}

/** El bloque que encabeza un título, con él dentro. Vacío si no encabeza ninguno. */
export function blockUnder(page: Page, id: string): Widget[] {
  const block = blocksOf(page.widgets).find((b) => b.title?.id === id && b.widgets.length > 1);
  return block?.widgets ?? [];
}

export function moveToPage(layout: Layout, from: number, ids: ReadonlySet<string>, to: number): Edited {
  const moving = layout.pages[from]!.widgets.filter((w) => ids.has(w.id));
  const left = Math.min(...moving.map((w) => w.x));
  const top = Math.min(...moving.map((w) => w.y));
  const pages = layout.pages.map((p, i) => (i === from ? { ...p, widgets: p.widgets.filter((w) => !ids.has(w.id)) } : p));
  return placeWidgets({ ...layout, pages }, to, moving.map((w) => ({ ...w, x: w.x - left, y: w.y - top })));
}
