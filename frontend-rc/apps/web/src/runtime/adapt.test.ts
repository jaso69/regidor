import type { DeviceControl, Page } from "@jaso-panel/shared";
import { describe, expect, it } from "vitest";
import { generateLayout, type RoomDevice } from "../editor/generate.js";
import { adaptPage } from "./adapt.js";

const b = (command: string, label = command): DeviceControl => ({ command, label, kind: "button" });
const dev = (id: string, buttons: number, sliders = 0): RoomDevice => {
  const controls = [b("power_on", "Encender"), b("power_off", "Apagar"), ...Array.from({ length: buttons - 2 }, (_, i) => b(`c${i}`, `HDMI ${i}`))];
  for (let i = 0; i < sliders; i++) controls.push({ command: `v${i}`, label: "Volumen", kind: "slider", max: 100, step: 1 });
  return { serverId: "s", device: { id, driver: "x", host: "h", port: 1, commands: controls.map((c) => c.command), controls } };
};
const page = (...devices: RoomDevice[]): Page => generateLayout("Aula", devices).pages[0]!;
const SCREENS = [[390, 760], [390, 844], [360, 640], [844, 380], [600, 960], [960, 600], [1280, 800], [800, 1280], [1920, 1080]] as const;

describe("el mando se recoloca según la pantalla", () => {
  it("todo sale, nada se pisa ni se sale por los lados, y los botones se aciertan", () => {
    for (const devices of [[dev("tv", 9)], [dev("tv", 4, 1), dev("luz", 2, 1)], [dev("a", 8, 2), dev("b", 3), dev("c", 5, 1), dev("d", 2)]]) {
      for (const [w, h] of SCREENS) {
        const p = page(...devices);
        const out = adaptPage(p, w, h)!;
        const boxes = p.widgets.map((x) => ({ ...out.boxes.get(x.id)!, kind: x.kind }));
        for (const [i, a] of boxes.entries()) {
          expect(a.x).toBeGreaterThanOrEqual(0);
          expect(a.x + a.w).toBeLessThanOrEqual(w + 0.01);
          expect(a.y + a.h).toBeLessThanOrEqual(out.height);
          if (a.kind === "button") { expect(a.h).toBeGreaterThanOrEqual(48); expect(a.w).toBeGreaterThanOrEqual(80); }
          for (const c of boxes.slice(i + 1)) expect(a.x + 0.01 < c.x + c.w && c.x + 0.01 < a.x + a.w && a.y + 0.01 < c.y + c.h && c.y + 0.01 < a.y + a.h).toBe(false);
        }
      }
    }
  });

  it("un solo equipo llena un móvil de pie sin desplazarse", () => {
    const p = page(dev("tv", 9));
    const out = adaptPage(p, 390, 760)!;
    expect(out.height).toBe(760);
    const used = Math.max(...[...out.boxes.values()].map((x) => x.y + x.h));
    expect(used).toBeGreaterThan(760 * 0.75);
  });

  it("de pie van uno debajo de otro; apaisado, al lado", () => {
    const p = page(dev("a", 4), dev("b", 4));
    const xs = (w: number, h: number) => new Set(adaptPage(p, w, h)!.titles.map((t) => Math.round(t.box.x))).size;
    expect(xs(390, 844)).toBe(1);
    expect(xs(1280, 800)).toBe(2);
  });

  it("respeta el dibujo si se pide, o si hay cosas encima de otras", () => {
    const p = page(dev("tv", 4));
    expect(adaptPage({ ...p, fixed: true }, 390, 844)).toBeNull();
    const plano = { id: "plano", kind: "image" as const, assetId: "a", fit: "contain" as const, x: 0, y: 0, w: 1280, h: 800 };
    expect(adaptPage({ ...p, widgets: [plano, ...p.widgets] }, 390, 844)).toBeNull();
  });

  it("un fader va como se ha elegido, aunque esté solo o la pantalla sea estrecha", () => {
    const p = page(dev("tv", 4, 2));
    const turned = (orientation: "vertical" | "horizontal"): Page => ({ ...p, widgets: p.widgets.map((w) => (w.kind === "slider" ? { ...w, orientation } : w)) });
    for (const [w, h] of SCREENS) {
      for (const to of ["vertical", "horizontal"] as const) {
        const out = adaptPage(turned(to), w, h)!;
        for (const x of p.widgets.filter((x) => x.kind === "slider")) {
          const box = out.boxes.get(x.id)!;
          expect(box.vertical ?? false).toBe(to === "vertical");
          expect(box.h > box.w, `${w}x${h} ${to}`).toBe(to === "vertical");
          expect(box.x + box.w).toBeLessThanOrEqual(w);
        }
      }
    }
  });

  it("dos equipos pegados, cada uno con su título, no se mezclan", () => {
    const p = page(dev("tv", 6), dev("led", 4, 1));
    const second = p.widgets.filter((w) => "ref" in w ? w.ref.deviceId === "led" : w.kind === "label" && w.text === "Led");
    const edge = Math.max(...p.widgets.filter((w) => "ref" in w && w.ref.deviceId === "tv").map((w) => w.x + w.w));
    const shift = Math.min(...second.map((w) => w.x)) - edge - 12;
    const close: Page = { ...p, widgets: p.widgets.map((w) => (second.includes(w) ? { ...w, x: w.x - shift } : w)) };
    expect(adaptPage(close, 1280, 800)!.titles.map((t) => t.refs.map((r) => r.deviceId))).toEqual([["tv"], ["led"]]);
  });

  describe("una mesa colocada a mano", () => {
    // El mando de verdad que salía partido, con las macros en medio de los canales.
    const macro = (id: string, x: number): Page["widgets"][number] => ({ id, kind: "button", label: id, ref: { serverId: "s", deviceId: "@macros" }, command: id, x, y: 2, w: 183, h: 72 });
    const fader = (id: string, x: number, y: number, w = 92, h = 260): Page["widgets"][number] => ({
      id, kind: "slider", label: id, ref: { serverId: "s", deviceId: "midas" }, command: id, param: "value", min: 0, max: 1, step: 0.005, display: "db", mute: { on: "a", off: "b" }, x, y, w, h,
    });
    const places = [[48, 79], [167, 82], [294, 82], [414, 85], [543, 82], [673, 89], [57, 361], [173, 355], [298, 359], [418, 357], [543, 358], [673, 357]] as const;
    const p: Page = {
      id: "p", title: "Sonido", columns: 6, canvas: { w: 1280, h: 800 },
      widgets: [macro("encender", 788), macro("apagar", 1003), { id: "midas", kind: "label", text: "Midas", x: 40, y: 16, w: 716, h: 44 }, fader("general", 858, 107, 97, 512), ...places.map(([x, y], i) => fader(`c${i + 1}`, x, y))],
    };
    it("es un solo bloque, con los canales en orden y las macros arriba", () => {
      for (const [w, h] of SCREENS) {
        const out = adaptPage(p, w, h)!;
        const order = [...out.boxes].sort(([, a], [, c]) => (Math.abs(a.y - c.y) > 1 ? a.y - c.y : a.x - c.x)).map(([id]) => id);
        expect(order, `${w}x${h}`).toEqual(["encender", "apagar", "midas", ...places.map((_, i) => `c${i + 1}`), "general"]);
        expect(out.titles).toHaveLength(1);
      }
    });
  });
});
