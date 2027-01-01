import type { Layout, Widget } from "@jaso-panel/shared";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { Runtime } from "./Runtime.js";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const fader = (i: number): Widget => ({
  id: `c${i}`, kind: "slider", label: `Canal ${i}`, ref: { serverId: "s", deviceId: "midas" }, command: `ch${i}`, param: "value", min: 0, max: 1, step: 0.005, display: "db",
  mute: { on: "a", off: "b" }, x: 40 + i * 104, y: 100, w: 92, h: 260,
});
const layout: Layout = { schemaVersion: 2, name: "Sala", pages: [{ id: "p", title: "P", columns: 6, canvas: { w: 1280, h: 800 }, widgets: [1, 2, 3, 4].map(fader) }] };

/** El mando entero, en una pantalla de ese tamaño. */
async function show(width: number, height: number) {
  vi.stubGlobal("ResizeObserver", class {
    constructor(private readonly tell: (e: unknown[]) => void) {}
    observe() { this.tell([{ contentRect: { width, height } }]); }
    disconnect() {}
  });
  vi.stubGlobal("fetch", async (path: string) =>
    path === "/api/panel/stream"
      ? new Response(new ReadableStream({}))
      : new Response(JSON.stringify({ panel: { id: "p", name: "Aula" }, layout, brokenWidgets: [], capabilities: {} }), { headers: { "content-type": "application/json" } }),
  );
  window.localStorage.setItem("jaso-panel.credential", "x");
  render(<QueryClientProvider client={new QueryClient()}><Runtime /></QueryClientProvider>);
  await screen.findAllByRole("slider");
  return () => new Set(screen.getAllByRole("slider").map((s) => s.getAttribute("aria-orientation")));
}

it("los faders dibujados de pie van tumbados donde la pantalla los tumba", async () => {
  const phone = await show(390, 800);
  await waitFor(() => expect(phone()).toEqual(new Set(["horizontal"])));
  cleanup();
  const tablet = await show(1280, 800);
  await waitFor(() => expect(tablet()).toEqual(new Set(["vertical"])));
});
