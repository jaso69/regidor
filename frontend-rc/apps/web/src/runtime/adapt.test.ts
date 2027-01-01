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
});
