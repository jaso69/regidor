/** Cómo se reparte una matriz en su caja: las entradas y las salidas, en cuadros tan grandes como quepan. */

export const MATRIX_GAP = 10;
/** El hueco entre las entradas y las salidas. */
export const MATRIX_MID = 30;
export const MATRIX_HEAD = 28;
export const MATRIX_BAR = 58;
const MAX_CELL = 150;
/** Más pequeño no se acierta con el dedo: mejor desplazarse. */
const MIN_CELL = 72;

/** Cuántos botones hay en cada grupo: entradas, salidas y, si las hay, las de tapar. */
export type MatrixSizes = readonly number[];
export const matrixSizes = (m: { inputs: unknown[]; outputs: unknown[]; covers?: unknown[] | undefined }): MatrixSizes =>
  [m.inputs.length, m.outputs.length, m.covers?.length ?? 0].filter((n) => n > 0);

export interface MatrixFit {
  /** El lado de un botón. */
  cell: number;
  /** Los grupos de cada fila: las entradas a la izquierda y las salidas a la derecha si caben; si no, unos encima de otros. */
  rows: number[][];
  /** Las columnas de botones de cada grupo. */
  cols: number[];
  width: number;
  height: number;
}

export function matrixFit(width: number, height: number, sizes: MatrixSizes): MatrixFit {
  const G = MATRIX_GAP;
  const all = sizes.map((_, i) => i);
  const shapes = [[all], all.map((i) => [i]), ...(sizes.length === 3 ? [[[0, 1], [2]]] : [])];
  // Las de tapar se reparten como las salidas cuando van al lado, y a lo ancho cuando van debajo.
  const choices = (n: number) => Array.from({ length: Math.min(8, n) }, (_, i) => i + 1);
  let best: (MatrixFit & { score: number }) | undefined;
  for (const rows of shapes) {
    for (const a of choices(sizes[0]!)) {
      for (const b of choices(sizes[1]!)) {
        for (const c of sizes.length === 3 ? choices(sizes[2]!) : [0]) {
          const cols = [a, b, c].slice(0, sizes.length);
          const high = (i: number) => Math.ceil(sizes[i]! / cols[i]!);
          const across = rows.map((r) => r.reduce((n, i) => n + cols[i]!, 0));
          const fixedW = rows.map((r, k) => (across[k]! - r.length) * G + (r.length - 1) * MATRIX_MID);
          const down = rows.map((r) => Math.max(...r.map(high)));
          const total = down.reduce((n, d) => n + d, 0);
          // Cada fila de grupos lleva su rótulo y su hueco debajo.
          const fixedH = rows.length * MATRIX_HEAD + total * G + MATRIX_BAR;
          const cell = Math.floor(Math.min(MAX_CELL, (height - fixedH) / total, ...across.map((n, k) => (width - fixedW[k]!) / n)));
          // A igual tamaño, como en el equipo: al lado, cuadradas y sin huecos al final.
          const uneven = all.reduce((n, i) => n + (rows.some((r) => r.length === 1 && r[0] === 2) && i === 2 ? 0 : Math.abs(cols[i]! - high(i))) + cols[i]! * high(i) - sizes[i]!, 0);
          const score = cell - uneven - 4 * (rows.length - 1);
          if (!best || score > best.score) {
            best = { cell, rows, cols, width: Math.max(...across.map((n, k) => n * cell + fixedW[k]!)), height: fixedH + total * cell, score };
          }
        }
      }
    }
  }
  const { score: _, ...fit } = best!;
  return { ...fit, cell: Math.max(20, fit.cell) };
}

/** El alto que pide con ese ancho: el que hay, o más si los botones quedarían pequeños. */
export function matrixHeight(width: number, height: number, sizes: MatrixSizes): number {
  const from = Math.max(200, height);
  const key = `${width} ${from} ${sizes.join()}`;
  let found = heights.get(key);
  if (found === undefined) {
    if (heights.size > 500) heights.clear();
    heights.set(key, (found = findHeight(width, from, sizes)));
  }
  return found;
}

/** La tablet lo pregunta con cada cambio de estado, y siempre para lo mismo. */
const heights = new Map<string, number>();

function findHeight(width: number, from: number, sizes: MatrixSizes): number {
  const at = (step: number) => matrixFit(width, from + step * 20, sizes);
  const first = at(0);
  if (first.cell >= MIN_CELL) return first.height;
  let low = 0;
  let high = 300;
  let best = at(high);
  // A más alto, botones más grandes: se busca por mitades el primero que vale.
  while (best.cell >= MIN_CELL && high - low > 1) {
    const middle = (low + high) >> 1;
    const fit = at(middle);
    if (fit.cell >= MIN_CELL) [high, best] = [middle, fit];
    else low = middle;
  }
  return best.height;
}

const COLORS = [
  "#ff6b6b", "#4dabf7", "#51cf66", "#ffd43b", "#cc7bff", "#ff922b", "#22d3c5", "#f783ac",
  "#b5e853", "#8b93ff", "#d9a273", "#ffffff", "#ff4fd8", "#a9b7cc", "#c9a227", "#a8dcff",
];
/** El color de cada entrada: las dieciséis primeras, elegidas para no confundirse. */
export const inputColor = (i: number): string => COLORS[i] ?? `hsl(${Math.round((i * 137.5) % 360)} 75% 68%)`;
