import type { StatusSnapshot, Widget } from "@jaso-panel/shared";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { faderDb, Strip } from "./Strip.js";

afterEach(cleanup);

const widget = {
  id: "w", kind: "slider", label: "Atril", ref: { serverId: "s", deviceId: "mesa" }, command: "ch5_fader", param: "value", min: 0, max: 1, step: 0.005,
  display: "db", statusKey: "ch5_fader", mute: { on: "ch5_mute_on", off: "ch5_mute_off", statusKey: "ch5_mute" }, x: 0, y: 0, w: 1, h: 1,
} as Extract<Widget, { kind: "slider" }>;
const snap = (status: Record<string, unknown>, at = 1) => ({ ref: widget.ref, at, status }) as unknown as StatusSnapshot;

describe("canal de mesa", () => {
  it("los decibelios son los de la mesa", () => {
    expect([0, 0.0625, 0.25, 0.5, 0.75, 1].map(faderDb)).toEqual(["−∞ dB", "−60 dB", "−30 dB", "−10 dB", "0 dB", "+10 dB"]);
  });

  it("enseña lo que dice la mesa, y si no lo dice no se lo inventa", () => {
    const { rerender } = render(<Strip widget={widget} vertical disabled={false} snapshot={undefined} send={async () => true} />);
    expect(screen.getByText("—")).toBeTruthy();
    rerender(<Strip widget={widget} vertical disabled={false} snapshot={snap({ ch5_fader: 0.75, ch5_mute: true })} send={async () => true} />);
    expect(screen.getByText("0 dB")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Silenciado" })).toBeTruthy();
  });

  it("apoyar el dedo no mueve nada; arrastrar sale desde donde estaba y acaba en el último valor", async () => {
    const sent: unknown[] = [];
    vi.useFakeTimers();
    render(<Strip widget={widget} vertical disabled={false} snapshot={snap({ ch5_fader: 0.5 })} send={async (v) => { sent.push(v); return true; }} />);
    const track = screen.getByRole("slider");
    track.getBoundingClientRect = () => ({ height: 226, width: 60 }) as DOMRect;
    fireEvent.pointerDown(track, { clientY: 100 });
    expect(sent).toEqual([]);
    for (const y of [90, 80, 70, 60]) fireEvent.pointerMove(track, { clientY: y });
    fireEvent.pointerUp(track);
    await act(() => vi.advanceTimersByTimeAsync(500));
    vi.useRealTimers();
    expect(sent).toEqual([0.55, 0.7]);
  });

  it("el silencio manda el contrario de lo que hay", async () => {
    const send = vi.fn(async () => true);
    render(<Strip widget={widget} vertical={false} disabled={false} snapshot={snap({ ch5_mute: true })} send={send} />);
    await act(async () => screen.getByRole("button", { name: "Silenciado" }).click());
    expect(send).toHaveBeenCalledWith(undefined, "unmute");
    expect(screen.getByRole("button", { name: "Silenciar" })).toBeTruthy();
  });

  it("una luz se apaga y se enciende, y si el equipo no dice cómo está vale lo último que se pidió", async () => {
    const light = { ...widget, max: 255, step: 1, display: "percent", statusKey: "g_fader", mute: { on: "g_off", off: "g_on", statusKey: "g_off", light: true } } as typeof widget;
    const send = vi.fn(async () => true);
    const at = (n: number, status = {}) => <Strip widget={light} vertical disabled={false} snapshot={snap(status, n)} send={send} />;
    const { rerender } = render(at(1));
    await act(async () => screen.getByRole("button", { name: "Apagar" }).click());
    expect(send).toHaveBeenLastCalledWith(undefined, "mute");
    rerender(at(2));
    expect(screen.getByText("0%")).toBeTruthy();
    await act(async () => screen.getByRole("button", { name: "Encender" }).click());
    expect(send).toHaveBeenLastCalledWith(undefined, "unmute");
    rerender(at(3, { g_fader: 51, g_off: false }));
    expect(screen.getByText("20%")).toBeTruthy();
  });

  it("un volumen sin silencio se manda al soltar, no mientras se arrastra", () => {
    const sent: unknown[] = [];
    const { mute: _, ...volume } = widget;
    render(<Strip widget={volume} vertical disabled={false} snapshot={snap({ ch5_fader: 0.5 })} send={async (v) => { sent.push(v); return true; }} />);
    const track = screen.getByRole("slider");
    track.getBoundingClientRect = () => ({ height: 226, width: 40 }) as DOMRect;
    fireEvent.pointerDown(track, { clientY: 100 });
    fireEvent.pointerMove(track, { clientY: 80 });
    fireEvent.pointerMove(track, { clientY: 60 });
    expect(sent).toEqual([]);
    fireEvent.pointerUp(track);
    expect(sent).toHaveLength(1);
  });

  it("tumbado, un dedo que pasa para desplazar la lista no lo mueve", () => {
    const send = vi.fn(async () => true);
    render(<Strip widget={widget} vertical={false} disabled={false} snapshot={snap({ ch5_fader: 0.5 })} send={send} />);
    const track = screen.getByRole("slider");
    track.getBoundingClientRect = () => ({ height: 32, width: 226 }) as DOMRect;
    fireEvent.pointerDown(track, { clientX: 100, clientY: 100 });
    fireEvent.pointerMove(track, { clientX: 104, clientY: 60 });
    fireEvent.pointerCancel(track);
    expect(send).not.toHaveBeenCalled();
  });
});
