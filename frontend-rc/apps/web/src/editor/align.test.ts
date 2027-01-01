import type { Widget } from "@jaso-panel/shared";
import { describe, expect, it } from "vitest";
import { anyOverlap, blocksOf } from "../runtime/adapt.js";
import { guidesFor, snapMove, snapResize, straighten } from "./align.js";
import { DEFAULT_CANVAS } from "./canvas.js";
import { generateLayout } from "./generate.js";

const r = (x: number, y: number, w = 92, h = 260) => ({ x, y, w, h });
const fader = (id: string, x: number, y: number, w = 97, h = 276): Widget => ({
  id, kind: "slider", label: id, ref: { serverId: "s", deviceId: "midas" }, command: id, param: "value", min: 0, max: 1, step: 0.005, display: "db",
  mute: { on: `${id}_on`, off: `${id}_off`, statusKey: id }, x, y, w, h,
});

describe("el imán", () => {
  it("pega a la altura del vecino y a la separación de siempre", () => {
    expect(snapMove(r(147, 105), [r(40, 100)], DEFAULT_CANVAS, 8)).toEqual({ x: 144, y: 100 });
  });
  it("repite la separación que ya hay en la fila", () => {
    expect(snapMove(r(315, 103), [r(40, 100), r(177, 100)], DEFAULT_CANVAS, 8)).toEqual({ x: 314, y: 100 });
  });
  it("lejos de todo, a la rejilla, y nunca fuera", () => {
    expect(snapMove(r(701, 451, 50, 50), [r(40, 100)], DEFAULT_CANVAS, 4)).toEqual({ x: 704, y: 448 });
    expect(snapMove(r(-3, -9, 50, 50), [], DEFAULT_CANVAS, 4)).toEqual({ x: 0, y: 0 });
  });
  it("al estirar, iguala el tamaño de otro", () => {
    expect(snapResize(r(400, 100, 96, 255), [r(40, 100)], DEFAULT_CANVAS, 8)).toEqual({ w: 92, h: 260 });
  });
  it("las líneas dicen con qué está alineado", () => {
    expect(guidesFor(r(144, 100), [r(40, 100)])).toContainEqual({ x: 40, y: 100, w: 196, h: 0 });
    expect(guidesFor(r(144, 133, 50, 50), [r(40, 100)])).toEqual([]);
  });
});

describe("enderezar", () => {
  // La mesa de la captura del usuario, colocada a mano.
  const xs = [[31, 158, 293, 420, 557, 696], [41, 164, 298, 425, 557, 696]];
  const ys = [[79, 83, 83, 86, 83, 90], [379, 373, 377, 375, 376, 375]];
  const byHand = [...xs.flatMap((row, i) => row.map((x, j) => fader(`ch${i * 6 + j + 1}`, x, ys[i]![j]!))), fader("main", 891, 108, 106, 547)];

  it("deja filas, columnas y huecos iguales, y todo junto para la tablet", () => {
    const out = straighten(byHand);
    const ch = out.slice(0, 12);
    expect(new Set(ch.map((w) => w.y)).size).toBe(2);
    expect(new Set(ch.map((w) => w.x)).size).toBe(6);
    expect(new Set(ch.slice(1, 6).map((w, i) => w.x - ch[i]!.x)).size).toBe(1);
    expect(anyOverlap(out)).toBe(false);
    expect(blocksOf(ch)).toHaveLength(1);
    expect(out.map((w) => w.id)).toEqual(byHand.map((w) => w.id));
    expect(straighten(out)).toBe(out);
  });

  it("no toca un mando recién hecho", () => {
    const device = { id: "midas", driver: "x", host: "h", port: 1, commands: [], controls: Array.from({ length: 13 }, (_, i) => ({ command: `c${i}`, label: `C ${i}`, kind: "slider" as const, max: 1, step: 0.1, mute: { on: "a", off: "b", statusKey: "c" } })) };
    const { widgets } = generateLayout("A", [{ serverId: "s", device }]).pages[0]!;
    expect(straighten(widgets)).toBe(widgets);
  });
});
