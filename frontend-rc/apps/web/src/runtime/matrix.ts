/** Cómo se reparte una matriz en su caja: las entradas y las salidas, en cuadros tan grandes como quepan. */

export const MATRIX_GAP = 10;
/** El hueco entre las entradas y las salidas. */
export const MATRIX_MID = 30;
export const MATRIX_HEAD = 28;
export const MATRIX_BAR = 58;
const MAX_CELL = 150;
/** Más pequeño no se acierta con el dedo: mejor desplazarse. */
const MIN_CELL = 72;

export interface MatrixFit {
  /** El lado de un botón. */
  cell: number;
  /** Las entradas a la izquierda y las salidas a la derecha; si no, unas encima de otras. */
  beside: boolean;
  inCols: number;
  outCols: number;
  width: number;
  height: number;
}

export function matrixFit(width: number, height: number, inputs: number, outputs: number): MatrixFit {
  const G = MATRIX_GAP;
  const span = (n: number, cell: number) => n * cell + (n - 1) * G;
  let best: (MatrixFit & { score: number }) | undefined;
  for (const beside of [true, false]) {
    for (let inCols = 1; inCols <= Math.min(8, inputs); inCols++) {
      for (let outCols = 1; outCols <= Math.min(8, outputs); outCols++) {
        const inRows = Math.ceil(inputs / inCols);
        const outRows = Math.ceil(outputs / outCols);
        const cols = beside ? inCols + outCols : Math.max(inCols, outCols);
        const rows = beside ? Math.max(inRows, outRows) : inRows + outRows;
        const fixedW = beside ? MATRIX_MID + (cols - 2) * G : (cols - 1) * G;
        // Cada grupo lleva su rótulo y su hueco debajo.
        const fixedH = beside ? MATRIX_HEAD + (rows - 1) * G + G + MATRIX_BAR : 2 * MATRIX_HEAD + (rows - 2) * G + 2 * G + MATRIX_BAR;
        const cell = Math.floor(Math.min(MAX_CELL, (width - fixedW) / cols, (height - fixedH) / rows));
        // A igual tamaño, como en el equipo: al lado, cuadradas y sin huecos al final.
        const holes = inCols * inRows - inputs + outCols * outRows - outputs;
        const score = cell - Math.abs(inCols - inRows) - Math.abs(outCols - outRows) - holes - (beside ? 0 : 4);
        if (!best || score > best.score) {
          const w = beside ? span(inCols, cell) + MATRIX_MID + span(outCols, cell) : span(cols, cell);
          best = { cell, beside, inCols, outCols, width: w, height: fixedH + rows * cell, score };
        }
      }
    }
  }
  const { score: _, ...fit } = best!;
  return { ...fit, cell: Math.max(20, fit.cell) };
}

/** El alto que pide con ese ancho: el que hay, o más si los botones quedarían pequeños. */
export function matrixHeight(width: number, height: number, inputs: number, outputs: number): number {
  for (let h = Math.max(200, height); ; h += 20) {
    const fit = matrixFit(width, h, inputs, outputs);
    if (fit.cell >= MIN_CELL || h > 6000) return fit.height;
  }
}

const COLORS = [
  "#ff6b6b", "#4dabf7", "#51cf66", "#ffd43b", "#cc7bff", "#ff922b", "#22d3c5", "#f783ac",
  "#b5e853", "#8b93ff", "#d9a273", "#ffffff", "#ff4fd8", "#a9b7cc", "#c9a227", "#a8dcff",
];
/** El color de cada entrada: las dieciséis primeras, elegidas para no confundirse. */
export const inputColor = (i: number): string => COLORS[i] ?? `hsl(${Math.round((i * 137.5) % 360)} 75% 68%)`;
