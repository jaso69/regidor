import { layoutSchema, type DeviceControl, type Widget } from "@jaso-panel/shared";
import { describe, expect, it } from "vitest";
import { DEFAULT_CANVAS } from "./canvas.js";
import { deviceTitle, generateLayout, type RoomDevice } from "./generate.js";

const button = (command: string, label = command): DeviceControl => ({ command, label, kind: "button" });
const device = (id: string, controls: DeviceControl[]): RoomDevice => ({
  serverId: "s",
  device: { id, driver: "x", host: "h", port: 1, commands: controls.map((c) => c.command), controls },
});
const power = [button("power_on", "Encender"), button("power_off", "Apagar")];
const many = (n: number) => Array.from({ length: n }, (_, i) => button(`c${i}`));

const overlap = (a: Widget, b: Widget) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;

describe("mando generado", () => {
  it("es válido, cabe en el lienzo y nada se pisa, con pocos o con muchos equipos", () => {
    for (const n of [0, 1, 2, 3, 7, 20]) {
      const devices = Array.from({ length: n }, (_, i) =>
        device(`equipo-${i}`, [...power, ...many(i % 9), { command: "v", label: "Volumen", kind: "slider", max: 100, step: 1 }]),
      );
      const layout = layoutSchema.parse(generateLayout("Aula 3", devices));
      const refs = new Set<string>();
      for (const page of layout.pages) {
        expect(page.widgets.length).toBeGreaterThan(0);
        page.widgets.forEach((w, i) => {
          expect(w.x + w.w).toBeLessThanOrEqual(DEFAULT_CANVAS.w);
          expect(w.y + w.h).toBeLessThanOrEqual(DEFAULT_CANVAS.h);
          if (w.kind === "button") refs.add(w.ref.deviceId);
          for (const other of page.widgets.slice(i + 1)) expect(overlap(w, other)).toBe(false);
        });
      }
      expect(refs.size).toBe(n);
    }
  });

  it("«Encender todo» y «Apagar todo» solo si hay más de uno, y apagar pregunta", () => {
    const macros = (devices: RoomDevice[]) => generateLayout("A", devices).pages[0]!.widgets.filter((w) => w.kind === "macro");
    expect(macros([device("a", power)])).toEqual([]);
    const [on, off] = macros([device("a", power), device("luz", [button("on"), button("off")]), device("tela", [button("up")])]);
    expect(on!.steps.map((s) => `${s.ref.deviceId} ${s.command}`)).toEqual(["a power_on", "luz on"]);
    expect(off!.steps).toHaveLength(2);
    expect(on!.confirm).toBeUndefined();
    expect(off!.confirm).toBeTruthy();
  });

  it("con un jaso-rc que no publica los controles, usa los comandos", () => {
    const entry: RoomDevice = { serverId: "s", device: { id: "a", driver: "x", host: "h", port: 1, commands: ["power_on"] } };
    expect(generateLayout("A", [entry]).pages[0]!.widgets.find((w) => w.kind === "button")).toMatchObject({ label: "power_on" });
  });

  it("una matriz es un bloque por salida, y sus botones saben cuál está puesto", () => {
    const cross = (o: number, i: number, group: string): DeviceControl => ({ command: `out${o}_in${i}`, label: `Entrada ${i}`, kind: "button", statusKey: `out${o}_in${i}`, group });
    const { pages } = generateLayout("A", [device("matriz", [cross(1, 1, "Pantalla"), cross(1, 2, "Pantalla"), cross(2, 1, "Salida 2"), button("preset_1", "Preset 1")])]);
    const widgets = pages.flatMap((p) => p.widgets);
    expect(widgets.filter((w) => w.kind === "label").map((w) => w.text)).toEqual(["A", "Pantalla", "Matriz · Salida 2", "Matriz"]);
    expect(widgets.find((w) => w.kind === "button")).toMatchObject({ command: "out1_in1", statusKey: "out1_in1" });
  });

  it("el nombre del equipo se lee como un nombre", () => {
    expect(deviceTitle("proyector-aula_3")).toBe("Proyector aula 3");
  });
});
