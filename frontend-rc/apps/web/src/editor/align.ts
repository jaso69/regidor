import type { Canvas, Widget } from "@jaso-panel/shared";
import { anyOverlap } from "../runtime/adapt.js";
import { GAP, INNER, MARGIN } from "./generate.js";

/** Ayudas para colocar: el imán al arrastrar y «Enderezar». Todo funciones puras, en píxeles del lienzo. */

export interface Rect {
  x: number;
  y: number;
  w: number;
  h: number;
}

/** La rejilla: lo que no se pega a nada cae en ella. Los márgenes del lienzo son múltiplos suyos. */
export const GRID = 8;

interface Axis {
  at: "x" | "y";
  size: "w" | "h";
}
const X: Axis = { at: "x", size: "w" };
const Y: Axis = { at: "y", size: "h" };
const other = (a: Axis) => (a === X ? Y : X);

const end = (r: Rect, a: Axis) => r[a.at] + r[a.size];
/** Están en la misma fila (mirando X) o en la misma columna (mirando Y). */
const sameLane = (a: Rect, b: Rect, axis: Axis) => {
  const o = other(axis);
  return a[o.at] < end(b, o) && b[o.at] < end(a, o);
};

/** Las separaciones que se ofrecen: las del programa, y las que ya hay en esa fila. */
function gapsIn(lane: Rect[], axis: Axis): number[] {
  const sorted = [...lane].sort((a, b) => a[axis.at] - b[axis.at]);
  const found = sorted.slice(1).map((r, i) => r[axis.at] - end(sorted[i]!, axis));
  return [...new Set([INNER, GAP, ...found.filter((g) => g > 0 && g <= 200)])];
}

/** Lo más cercano a `value` que esté a menos de `reach`; si no hay nada, la rejilla. */
function nearest(value: number, targets: number[], reach: number): number {
  let best: number | undefined;
  for (const t of targets) if (Math.abs(t - value) <= reach && (best === undefined || Math.abs(t - value) < Math.abs(best - value))) best = t;
  return Math.round(best ?? Math.round(value / GRID) * GRID);
}

/** Dónde queda al soltarlo ahí: alineado con otro elemento, separado como los demás, o en la rejilla. */
export function snapMove(box: Rect, others: Rect[], canvas: Canvas, reach: number): { x: number; y: number } {
  const along = (axis: Axis) => {
    const size = box[axis.size];
    const total = canvas[axis.size];
    const targets = [MARGIN, total - MARGIN - size, (total - size) / 2];
    for (const o of others) targets.push(o[axis.at], end(o, axis) - size, o[axis.at] + (o[axis.size] - size) / 2);
    const lane = others.filter((o) => sameLane(box, o, axis));
    for (const gap of gapsIn(lane, axis)) for (const o of lane) targets.push(end(o, axis) + gap, o[axis.at] - gap - size);
    return Math.max(0, nearest(box[axis.at], targets.filter((t) => t >= 0), reach));
  };
  return { x: along(X), y: along(Y) };
}

/** El tamaño al estirar: el de otro, o hasta donde empieza o acaba otro. */
export function snapResize(box: Rect, others: Rect[], canvas: Canvas, reach: number): { w: number; h: number } {
  const along = (axis: Axis) => {
    const from = box[axis.at];
    const targets = [canvas[axis.size] - MARGIN - from];
    for (const o of others) targets.push(o[axis.size], end(o, axis) - from, o[axis.at] - from);
    return Math.max(20, nearest(box[axis.size], targets.filter((t) => t >= 20), reach));
  };
  return { w: along(X), h: along(Y) };
}

/** Las líneas que enseñan con qué ha quedado alineado, de un elemento al otro. */
export function guidesFor(box: Rect, others: Rect[]): Rect[] {
  const along = (axis: Axis): Rect[] => {
    const o = other(axis);
    return [0, 0.5, 1].flatMap((share) => {
      const line = box[axis.at] + box[axis.size] * share;
      const on = others.filter((r) => Math.abs(r[axis.at] + r[axis.size] * share - line) < 1);
      if (on.length === 0) return [];
      const from = Math.min(box[o.at], ...on.map((r) => r[o.at]));
      const to = Math.max(end(box, o), ...on.map((r) => end(r, o)));
      return [{ [axis.at]: line, [o.at]: from, [axis.size]: 0, [o.size]: to - from } as unknown as Rect];
    });
  };
  return [...along(X), ...along(Y)];
}

// ---------- enderezar ----------

/** Lo que se desvía menos que esto es un descuido de la mano, no un diseño. */
const SLOPPY = 20;
/** Hasta esta separación, una fila de elementos iguales es una fila. */
const LOOSE = 64;
/** Con más, la tablet los tomaría por bloques distintos. */
const TOGETHER = 20;

const median = (list: number[]) => [...list].sort((a, b) => a - b)[Math.floor(list.length / 2)]!;

/** Junta los valores parecidos; cada grupo, lo que abarca `reach` desde el primero. */
function clusters<T>(items: T[], value: (item: T) => number, reach: number): T[][] {
  const out: T[][] = [];
  for (const item of [...items].sort((a, b) => value(a) - value(b))) {
    const last = out.at(-1);
    if (last && value(item) - value(last[0]!) <= reach) last.push(item);
    else out.push([item]);
  }
  return out;
}

/**
 * Endereza lo puesto a ojo: iguala los tamaños parecidos, pone en línea las filas y las columnas y reparte
 * por igual los huecos de las filas de elementos iguales. Nunca deja una cosa encima de otra.
 */
export function straighten(widgets: Widget[]): Widget[] {
  const sized = evenSizes(widgets);
  const lined = lineUp(lineUp(sized, Y), X);
  const spaced = evenGaps(evenGaps(lined, X), Y);
  const was = anyOverlap(widgets);
  const good = [spaced, lined, sized].find((list) => was || !anyOverlap(list)) ?? widgets;
  return good.some((w, i) => (["x", "y", "w", "h"] as const).some((k) => w[k] !== widgets[i]![k])) ? good : widgets;
}

function evenSizes(widgets: Widget[]): Widget[] {
  const next = new Map(widgets.map((w) => [w.id, { ...w }]));
  for (const kind of new Set(widgets.map((w) => w.kind))) {
    for (const { size } of [X, Y]) {
      for (const group of clusters(widgets.filter((w) => w.kind === kind), (w) => w[size], 12)) {
        const value = median(group.map((w) => w[size]));
        for (const w of group) next.get(w.id)![size] = value;
      }
    }
  }
  return widgets.map((w) => next.get(w.id)!);
}

/** Los que empiezan casi a la misma altura empiezan a la misma. */
function lineUp(widgets: Widget[], { at }: Axis): Widget[] {
  const next = new Map<string, number>();
  for (const group of clusters(widgets, (w) => w[at], SLOPPY)) {
    const value = median(group.map((w) => w[at]));
    for (const w of group) next.set(w.id, value);
  }
  return widgets.map((w) => ({ ...w, [at]: next.get(w.id)! }));
}

/** En una fila de tres o más iguales, el mismo hueco. Lo que está en la misma columna se mueve con ella. */
function evenGaps(widgets: Widget[], axis: Axis): Widget[] {
  const { at, size } = axis;
  const cross = other(axis);
  const moved = new Map<number, number>();
  const lanes = new Map<string, Widget[]>();
  for (const w of widgets) {
    const key = `${w.kind} ${w[cross.at]} ${w.w} ${w.h}`;
    lanes.set(key, [...(lanes.get(key) ?? []), w]);
  }
  // Primero las filas largas: mandan sobre las columnas que comparten con las cortas.
  for (const lane of [...lanes.values()].sort((a, b) => b.length - a.length)) {
    const sorted = lane.sort((a, b) => a[at] - b[at]);
    let run: Widget[] = [];
    const close = () => {
      if (run.length >= 3 && run.slice(1).every((w) => !moved.has(w[at]))) {
        const gaps = run.slice(1).map((w, i) => w[at] - end(run[i]!, axis));
        const gap = Math.min(TOGETHER, Math.round(gaps.reduce((a, b) => a + b, 0) / gaps.length));
        const first = moved.get(run[0]![at]) ?? run[0]![at];
        run.forEach((w, i) => moved.set(w[at], first + i * (w[size] + gap)));
      }
      run = [];
    };
    for (const w of sorted) {
      const gap = run.length > 0 ? w[at] - end(run.at(-1)!, axis) : 0;
      if (gap < 0 || gap > LOOSE) close();
      run.push(w);
    }
    close();
  }
  return widgets.map((w) => ({ ...w, [at]: moved.get(w[at]) ?? w[at] }));
}
