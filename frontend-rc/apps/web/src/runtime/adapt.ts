import type { DeviceRef, MatrixWidget, Page, Widget } from "@jaso-panel/shared";
import { MACROS } from "../macros.js";
import { iconOnly, padBoxes, padOf } from "../pad.js";
import { DRAWN_NOTE_GAP, DRAWN_NOTE_H, isOldNote, noteFor, noteHeight, presetGroups } from "./notes.js";
import { matrixFit, matrixHeight, matrixSizes } from "./matrix.js";
import { refKey, refsOfWidget } from "@jaso-panel/shared";

/**
 * Recoloca una página de lienzo para la pantalla que hay. Lo dibujado dice qué va junto y en qué
 * orden; el tamaño lo decide la pantalla: en un móvil de pie los equipos van uno debajo de otro, en
 * una tablet apaisada al lado, y los botones crecen hasta llenarla.
 *
 * Es una función pura: no mide nada, así que se puede probar con cualquier pantalla.
 */
export interface Box {
  x: number;
  y: number;
  w: number;
  h: number;
  font: number;
  /** Un fader de pie. */
  vertical?: boolean;
}

export interface Note {
  /** El último preset, que es debajo de quien va. */
  id: string;
  text: string;
  box: Omit<Box, "font">;
}

export interface Adapted {
  boxes: Map<string, Box>;
  /** Los bloques con título, cada uno en su tarjeta: ahí se dice, una vez, si su equipo no responde. */
  titles: { box: Box; card: Omit<Box, "font">; refs: DeviceRef[]; widgets: string[] }[];
  /** Debajo de los presets de cada equipo, cómo se usan. */
  notes: Note[];
  /** Más que la pantalla: hay que desplazarse. */
  height: number;
}

/** En el lienzo, lo que está a menos de esto va junto. Entre los botones de un equipo hay 12; entre equipos, 28 o más. */
const NEAR = 24;
/** Lo de un mismo equipo sigue siendo suyo aunque se haya colocado a mano algo más suelto. */
const LOOSE = 120;
/** Por debajo de esto un botón no se acierta de pie: mejor desplazarse. */
const MIN_UNIT = 52;
const MAX_UNIT = 150;
const MIN_BLOCK = 230;

/** Lo que ocupa a lo ancho un fader de pie, y desde qué ancho de bloque y cuántos merece la pena. */
export const STRIP_W = 92;
export const STRIP_MAX_W = 150;
const STRIP_UNITS = 3.8;
const STRIP_MIN_BLOCK = 560;
export const STRIP_MIN = 3;

/** `title`: lo que va a lo ancho con su alto ya decidido, un rótulo o una matriz. */
type Line = { title: Widget; h: number } | { note: string; id: string; h: number } | { pad: Button[]; units: number } | { cells: Widget[]; units: number; strips?: number };

type Button = Extract<Widget, { kind: "button" }>;

/** Cuántos botones por fila y cuántos faders de pie (0 = tumbados). */
interface Fit {
  perRow: number;
  strips: number;
  /** Los que caben de pie, aunque no merezca la pena: para los que se han pedido así. */
  room: number;
  /** El ancho de un bloque, y el alto para una matriz. */
  width: number;
  tall: number;
}

interface Block {
  widgets: Widget[];
  title: Widget | undefined;
  refs: DeviceRef[];
}

/** `null` = no se puede sin estropearla (hay cosas encima de otras): se enseña tal como se dibujó. */
export function adaptPage(page: Page, width: number, height: number): Adapted | null {
  if (!page.canvas || page.fixed || width <= 0 || height <= 0) return null;
  const widgets = page.widgets.filter((w) => w.kind !== "spacer");
  if (widgets.length === 0 || anyOverlap(widgets)) return null;

  const blocks = blocksOf(widgets);
  const pad = Math.max(10, Math.min(28, Math.round(Math.min(width, height) * 0.03)));
  const inner = { x: pad, w: width - 2 * pad };

  const boxes = new Map<string, Box>();
  let top = pad;
  // El nombre del mando y «Encender todo»: a lo ancho, arriba.
  const header = takeHeader(blocks);
  if (header) top = placeHeader(header, inner, top, height, boxes);

  const best = chooseShape(blocks, inner.w, height - top - pad);
  const { columns, perRow, unit, gap, blockGap } = best;
  const fit: Fit = best;
  const blockW = (inner.w - (columns - 1) * blockGap) / columns;
  // Un botón bajo lleva el icono al lado, y le quita sitio al texto.
  const beside = unit < 84 && widgets.some((w) => w.kind === "button" && w.icon && !iconOnly(w));
  const cellFont = fontFor(unit, (blockW - (perRow - 1) * gap) / perRow, best.longest, beside);
  const titleFont = Math.round(Math.max(17, Math.min(26, cellFont * 1.15)));

  // Si sobra alto, no se queda todo pegado arriba.
  const used = Math.max(...best.packed.map((c) => columnHeight(c, fit, unit, gap, blockGap)));
  const spare = height - top - pad - used;
  if (spare > 0) top += Math.min(spare / 3, height * 0.05);

  // Lo que sobresale la tarjeta de un bloque: entre dos queda un hueco.
  const edge = Math.min(gap, pad - 4);
  const titles: Adapted["titles"] = [];
  const notes: Note[] = [];
  let bottom = top;
  best.packed.forEach((column, c) => {
    let y = top;
    const x0 = inner.x + c * (blockW + blockGap);
    for (const block of column) {
      const card = { x: x0 - edge, y: y - edge, w: blockW + 2 * edge, h: 0 };
      for (const line of linesOf(block, fit)) {
        if ("title" in line) {
          const box = { x: x0, y, w: blockW, h: line.h, font: line.h === TITLE ? titleFont : 14 };
          boxes.set(line.title.id, box);
          if (line.title === block.title && block.refs.length > 0) titles.push({ box, card, refs: block.refs, widgets: block.widgets.map((w) => w.id) });
          y += line.h + gap;
          continue;
        }
        if ("note" in line) {
          notes.push({ id: line.id, text: line.note, box: { x: x0, y: y - gap / 2, w: blockW, h: line.h } });
          y += line.h + gap;
          continue;
        }
        const h = line.units * unit;
        if ("pad" in line) {
          // Muy ancha no se maneja con un pulgar.
          const w = Math.min(blockW, h * 1.9);
          padBoxes(line.pad.map((b) => b.command), { x: x0 + (blockW - w) / 2, y, w, h }, gap).forEach((box, i) => boxes.set(line.pad[i]!.id, { ...box, font: Math.min(cellFont, 17) }));
          y += h + gap;
          continue;
        }
        if (line.strips) {
          const w = Math.min(STRIP_MAX_W, (blockW - (line.strips - 1) * gap) / line.strips);
          line.cells.forEach((cell, i) => boxes.set(cell.id, { x: x0 + i * (w + gap), y, w, h, font: 15, vertical: true }));
          y += h + gap;
          continue;
        }
        // Un botón que se queda solo llena la fila de dos; de cuatro sería una losa.
        const n = perRow <= 2 ? line.cells.length : Math.max(line.cells.length, isWide(line.cells[0]!) ? 1 : perRow);
        const w = (blockW - (n - 1) * gap) / n;
        line.cells.forEach((cell, i) => boxes.set(cell.id, { x: x0 + i * (w + gap), y, w, h, font: cellFont }));
        y += h + gap;
      }
      bottom = Math.max(bottom, y - gap);
      card.h = y - gap + edge - card.y;
      y += blockGap - gap;
    }
  });
  return { boxes, titles, notes, height: Math.max(height, bottom + pad) };
}

/** Las mismas indicaciones, en una página que se enseña como está dibujada: solo donde quepan sin pisar nada. */
export function drawnNotes(page: Page): Note[] {
  if (!page.canvas || page.widgets.some(isOldNote)) return [];
  return blocksOf(page.widgets.filter((w) => w.kind !== "spacer")).flatMap((b) => presetGroups(b.widgets)).flatMap((own) => {
    const x = Math.min(...own.map((w) => w.x));
    const box = { x, y: Math.max(...own.map((w) => w.y + w.h)) + DRAWN_NOTE_GAP, w: Math.max(...own.map((w) => w.x + w.w)) - x, h: DRAWN_NOTE_H };
    const free = box.y + box.h <= page.canvas!.h && !page.widgets.some((o) => o.kind !== "spacer" && o.x < box.x + box.w && box.x < o.x + o.w && o.y < box.y + box.h && box.y < o.y + o.h);
    return free ? [{ id: own.at(-1)!.id, text: noteFor(own), box }] : [];
  });
}

/** Lo que ocupa una indicación, en las mismas medidas que lo demás. */
export const noteStyle = ({ box }: Note) => ({ left: box.x, top: box.y, width: box.w, height: box.h });

const TITLE = 34;
const NOTE = 20;
const PAD_UNITS = 3.2;

function placeHeader(block: Block, inner: { x: number; w: number }, top: number, height: number, boxes: Map<string, Box>): number {
  const texts = block.widgets.filter(isText);
  const rest = block.widgets.filter((w) => !isText(w));
  const low = height < 500;
  const h = low ? 48 : 64;
  const font = low ? 22 : 28;
  if (inner.w >= 640 && texts.length <= 1) {
    const each = Math.min(220, (inner.w * 0.6) / Math.max(1, rest.length));
    const restW = rest.length * (each + 12);
    if (texts[0]) boxes.set(texts[0].id, { x: inner.x, y: top, w: inner.w - restW, h, font });
    rest.forEach((w, i) => boxes.set(w.id, { x: inner.x + inner.w - restW + 12 + i * (each + 12), y: top, w: each, h, font: 17 }));
    return top + h + (low ? 12 : 24);
  }
  let y = top;
  for (const text of texts) {
    boxes.set(text.id, { x: inner.x, y, w: inner.w, h: 40, font });
    y += 40 + 8;
  }
  const n = Math.min(3, rest.length);
  for (let i = 0; i < rest.length; i += n) {
    const row = rest.slice(i, i + n);
    const w = (inner.w - (row.length - 1) * 12) / row.length;
    row.forEach((cell, j) => boxes.set(cell.id, { x: inner.x + j * (w + 12), y, w, h: 56, font: 17 }));
    y += 56 + 12;
  }
  return y + 8;
}

interface Shape {
  columns: number;
  perRow: number;
  strips: number;
  room: number;
  width: number;
  tall: number;
  unit: number;
  gap: number;
  blockGap: number;
  packed: Block[][];
  longest: number;
  score: number;
}

/** Prueba cuántos equipos al lado y cuántos botones por fila, y se queda con los botones más cómodos. */
function chooseShape(blocks: Block[], width: number, height: number): Shape {
  const longest = Math.max(4, ...blocks.flatMap((b) => b.widgets.map((w) => ("label" in w && w.kind !== "slider" && !iconOnly(w) ? longestWord(w.label ?? "") : 0))));
  const gap = Math.max(8, Math.min(14, Math.round(Math.min(width, height) * 0.02)));
  const blockGap = gap * 3;
  let best: Shape | undefined;
  for (let columns = 1; columns <= Math.min(4, blocks.length); columns++) {
    // Más estrecho no cabe el nombre de un equipo: mejor uno debajo de otro.
    if (columns > 1 && (width - (columns - 1) * blockGap) / columns < MIN_BLOCK) break;
    for (const perRow of [1, 2, 4]) {
      const blockW = (width - (columns - 1) * blockGap) / columns;
      const room = Math.max(1, Math.floor((blockW + gap) / (STRIP_W + gap)));
      const fit: Fit = { perRow, strips: blockW >= STRIP_MIN_BLOCK ? room : 0, room, width: blockW, tall: (height - TITLE - gap) * (blocks.length > columns ? 0.6 : 1) };
      const packed = pack(blocks, columns, fit);
      const cell = (blockW - (perRow - 1) * gap) / perRow;
      const high = Math.min(...packed.map((c) => {
        const left = height - columnHeight(c, fit, 0, gap, blockGap);
        const units = columnUnits(c, fit);
        // Una matriz sola ya se ha medido: o cabe, o no.
        return units === 0 ? (left >= -1 ? MAX_UNIT : MIN_UNIT / 2) : left / units;
      }));
      const unit = Math.max(MIN_UNIT, Math.min(MAX_UNIT, high, Math.max(72, cell * 0.62)));
      // Cómodo es alto y ancho a la vez; el más ancho de lo que hace falta no suma, y si hay que
      // desplazarse, resta.
      let score = Math.min(unit, cell / 1.9);
      if (cell < longest * 9 + 20) score *= 0.5;
      if (high < MIN_UNIT) score *= Math.max(0.2, high / MIN_UNIT);
      if (perRow === 1) score *= 0.8;
      score -= Math.max(0, cell / unit - 3) * 6;
      // Los faders, de pie si la pantalla da para ello.
      if (width >= STRIP_MIN_BLOCK && fit.strips === 0 && blocks.some((b) => b.widgets.filter((w) => isStrip(w) && !("orientation" in w && w.orientation)).length >= STRIP_MIN)) score -= 60;
      // Y una matriz, con los cuadros grandes.
      for (const m of blocks.flatMap((b) => b.widgets)) if (m.kind === "matrix") score *= Math.min(1, matrixFit(blockW, heightOf(m, fit), matrixSizes(m)).cell / 110);
      // A igual comodidad, cada equipo en su columna.
      score += (columns - 1) * 2;
      if (!best || score > best.score) best = { columns, ...fit, unit, gap, blockGap, packed, longest, score };
    }
  }
  return best!;
}

const heightOf = (m: MatrixWidget, { width, tall }: Fit) => matrixHeight(width, tall, matrixSizes(m));

/** Cada equipo, en orden, a la columna con más sitio. */
function pack(blocks: Block[], columns: number, fit: Fit): Block[][] {
  const out: Block[][] = Array.from({ length: columns }, () => []);
  const heights = out.map(() => 0);
  for (const block of blocks) {
    const i = heights.indexOf(Math.min(...heights));
    out[i]!.push(block);
    heights[i]! += columnHeight([block], fit, 72, 12, 28) + 28;
  }
  return out;
}

const columnUnits = (blocks: Block[], fit: Fit) =>
  blocks.reduce((sum, b) => sum + linesOf(b, fit).reduce((s, l) => s + ("h" in l ? 0 : l.units), 0), 0);

function columnHeight(blocks: Block[], fit: Fit, unit: number, gap: number, blockGap: number): number {
  return blocks.reduce((sum, block, i) => {
    const lines = linesOf(block, fit);
    return sum + (i > 0 ? blockGap : 0) + (lines.length - 1) * gap + lines.reduce((s, l) => s + ("h" in l ? l.h : l.units * unit), 0);
  }, 0);
}

function linesOf(block: Block, fit: Fit): Line[] {
  const { perRow, strips, room } = fit;
  const lines: Line[] = [];
  // El que se ha elegido de pie o tumbado, así; los demás, de pie si son varios y hay sitio.
  const chosen = (w: Widget) => (w.kind === "slider" ? w.orientation : undefined);
  const standing = strips > 0 && block.widgets.filter((w) => isStrip(w) && chosen(w) !== "horizontal").length >= STRIP_MIN;
  const all = block.widgets.filter((w) => chosen(w) === "vertical" || (standing && isStrip(w) && !chosen(w)));
  // De una cámara, las flechas y el zoom van en cruz, donde esté el primero.
  const pads = padsOf(block.widgets);
  const presets = presetGroups(block.widgets);
  let row: Widget[] = [];
  const flush = () => {
    if (row.length > 0) lines.push({ cells: row, units: 1 });
    row = [];
  };
  for (const w of block.widgets) {
    if (presets.length > 0 && isOldNote(w)) continue;
    const pad = pads.find((p) => p.includes(w as Button));
    if (pad) {
      if (w !== pad[0]) continue;
      flush();
      lines.push({ pad, units: PAD_UNITS });
    } else if (isText(w)) {
      flush();
      // Dibujado en pequeño es una nota, no un título.
      lines.push({ title: w, h: isNote(w) ? NOTE : TITLE });
    } else if (w.kind === "matrix") {
      flush();
      lines.push({ title: w, h: heightOf(w, fit) });
    } else if (all.includes(w)) {
      // Todos juntos, donde esté el primero, y las filas parejas: 9 y 8, no 12 y 5.
      if (w !== all[0]) continue;
      flush();
      const n = Math.ceil(all.length / Math.ceil(all.length / room));
      for (let i = 0; i < all.length; i += n) lines.push({ cells: all.slice(i, i + n), units: STRIP_UNITS, strips: n });
    } else if (isWide(w)) {
      flush();
      lines.push({ cells: [w], units: w.kind === "status" ? 1.8 : 1.2 });
    } else {
      row.push(w);
      if (row.length === perRow) flush();
      const own = presets.find((g) => g.at(-1) === w);
      if (own) {
        flush();
        const note = noteFor(own);
        lines.push({ note, id: w.id, h: noteHeight(note, fit.width) });
      }
    }
  }
  flush();
  return lines;
}

function padsOf(widgets: Widget[]): Button[][] {
  const byDevice = new Map<string, Button[]>();
  for (const w of widgets) if (w.kind === "button") byDevice.set(refKey(w.ref), [...(byDevice.get(refKey(w.ref)) ?? []), w]);
  return [...byDevice.values()].map(padOf).filter((p) => p.length > 0 && new Set(p.map((w) => w.command)).size === p.length);
}

export const isText = (w: Widget) => w.kind === "text" || (w.kind === "label" && refsOfWidget(w).length === 0);
export const isStrip = (w: Widget) => w.kind === "slider" && w.mute !== undefined;
/** Como está dibujado: lo que se ha elegido o, si no, un fader más alto que ancho va de pie. */
export const isStanding = (w: Widget) => w.kind === "slider" && (w.orientation ? w.orientation === "vertical" : isStrip(w) && w.h > w.w);
const isWide = (w: Widget) => w.kind === "slider" || w.kind === "status";
const longestWord = (text: string) => Math.max(0, ...text.split(/\s+/).map((word) => word.length));

function fontFor(unit: number, cell: number, longest: number, icon: boolean): number {
  return Math.round(Math.max(14, Math.min(26, unit * 0.26, (cell - 16) / (longest * 0.62 + (icon ? 2.1 : 0)))));
}

/** El nombre del mando y lo que vale para toda la sala. Un bloque de macros con su título es uno más. */
const isHeader = (block: Block) => block.refs.every((r) => r.deviceId === MACROS) && !(block.refs.length > 0 && block.title?.kind === "label" && block.title.text === "Macros");

/** Saca de los bloques la cabecera: el primero, y las macros sueltas de la misma altura, estén donde estén. */
function takeHeader(blocks: Block[]): Block | undefined {
  const topOf = (b: Block) => Math.min(...b.widgets.map((w) => w.y));
  const first = Math.min(...blocks.map(topOf));
  const parts = blocks.filter((b, i) => isHeader(b) && (i === 0 || (topOf(b) - first <= 40 && !b.widgets.some(isText))));
  if (parts.length === 0 || parts.length === blocks.length) return blocks.length > 1 && parts.length > 0 ? blocks.shift() : undefined;
  for (const part of parts) blocks.splice(blocks.indexOf(part), 1);
  return { widgets: parts.flatMap((b) => b.widgets), title: parts[0]!.title, refs: parts.flatMap((b) => b.refs) };
}

/** Junta lo que está cerca. El orden es el de lectura: por filas y, dentro, de izquierda a derecha. */
export function blocksOf(widgets: Widget[]): Block[] {
  const left = [...widgets];
  const groups: Widget[][] = [];
  while (left.length > 0) {
    const group = [left.shift()!];
    for (let i = 0; i < group.length; i++) {
      for (let j = left.length - 1; j >= 0; j--) if (near(group[i]!, left[j]!)) group.push(...left.splice(j, 1));
    }
    groups.push(...splitTitled(group));
  }
  joinLoose(groups);
  const topOf = (g: Widget[]) => Math.min(...g.map((w) => w.y));
  const leftOf = (g: Widget[]) => Math.min(...g.map((w) => w.x));
  return groups
    .sort((a, b) => (Math.abs(topOf(a) - topOf(b)) > 40 ? topOf(a) - topOf(b) : leftOf(a) - leftOf(b)))
    .map((group) => {
      const ordered = readingOrder(group);
      const refs = new Map<string, DeviceRef>();
      for (const w of ordered) if (w.kind !== "macro") for (const ref of refsOfWidget(w)) refs.set(refKey(ref), ref);
      return { widgets: ordered, title: isText(ordered[0]!) ? ordered[0] : undefined, refs: [...refs.values()] };
    });
}

/** Los equipos de un grupo; las macros cuentan como uno. */
const ownersOf = (group: Widget[]) => new Set(group.filter((w) => !isText(w)).flatMap((w) => (w.kind === "macro" ? [MACROS] : refsOfWidget(w).map((r) => (r.deviceId === MACROS ? MACROS : refKey(r))))));

const isNote = (w: Widget) => w.kind === "label" && (w.style?.fontSize ?? 99) <= 16;

/** Dos títulos a la misma altura son dos bloques, por pegados que estén: a cada uno, lo que tiene debajo. */
function splitTitled(group: Widget[]): Widget[][] {
  const titles = group.filter((w) => isText(w) && !isNote(w));
  const shared = (a: Widget, b: Widget) => Math.min(a.x + a.w, b.x + b.w) - Math.max(a.x, b.x);
  if (!titles.some((a) => titles.some((b) => a !== b && a.y < b.y + b.h && b.y < a.y + a.h && shared(a, b) <= 0))) return [group];
  const parts = new Map<Widget | undefined, Widget[]>();
  for (const w of group) {
    if (titles.includes(w)) continue;
    const above = titles.filter((t) => t.y + t.h / 2 <= w.y && shared(t, w) > 0);
    const low = Math.max(...above.map((t) => t.y));
    const own = above.filter((t) => low - t.y <= 20).sort((a, b) => shared(b, w) - shared(a, w))[0];
    parts.set(own, [...(parts.get(own) ?? []), w]);
  }
  // Un rótulo sin nada debajo, como el nombre del mando, va con lo que no tiene título.
  const rest = [...titles.filter((t) => !parts.has(t)), ...(parts.get(undefined) ?? [])];
  return [...titles.filter((t) => parts.has(t)).map((t) => [t, ...parts.get(t)!]), ...(rest.length > 0 ? [rest] : [])];
}

/** Un trozo sin título y de un solo equipo va con lo demás de ese equipo, si no está lejos. */
function joinLoose(groups: Widget[][]): void {
  const gap = (a: Widget, b: Widget) => Math.max(a.x - b.x - b.w, b.x - a.x - a.w, a.y - b.y - b.h, b.y - a.y - a.h);
  const loose = (g: Widget[]) => !g.some(isText) && ownersOf(g).size === 1;
  for (let again = true; again; ) {
    again = false;
    for (const part of groups) {
      if (!loose(part)) continue;
      const [owner] = ownersOf(part);
      const home = groups
        .filter((g) => g !== part && ownersOf(g).has(owner!))
        .map((g) => ({ g, far: Math.min(...g.flatMap((a) => part.map((b) => gap(a, b)))) }))
        .sort((a, b) => a.far - b.far)[0];
      if (!home || home.far > LOOSE) continue;
      home.g.push(...part);
      groups.splice(groups.indexOf(part), 1);
      again = true;
      break;
    }
  }
}

function readingOrder(group: Widget[]): Widget[] {
  // Uno alto al lado de varias filas, como el general de una mesa, va antes o después de todas, no en medio.
  const beside = group.filter((w) => {
    const next = group.filter((o) => o !== w && o.h <= w.h / 1.5 && o.y < w.y + w.h && w.y < o.y + o.h);
    return next.some((a) => next.some((b) => b.y >= a.y + a.h)) && (next.every((o) => o.x >= w.x + w.w) || next.every((o) => o.x + o.w <= w.x));
  });
  if (beside.length > 0 && beside.length < group.length) {
    const rest = readingOrder(group.filter((w) => !beside.includes(w)));
    for (const w of beside.sort((a, b) => a.x - b.x)) {
      const next = rest.flatMap((o, i) => (!beside.includes(o) && o.y < w.y + w.h && w.y < o.y + o.h ? [i] : []));
      const left = rest[next[0]!]!.x > w.x;
      rest.splice(left ? next[0]! : next.at(-1)! + 1, 0, w);
    }
    return rest;
  }
  const rows: Widget[][] = [];
  for (const w of [...group].sort((a, b) => a.y - b.y)) {
    const row = rows.at(-1);
    if (row && w.y < row[0]!.y + row[0]!.h / 2) row.push(w);
    else rows.push([w]);
  }
  return rows.flatMap((row) => row.sort((a, b) => a.x - b.x));
}

/** De equipos distintos, tocarse solo por la esquina no es estar junto. */
const near = (a: Widget, b: Widget) =>
  (!cornered(a, b) || sharesDevice(a, b)) && a.x < b.x + b.w + NEAR && b.x < a.x + a.w + NEAR && a.y < b.y + b.h + NEAR && b.y < a.y + a.h + NEAR;

const cornered = (a: Widget, b: Widget) => (a.x >= b.x + b.w || b.x >= a.x + a.w) && (a.y >= b.y + b.h || b.y >= a.y + a.h);
const sharesDevice = (a: Widget, b: Widget) => [...ownersOf([a])].some((o) => ownersOf([b]).has(o));

export function anyOverlap(widgets: Widget[]): boolean {
  // Un roce de pocos píxeles es de arrastrar a mano, no un dibujo con capas.
  const m = 6;
  return widgets.some((a, i) =>
    widgets.slice(i + 1).some((b) => a.x + m < b.x + b.w && b.x + m < a.x + a.w && a.y + m < b.y + b.h && b.y + m < a.y + a.h),
  );
}
