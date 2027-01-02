import type { DeviceControl, Page, Widget } from "@jaso-panel/shared";
import { describe, expect, it } from "vitest";
import { toggleSave } from "../editor/edit.js";
import { generateLayout } from "../editor/generate.js";
import { adaptPage, drawnNotes } from "./adapt.js";

const button = (command: string, more: Partial<DeviceControl> = {}): DeviceControl => ({ command, label: command, kind: "button", ...more });
const page = (controls: DeviceControl[], id = "mesa") =>
  generateLayout("A", [{ serverId: "s", device: { id, driver: "x", host: "", port: 0, commands: controls.map((c) => c.command), controls } }]).pages[0]!;
const numbers = [1, 2, 3, 4, 5];
const scenes = numbers.map((n) => button(`scene_${n}`, { save: `scene_${n}_save` }));
const fixed = numbers.map((n) => button(`preset_${n}`));
const shots = numbers.map((n) => button(`preset_${n}`, { hold: `preset_${n}_save` }));
const power = [button("power_on"), button("power_off")];
const withSave = (p: Page, commands: string[]): Page => ({
  ...p, widgets: p.widgets.map((w): Widget => (w.kind === "button" && commands.includes(w.command) ? toggleSave(w, scenes.find((c) => c.command === w.command)!, true) : w)),
});
const SCREENS = [[1280, 800], [800, 1280], [390, 844], [844, 380]] as const;

describe("la indicación de debajo de los presets", () => {
  it.each([
    ["una cámara", page([...shots, ...power]), "Toca para cargar · Mantén 2 s para guardar"],
    ["un equipo que no los graba", page([...fixed, ...power]), "Toca para cargar · No se pueden guardar"],
    ["una mesa sin activarlo", page([...scenes, ...power]), "Toca para cargar · No se pueden guardar"],
    ["una mesa con todos activados", withSave(page([...scenes, ...power]), scenes.map((c) => c.command)), "Toca para cargar · Mantén 4 s para guardar"],
    ["una mesa con uno activado", withSave(page([...scenes, ...power]), ["scene_2"]), "Toca para cargar · Mantén 4 s para guardar solo scene_2"],
  ])("%s", (_, p, text) => {
    expect(drawnNotes(p).map((n) => n.text)).toEqual([text]);
    for (const [w, h] of SCREENS) {
      const { notes, boxes } = adaptPage(p, w, h)!;
      expect(notes.map((n) => n.text)).toEqual([text]);
      const box = notes[0]!.box;
      for (const x of p.widgets) {
        const b = boxes.get(x.id)!;
        // Debajo de todos los presets, encima de lo demás, y sin pisar nada.
        if (x.kind === "button" && /^(preset|scene)/.test(x.command)) expect(b.y + b.h).toBeLessThanOrEqual(box.y);
        else if (x.kind === "button") expect(b.y).toBeGreaterThanOrEqual(box.y + box.h);
      }
    }
  });

  it("la que se ponía encima, en los mandos ya hechos, deja de salir en la tablet", () => {
    const p = page(shots);
    const title = p.widgets.find((w) => w.kind === "label" && w.text === "Mesa")!;
    const moved = p.widgets.map((w) => (w.y > title.y ? { ...w, y: w.y + 32 } : w));
    const old: Widget = { id: "vieja", kind: "label", text: "Presets: toca para ir, mantén 2 s para guardar", x: title.x, y: title.y + 56, w: title.w, h: 20, style: { fontSize: 14 } };
    const a = adaptPage({ ...p, widgets: [...moved, old] }, 1280, 800)!;
    expect(a.boxes.has("vieja")).toBe(false);
    expect(a.notes).toHaveLength(1);
  });

  it("sin presets no hay nada", () => {
    expect(drawnNotes(page(power))).toEqual([]);
    expect(adaptPage(page(power), 1280, 800)!.notes).toEqual([]);
  });
});
