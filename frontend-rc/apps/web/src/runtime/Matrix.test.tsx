import type { MatrixWidget, StatusSnapshot, StepResult } from "@jaso-panel/shared";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Matrix } from "./Matrix.js";
import { inputColor, matrixFit, matrixHeight, MATRIX_GAP } from "./matrix.js";

afterEach(() => { cleanup(); vi.useRealTimers(); });

const points = (key: string, label: string, n: number) => Array.from({ length: n }, (_, i) => ({ key: `${key}${i + 1}`, label: `${label} ${i + 1}` }));
const widget: MatrixWidget = { id: "m", kind: "matrix", ref: { serverId: "s", deviceId: "matriz" }, inputs: points("in", "Entrada", 3), outputs: points("out", "Salida", 3), x: 0, y: 0, w: 900, h: 500 };
/** Lo que dice el equipo: de cada salida, su entrada. */
const snap = (routes: number[], at = 1): StatusSnapshot => ({
  ref: widget.ref, at, status: { reachable: true, ...Object.fromEntries(routes.flatMap((r, o) => [1, 2, 3].map((i) => [`out${o + 1}_in${i}`, i === r]))) },
});
const ok = async (commands: string[]): Promise<StepResult[]> => commands.map((_, step) => ({ step, ok: true, result: {} }));
const view = (send: (c: string[]) => Promise<StepResult[]>, snapshot?: StatusSnapshot) => <Matrix widget={widget} width={900} height={500} disabled={false} snapshot={snapshot} send={send} />;
const input = (n: number) => within(screen.getByRole("region", { name: "Entradas" })).getByRole("button", { name: `Entrada ${n}` });
const output = (n: number) => within(screen.getByRole("region", { name: "Salidas" })).getByRole("button", { name: new RegExp(`^Salida ${n}`) });
const enter = () => screen.getByRole("button", { name: /^Enter/ });
const press = (...buttons: HTMLElement[]) => buttons.forEach((b) => fireEvent.click(b));

describe("una matriz", () => {
  it("una entrada va a varias salidas, y no se manda nada hasta Enter", async () => {
    const send = vi.fn(ok);
    render(view(send, snap([1, 1, 3])));
    expect(enter()).toHaveProperty("disabled", true);
    press(input(2), output(1), output(3));
    expect(send).not.toHaveBeenCalled();
    expect(output(1).className).toContain("pending");
    await act(async () => press(enter()));
    expect(send).toHaveBeenCalledWith(["out1_in2", "out3_in2"]);
    expect(input(2).getAttribute("aria-pressed")).toBe("false");
    expect(output(1).textContent).toContain("Entrada 2");
  });

  it("a cada salida, una sola entrada: la última que se ha tocado", async () => {
    const send = vi.fn(ok);
    render(view(send, snap([1, 1, 1])));
    press(input(2), output(1), output(2), input(3), output(2));
    await act(async () => press(enter()));
    expect(send).toHaveBeenCalledWith(["out1_in2", "out2_in3"]);
  });

  it("volver a tocarla la quita, y Cancelar lo quita todo", () => {
    render(view(ok, snap([1, 1, 1])));
    press(input(2), output(1), output(1));
    expect(output(1).textContent).toContain("Entrada 1");
    press(output(1), output(2), screen.getByRole("button", { name: "Cancelar" }));
    expect(enter()).toHaveProperty("disabled", true);
    expect(output(2).textContent).toContain("Entrada 1");
  });

  it("cada salida lleva el color y el nombre de su entrada, según el equipo", () => {
    const { rerender } = render(view(ok, snap([1, 3, 3])));
    const color = (n: number) => output(n).style.getPropertyValue("--c");
    expect([color(1), color(2), color(3)]).toEqual([inputColor(0), inputColor(2), inputColor(2)]);
    rerender(view(ok, snap([2, 3, 3], 2)));
    expect(color(1)).toBe(inputColor(1));
    expect(new Set(Array.from({ length: 16 }, (_, i) => inputColor(i))).size).toBe(16);
  });

  it("una salida sin entrada elegida no hace nada, y lo dice", () => {
    render(view(ok, snap([1, 1, 1])));
    press(output(1));
    expect(screen.getByRole("alert").textContent).toBe("Toca antes una entrada");
    expect(enter()).toHaveProperty("disabled", true);
  });

  it("lo que falla se queda marcado para volver a probar", async () => {
    render(view(async () => [{ step: 0, ok: true, result: {} }, { step: 1, ok: false, error: { kind: "device_error", message: "No contesta", retryable: true } }], snap([1, 1, 1])));
    press(input(2), output(1), output(2));
    await act(async () => press(enter()));
    expect(screen.getByRole("alert").textContent).toBe("Salida 2: No contesta");
    expect(output(1).className).not.toContain("pending");
    expect(output(2).className).toContain("pending");
  });

  it("si el equipo no lo confirma, vuelve a lo que dice el equipo; si no dice nada, vale lo mandado", async () => {
    vi.useFakeTimers();
    const { rerender } = render(view(ok, snap([1, 1, 1])));
    press(input(2), output(1));
    await act(async () => press(enter()));
    expect(output(1).className).toContain("sending");
    await act(() => vi.advanceTimersByTimeAsync(5000));
    rerender(view(ok, snap([1, 1, 1], 2)));
    await act(() => vi.advanceTimersByTimeAsync(5100));
    expect(output(1).textContent).toContain("Entrada 1");
    expect(screen.getByRole("alert").textContent).toContain("no lo confirma: Salida 1");

    rerender(view(ok, undefined));
    press(input(3), output(2));
    await act(async () => press(enter()));
    await act(() => vi.advanceTimersByTimeAsync(20_000));
    expect(output(2).textContent).toContain("Entrada 3");
  });
});

describe("el reparto de una matriz", () => {
  it("de 16 por 16: entradas y salidas al lado, en cuadros grandes", () => {
    expect(matrixFit(1200, 680, 16, 16)).toMatchObject({ beside: true, inCols: 4, outCols: 4 });
    expect(matrixFit(1200, 680, 16, 16).cell).toBeGreaterThan(110);
  });

  it("cabe siempre en su caja, y el botón nunca es pequeño para el dedo", () => {
    for (const [w, h] of [[1200, 680], [740, 1150], [340, 700], [800, 260]] as const) {
      for (const [i, o] of [[2, 2], [4, 2], [8, 8], [16, 16], [32, 16], [9, 3]] as const) {
        const tall = matrixHeight(w, h, i, o);
        const fit = matrixFit(w, tall, i, o);
        const note = `${w}x${h} ${i}x${o}`;
        expect(fit.cell, note).toBeGreaterThanOrEqual(68);
        expect(fit.width, note).toBeLessThanOrEqual(w);
        expect(fit.height, note).toBeLessThanOrEqual(tall);
        expect(fit.inCols * (fit.cell + MATRIX_GAP), note).toBeLessThanOrEqual(w + MATRIX_GAP);
      }
    }
  });
});
