import { layoutSchema, type DeviceControl, type Widget } from "@jaso-panel/shared";
import { describe, expect, it } from "vitest";
import { DEFAULT_CANVAS } from "./canvas.js";
import { adaptPage } from "../runtime/adapt.js";
import { toggleSave } from "./edit.js";
import { controlWidget, deviceTitle, generateLayout, type RoomDevice } from "./generate.js";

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

describe("una cámara", () => {
  const arrow = (command: string, release: string): DeviceControl => ({ command, label: command, kind: "button", release });
  const camera = device("camara", [
    ...["ptz_up", "ptz_left", "ptz_right", "ptz_down"].map((c) => arrow(c, "ptz_stop")), button("ptz_home", "Centro"),
    arrow("zoom_in", "zoom_stop"), arrow("zoom_out", "zoom_stop"),
    ...Array.from({ length: 8 }, (_, i): DeviceControl => ({ command: `preset_${i + 1}`, label: `Preset ${i + 1}`, kind: "button", hold: `preset_${i + 1}_save` })),
    { command: "ptz_speed", label: "Velocidad", kind: "slider", min: 1, max: 10, step: 1 }, ...power,
  ]);

  it("lleva sus flechas en cruz, que paran al soltar, y los presets se guardan al mantener", () => {
    const page = layoutSchema.parse(generateLayout("A", [camera, device("tv", power)])).pages[0]!;
    page.widgets.forEach((w, i) => page.widgets.slice(i + 1).forEach((o) => expect(overlap(w, o), `${JSON.stringify(w)} ${JSON.stringify(o)}`).toBe(false)));
    for (const [w, h] of [[1280, 800], [800, 1280], [390, 844], [844, 380]] as const) {
      const { boxes } = adaptPage(page, w, h)!;
      const at = (command: string) => boxes.get(page.widgets.find((x) => x.kind === "button" && x.command === command)!.id)!;
      expect(at("ptz_left").x).toBeLessThan(at("ptz_up").x);
      expect(at("ptz_right").x).toBeGreaterThan(at("ptz_up").x);
      expect(at("ptz_up").y).toBeLessThan(at("ptz_left").y);
      expect(at("ptz_down").y).toBeGreaterThan(at("ptz_left").y);
      expect(at("zoom_in").x).toBeGreaterThan(at("ptz_right").x);
      for (const c of ["ptz_up", "ptz_left", "zoom_in"]) expect(Math.min(at(c).w, at(c).h)).toBeGreaterThanOrEqual(44);
      const all = [...boxes.values()];
      all.forEach((a, i) => all.slice(i + 1).forEach((b) => expect(a.x + 1 < b.x + b.w && b.x + 1 < a.x + a.w && a.y + 1 < b.y + b.h && b.y + 1 < a.y + a.h).toBe(false)));
    }
    expect(page.widgets.find((w) => w.kind === "button" && w.command === "ptz_up")).toMatchObject({ icon: "up", release: { command: "ptz_stop" } });
    expect(page.widgets.find((w) => w.kind === "button" && w.command === "preset_2")).toMatchObject({ hold: { message: "Preset 2 guardado", action: { command: "preset_2_save" } } });
  });
});

describe("una mesa", () => {
  const strip = (i: number): DeviceControl => ({
    command: `ch${i}_fader`, label: `Canal ${i}`, kind: "slider", max: 1, step: 0.005, display: "db", mute: { on: `ch${i}_mute_on`, off: `ch${i}_mute_off`, statusKey: `ch${i}_mute` },
  });
  const strips = (n: number) => Array.from({ length: n }, (_, i) => strip(i));
  const faders = (page: { widgets: Widget[] }) => page.widgets.filter((w) => w.kind === "slider");

  it("cuatro luces caben de pie en una columna, y el equipo siguiente va al lado", () => {
    const [page] = generateLayout("A", [device("tv", many(4)), device("luces", strips(4)), device("tele", many(4))]).pages;
    const xs = (id: string) => page!.widgets.filter((w) => "ref" in w && w.ref?.deviceId === id).map((w) => [w.x, w.x + w.w, w.y] as const);
    const lights = xs("luces");
    expect(new Set(lights.map((b) => b[2])).size).toBe(1);
    expect(Math.max(...lights.map((b) => b[1])) - Math.min(...lights.map((b) => b[0]))).toBeLessThanOrEqual(378);
    expect(Math.min(...xs("tele").map((b) => b[2]))).toBe(lights[0]![2]);
  });

  it("sus faders salen de pie, en filas parejas, con otros equipos o sin ellos", () => {
    for (const n of [3, 5, 11, 13, 16, 33]) {
      for (const others of [[], [device("tv", power), device("luz", many(6))]]) {
        for (const extra of [0, 4]) {
          const layout = layoutSchema.parse(generateLayout("A", [...others, device("midas", [...strips(n), ...many(extra)])]));
          expect(layout.pages.flatMap(faders)).toHaveLength(n);
          for (const page of layout.pages) {
            for (const w of faders(page)) expect(w.h, `${n} ${extra}`).toBeGreaterThan(w.w);
            page.widgets.forEach((w, i) => {
              expect(w.x + w.w).toBeLessThanOrEqual(DEFAULT_CANVAS.w);
              expect(w.y + w.h).toBeLessThanOrEqual(DEFAULT_CANVAS.h);
              for (const o of page.widgets.slice(i + 1)) expect(overlap(w, o)).toBe(false);
            });
            expect(adaptPage(page, 1280, 800)).not.toBeNull();
          }
        }
      }
    }
    const rows = new Set(faders(generateLayout("A", [device("midas", strips(13))]).pages[0]!).map((w) => w.y));
    expect(rows.size).toBe(2);
  });

  it("con uno o dos, tumbados", () => {
    for (const w of faders(generateLayout("A", [device("midas", strips(2))]).pages[0]!)) expect(w.w).toBeGreaterThan(w.h);
  });
});

describe("grabar al mantener pulsado", () => {
  const box = { x: 0, y: 0, w: 180, h: 72 };
  const scene: DeviceControl = { ...button("scene_7", "Escena 7"), save: "scene_7_save" };
  const shot: DeviceControl = { ...button("preset_1", "Preset 1"), hold: "preset_1_save" };

  it("fuera de las cámaras no va puesto, y al activarlo son 4 segundos y pregunta", () => {
    const w = controlWidget(device("mesa", [scene]), scene, box);
    expect(w).not.toHaveProperty("hold");
    const on = toggleSave(w, scene, true);
    expect(on).toMatchObject({ hold: { ms: 4000, ask: true, action: { command: "scene_7_save" } } });
    expect(toggleSave(on, scene, false)).not.toHaveProperty("hold");
  });

  it("en una cámara sigue puesto, a los 2 segundos y sin preguntar, y se puede volver a poner", () => {
    const w = controlWidget(device("camara", [shot]), shot, box);
    expect(w).toMatchObject({ hold: { message: "Preset 1 guardado", action: { command: "preset_1_save" } } });
    expect(toggleSave(toggleSave(w, shot, false), shot, true)).toEqual(w);
  });
});
