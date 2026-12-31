import type { Page } from "@jaso-panel/shared";
import { describe, expect, it } from "vitest";
import { DEFAULT_CANVAS, centeredBox, clamp, convertPageToCanvas, elementSummary } from "./canvas.js";

describe("clamp / centeredBox", () => {
  it("acota dentro del rango", () => {
    expect(clamp(-5, 0, 10)).toBe(0);
    expect(clamp(15, 0, 10)).toBe(10);
    expect(clamp(5, 0, 10)).toBe(5);
  });

  it("centra una caja en el lienzo", () => {
    expect(centeredBox({ w: 1000, h: 800 }, 200, 100)).toEqual({ x: 400, y: 350, w: 200, h: 100 });
  });
});

describe("convertPageToCanvas", () => {
  const grid: Page = {
    id: "p1",
    title: "Vieja",
    columns: 2,
    widgets: [
      { id: "a", kind: "label", text: "A", x: 0, y: 0, w: 1, h: 1 },
      { id: "b", kind: "label", text: "B", x: 0, y: 0, w: 1, h: 1 },
      { id: "c", kind: "label", text: "C", x: 0, y: 0, w: 1, h: 1 },
    ],
  };

  it("añade lienzo y reparte los widgets en flujo por columnas", () => {
    const converted = convertPageToCanvas(grid, DEFAULT_CANVAS);
    expect(converted.canvas).toEqual(DEFAULT_CANVAS);

    const cellW = Math.floor(DEFAULT_CANVAS.w / 2);
    // Fila 0: A y B; fila 1: C. La rejilla no guardaba posición real, esto es el punto de partida.
    expect(converted.widgets.map((w) => [w.x, w.y])).toEqual([
      [0, 0],
      [cellW, 0],
      [0, 120],
    ]);
  });

  it("deja intacta una página que ya es de lienzo", () => {
    const canvasPage: Page = { ...grid, canvas: { w: 800, h: 600 } };
    expect(convertPageToCanvas(canvasPage)).toBe(canvasPage);
  });
});

describe("elementSummary", () => {
  it("describe cada tipo de elemento", () => {
    expect(elementSummary({ id: "1", kind: "icon", iconId: "projector", x: 0, y: 0, w: 1, h: 1 })).toContain("projector");
    expect(elementSummary({ id: "2", kind: "image", assetId: "a", fit: "contain", x: 0, y: 0, w: 1, h: 1 })).toBe(
      "imagen",
    );
    expect(
      elementSummary({
        id: "3",
        kind: "button",
        label: "Encender",
        ref: { serverId: "s", deviceId: "d" },
        command: "on",
        x: 0,
        y: 0,
        w: 1,
        h: 1,
      }),
    ).toContain("Encender");
  });
});
