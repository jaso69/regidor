import type { MatrixWidget, StatusSnapshot, StepResult } from "@jaso-panel/shared";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Matrix } from "./Matrix.js";
import { inputColor, matrixFit, matrixHeight } from "./matrix.js";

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

  const withCovers: MatrixWidget = { ...widget, covers: points("blank", "Salida", 3) };
  const covered = (on: number[], at = 1): StatusSnapshot => {
    const base = snap([1, 2, 3], at);
    return { ...base, status: { ...base.status, ...Object.fromEntries([1, 2, 3].flatMap((n) => [[`blank${n}_on`, on.includes(n)], [`blank${n}_off`, !on.includes(n)]])) } } as StatusSnapshot;
  };
  const coverView = (send: (c: string[]) => Promise<StepResult[]>, snapshot?: StatusSnapshot) => <Matrix widget={withCovers} width={1200} height={600} disabled={false} snapshot={snapshot} send={send} />;
  const cover = (n: number) => within(screen.getByRole("region", { name: "Tapar imagen" })).getByRole("button", { name: new RegExp(`^Salida ${n}`) });

  it("tapar va aparte: pulsado tapa la salida, sin Enter, y otra vez la enseña", async () => {
    const send = vi.fn(ok);
    const { rerender } = render(coverView(send, covered([2])));
    const state = () => [1, 2, 3].map((n) => cover(n).getAttribute("aria-pressed"));
    expect(state()).toEqual(["false", "true", "false"]);
    expect(output(2).className).toContain("covered");
    await act(async () => press(cover(1)));
    expect(send).toHaveBeenLastCalledWith(["blank1_on"]);
    expect(state()).toEqual(["true", "true", "false"]);
    rerender(coverView(send, covered([1, 2], 2)));
    await act(async () => press(cover(2)));
    expect(send).toHaveBeenLastCalledWith(["blank2_off"]);
    rerender(coverView(send, covered([1], 3)));
    expect(state()).toEqual(["true", "false", "false"]);
    expect(output(1).textContent).toContain("Entrada 1");
    expect(enter()).toHaveProperty("disabled", true);
    // Si alguien la destapa en el equipo, también se ve.
    rerender(coverView(send, covered([], 4)));
    expect(state()).toEqual(["false", "false", "false"]);
  });

  it("si tapar falla se queda como estaba; si el equipo no dice nada, vale lo mandado", async () => {
    const { rerender } = render(coverView(async () => [{ step: 0, ok: false, error: { kind: "device_error", message: "No contesta", retryable: true } }], covered([])));
    await act(async () => press(cover(3)));
    expect(cover(3).getAttribute("aria-pressed")).toBe("false");
    expect(screen.getByRole("alert").textContent).toBe("Salida 3: No contesta");
    const send = vi.fn(ok);
    rerender(coverView(send, undefined));
    await act(async () => press(cover(3)));
    await act(async () => press(cover(3)));
    expect(send.mock.calls).toEqual([[["blank3_on"]], [["blank3_off"]]]);
  });
});

describe("el reparto de una matriz", () => {
  it("de 16 por 16: entradas y salidas al lado, en cuadros grandes", () => {
    expect(matrixFit(1200, 680, [16, 16])).toMatchObject({ rows: [[0, 1]], cols: [4, 4] });
    expect(matrixFit(1200, 680, [16, 16]).cell).toBeGreaterThan(110);
  });

  it("cabe siempre en su caja, y el botón nunca es pequeño para el dedo", () => {
    for (const [w, h] of [[1200, 680], [740, 1150], [340, 700], [800, 260]] as const) {
      for (const sizes of [[2, 2], [4, 2], [8, 8], [16, 16], [32, 16], [9, 3], [8, 16, 16], [16, 16, 16], [4, 4, 1]]) {
        const tall = matrixHeight(w, h, sizes);
        const fit = matrixFit(w, tall, sizes);
        const note = `${w}x${h} ${sizes.join("x")}`;
        expect(fit.cell, note).toBeGreaterThanOrEqual(68);
        expect(fit.width, note).toBeLessThanOrEqual(w);
        expect(fit.height, note).toBeLessThanOrEqual(tall);
        expect(fit.rows.flat(), note).toEqual(sizes.map((_, i) => i));
      }
    }
  });
});
