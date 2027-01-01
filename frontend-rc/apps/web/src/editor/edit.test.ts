import { layoutSchema, type DeviceControl, type Layout, type MatrixWidget, type Widget } from "@jaso-panel/shared";
import { describe, expect, it } from "vitest";
import { adaptPage } from "../runtime/adapt.js";
import { changeControl, controlOf, addControls, addDevice, addPowerMacros, applyNames, blockUnder, brokenWidgets, goneIn, hasLooseCovers, hasLooseCrosses, isPresent, missingControls, moveToPage, prune, removeDevice, looseWidget, renamedWidgets, renameLayout, toMatrix, turn } from "./edit.js";
import { MACROS } from "../macros.js";
import { controlsOf, deviceBlock, generateLayout, type RoomDevice } from "./generate.js";

const button = (command: string, label = command): DeviceControl => ({ command, label, kind: "button" });
const device = (id: string, controls: DeviceControl[]): RoomDevice => ({
  serverId: "s",
  device: { id, driver: "x", host: "h", port: 1, commands: controls.map((c) => c.command), controls },
});
const power = [button("power_on", "Encender"), button("power_off", "Apagar")];
const many = (n: number) => Array.from({ length: n }, (_, i) => button(`c${i}`));
const slider = (command: string): DeviceControl => ({ command, label: command, kind: "slider", max: 100, step: 1 });
const strip = (i: number): DeviceControl => ({ ...slider(`ch${i}`), mute: { on: `ch${i}_on`, off: `ch${i}_off`, statusKey: `ch${i}_on` } });
const camera = device("camara", [
  ...["ptz_up", "ptz_left", "ptz_home", "ptz_right", "ptz_down", "zoom_in", "zoom_out"].map((c) => ({ ...button(c), release: "stop" })),
  ...Array.from({ length: 6 }, (_, i): DeviceControl => ({ ...button(`preset_${i + 1}`, `Preset ${i + 1}`), hold: `save_${i + 1}` })),
  slider("ptz_speed"), ...power,
]);
const matrix = device("matriz", [1, 2, 3].flatMap((o) => [1, 2, 3, 4].map((i) => ({ ...button(`o${o}i${i}`, `Entrada ${i}`), group: `Pantalla ${o}` }))));
const desk = device("mesa", [...Array.from({ length: 33 }, (_, i) => strip(i)), ...many(12)]);
const room = [device("tv", [...power, ...many(3), slider("vol")]), camera, matrix, desk, device("luz", [button("on"), button("off"), slider("nivel")]), device("tela", many(3))];

const overlap = (a: Widget, b: Widget) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
const widgets = (l: Layout) => l.pages.flatMap((p) => p.widgets);
const texts = (l: Layout) => widgets(l).flatMap((w) => (w.kind === "label" ? [w.text] : []));
/** Válido, dentro del lienzo, sin nada encima de nada, y la tablet lo sabe recolocar. */
function check(layout: Layout, note = "") {
  layoutSchema.parse(layout);
  for (const page of layout.pages) {
    page.widgets.forEach((w, i) => {
      expect(w.x + w.w, note).toBeLessThanOrEqual(page.canvas!.w);
      expect(w.y + w.h, note).toBeLessThanOrEqual(page.canvas!.h);
      for (const o of page.widgets.slice(i + 1)) expect(overlap(w, o), `${note} ${JSON.stringify(w)} ${JSON.stringify(o)}`).toBe(false);
    });
    if (page.widgets.length > 0) expect(adaptPage(page, 1280, 800), note).not.toBeNull();
  }
}

describe("cambiar un mando ya hecho", () => {
  it("un equipo nuevo entra entero, sin pisar nada, en cualquier mando", () => {
    for (let n = 0; n <= room.length; n++) {
      for (const entry of room) {
        const before = generateLayout("A", room.slice(0, n).filter((e) => e !== entry));
        expect(isPresent(before, entry)).toBe(false);
        const { layout, pageIndex } = addDevice(before, 0, entry);
        check(layout, `${entry.device.id} en ${n}`);
        expect(missingControls(layout, entry)).toEqual([]);
        expect(layout.pages[pageIndex]!.widgets.some((w) => "ref" in w && w.ref.deviceId === entry.device.id)).toBe(true);
      }
    }
  });

  it("las opciones nuevas, de una en una o todas, caen junto a las de su equipo", () => {
    for (const entry of room) {
      const all = controlsOf(entry.device);
      for (const keep of [1, 2, 3, Math.ceil(all.length / 2), all.length - 1]) {
        const old = { ...entry, device: { ...entry.device, controls: all.filter((_, i) => (i * 7) % all.length < keep) } };
        const before = generateLayout("A", room.map((e) => (e === entry ? old : e)));
        const missing = missingControls(before, entry);
        expect(missing).toHaveLength(all.length - controlsOf(old.device).length);
        const { layout } = addControls(before, 0, entry, missing);
        check(layout, `${entry.device.id} con ${keep}`);
        expect(missingControls(layout, entry)).toEqual([]);
        // Lo que había sigue ahí.
        const ids = new Set(widgets(layout).map((w) => w.id));
        expect(widgets(before).every((w) => ids.has(w.id))).toBe(true);
      }
    }
  });

  it("una opción tocada se queda en la página que se ve, aunque su equipo esté en otra", () => {
    const base = generateLayout("A", [room[0]!]);
    const two: Layout = { ...base, pages: [...base.pages, { ...generateLayout("B", [desk]).pages[0]!, id: "mesa" }] };
    const { layout, pageIndex } = addControls(two, 0, desk, [controlsOf(desk.device)[0]!], true);
    check(layout);
    expect(pageIndex).toBe(0);
    expect(layout.pages[0]!.widgets.filter((w) => w.kind === "slider" && w.ref.deviceId === "mesa").map((w) => "command" in w && w.command)).toEqual(["ch0"]);
    expect(layout.pages[1]).toEqual(two.pages[1]);
  });

  it("un fader cambia de vertical a horizontal sin salirse", () => {
    const canvas = { w: 1280, h: 800 };
    const w = { ...looseWidget(generateLayout("A", []).pages[0]!, desk, strip(1)), x: 900, y: 740 };
    expect(w.w).toBeGreaterThan(w.h);
    const up = turn(w, "vertical", canvas);
    expect(up.h).toBeGreaterThan(up.w);
    expect(up.y + up.h).toBeLessThanOrEqual(800);
    const back = turn(up, "horizontal", canvas);
    expect(back.w).toBeGreaterThan(back.h);
    expect(back).toMatchObject({ orientation: "horizontal", command: "ch1" });
  });

  it("un canal nuevo de una mesa va de pie, detrás del anterior", () => {
    const mesa = (is: number[]) => device("mesa", is.map(strip));
    const before = generateLayout("A", [mesa([1, 2, 3, 5])]);
    const entry = mesa([1, 2, 3, 4, 5]);
    const { layout } = addControls(before, 0, entry, missingControls(before, entry));
    check(layout);
    const faders = widgets(layout).filter((w) => w.kind === "slider").sort((a, b) => a.y - b.y || a.x - b.x);
    expect(faders.map((w) => w.command)).toEqual(["ch1", "ch2", "ch3", "ch4", "ch5"]);
    expect(new Set(faders.map((w) => `${w.y} ${w.w} ${w.h}`)).size).toBe(1);
  });

  it("un preset nuevo va detrás del anterior, y una entrada, a su pantalla", () => {
    const without = (e: RoomDevice, c: string): RoomDevice => ({ ...e, device: { ...e.device, controls: controlsOf(e.device).filter((x) => x.command !== c) } });
    const order = (l: Layout, e: RoomDevice) => widgets(l).flatMap((w) => (w.kind === "button" && w.ref.deviceId === e.device.id ? [w.command] : []));
    const cam = addControls(generateLayout("A", [without(camera, "preset_4")]), 0, camera, missingControls(generateLayout("A", [without(camera, "preset_4")]), camera)).layout;
    expect(order(cam, camera).indexOf("preset_4")).toBe(order(cam, camera).indexOf("preset_3") + 1);
    const before = generateLayout("A", [without(matrix, "o2i4")]);
    const after = addControls(before, 0, matrix, missingControls(before, matrix)).layout;
    const page = after.pages.find((p) => p.widgets.some((w) => w.kind === "button" && w.command === "o2i4"))!;
    const title = page.widgets.find((w) => w.kind === "label" && w.text === "Pantalla 2")!;
    expect(blockUnder(page, title.id).flatMap((w) => (w.kind === "button" ? [w.command] : []))).toEqual(["o2i1", "o2i2", "o2i3", "o2i4"]);
  });

  it("«Encender todo» incluye al que llega y suelta al que se va", () => {
    const [tv, , , , luz] = room as [RoomDevice, RoomDevice, RoomDevice, RoomDevice, RoomDevice];
    const steps = (l: Layout) => widgets(l).flatMap((w) => (w.kind === "macro" ? [w.steps.map((s) => `${s.ref.deviceId} ${s.command}`).join()] : []));
    const before = generateLayout("A", [tv, camera]);
    const { layout } = addDevice(before, 0, luz);
    expect(steps(layout)).toEqual(["tv power_on,camara power_on,luz on", "tv power_off,camara power_off,luz off"]);
    expect(steps(removeDevice(layout, { serverId: "s", deviceId: "tv" }))).toEqual(["camara power_on,luz on", "camara power_off,luz off"]);
    // Un mando hecho con un solo equipo no los tenía.
    const two = addDevice(generateLayout("A", [tv]), 0, luz).layout;
    expect(steps(two)).toEqual([]);
    const withAll = addPowerMacros(two, [tv, luz]);
    check(withAll.layout);
    expect(withAll.pageIndex).toBe(0);
    expect(steps(withAll.layout)).toEqual(["tv power_on,luz on", "tv power_off,luz off"]);
  });

  it("quitar un equipo se lleva sus títulos y deja lo demás", () => {
    const full = generateLayout("Sala", room);
    let layout = full;
    for (const e of [camera, matrix, desk]) layout = removeDevice(layout, { serverId: "s", deviceId: e.device.id });
    check(layout);
    expect(texts(layout)).toEqual(["Sala", "Tv", "Luz", "Tela"]);
    for (const e of [room[0]!, room[4]!, room[5]!]) expect(missingControls(layout, e)).toEqual([]);
  });

  it("lo que ya no existe se marca y se quita; de quien no contesta, nada", () => {
    const before = generateLayout("A", [room[0]!, camera]);
    const now = { ...camera, device: { ...camera.device, commands: ["ptz_up", "stop", "preset_1", "preset_2", "save_2", "power_on"] } };
    const gone = goneIn({ devices: [now], answered: ["s"], known: ["s"] });
    expect(brokenWidgets(before, gone).size).toBeGreaterThan(5);
    const layout = prune(before, gone);
    layoutSchema.parse(layout);
    expect(brokenWidgets(layout, gone).size).toBe(0);
    const left = widgets(layout).filter((w) => w.kind === "button");
    expect(left.map((w) => w.command)).toEqual(["ptz_up", "preset_1", "preset_2", "power_on"]);
    // El preset 1 sigue llamándose, pero ya no se puede guardar.
    expect([left[1]!.hold, left[2]!.hold?.action.command]).toEqual([undefined, "save_2"]);
    expect(brokenWidgets(before, goneIn({ devices: [], answered: [], known: ["s"] })).size).toBe(0);
  });

  it("los nombres del equipo se ponen solo si se pide", () => {
    const before = generateLayout("A", [camera]);
    const now = { ...camera, device: { ...camera.device, controls: controlsOf(camera.device).map((c) => (c.command === "preset_2" ? { ...c, label: "Pizarra" } : c)) } };
    expect(renamedWidgets(before, now).size).toBe(1);
    const layout = applyNames(before, now);
    expect(renamedWidgets(layout, now).size).toBe(0);
    expect(widgets(layout).find((w) => w.kind === "button" && w.command === "preset_2")).toMatchObject({ label: "Pizarra", hold: { message: "Pizarra guardado" } });
  });

  it("al cambiar el nombre del mando cambia su rótulo, que se escribe letra a letra", () => {
    const typed = ["Aul", "Aula", "Aula 7"].reduce(renameLayout, generateLayout("Au", room.slice(0, 2)));
    expect([typed.name, texts(typed)[0]]).toEqual(["Aula 7", "Aula 7"]);
  });

  it("el que llega va detrás de los que había", () => {
    const { layout } = addDevice(generateLayout("A", [room[0]!, camera]), 0, room[4]!);
    const { titles, boxes } = adaptPage(layout.pages[0]!, 390, 844)!;
    const title = layout.pages[0]!.widgets.find((w) => w.kind === "label" && w.text === "Luz")!;
    expect(boxes.get(title.id)!.y).toBe(Math.max(...titles.map((t) => t.box.y)));
  });

  it("las macros de la sala son un bloque más, el primero, y no se encienden con todo", () => {
    const macros = device(MACROS, [button("encender-sala", "Encender sala"), button("on", "Fiesta")]);
    const layout = generateLayout("A", [room[0]!, room[4]!, macros]);
    check(layout);
    expect(texts(layout)).toEqual(["A", "Macros", "Tv", "Luz"]);
    expect(widgets(layout).find((w) => w.kind === "macro")).toMatchObject({ steps: [{ ref: { deviceId: "tv" } }, { ref: { deviceId: "luz" } }] });
    expect(widgets(layout).find((w) => w.kind === "button")).toMatchObject({ label: "Encender sala", icon: "power", ref: { deviceId: MACROS }, command: "encender-sala" });
  });

  it("con las macros de la sala en lugar de «Encender todo», la cabecera sigue siendo la cabecera", () => {
    const macros = device(MACROS, [button("encender-sala", "Encender sala"), button("apagar-sala", "Apagar sala")]);
    const before = generateLayout("A", [room[0]!, room[4]!]);
    let i = 0;
    const layout: Layout = { ...before, pages: before.pages.map((p) => ({ ...p, widgets: p.widgets.map((w) => (w.kind === "macro" ? changeControl(w, [macros], macros, controlsOf(macros.device)[i++]!) : w)) })) };
    const at = (l: Layout) => [...adaptPage(l.pages[0]!, 1280, 800)!.boxes.values()];
    expect(at(layout)).toEqual(at(before));
    const added = addDevice(layout, 0, camera).layout.pages[0]!;
    const top = Math.min(...added.widgets.filter((w) => w.kind === "button" && w.ref.deviceId === "camara").map((w) => w.y));
    expect(top).toBeGreaterThan(128);
  });

  it("un botón pasa a hacer otra cosa sin moverse, y conserva el nombre que se le puso", () => {
    const macros = device(MACROS, [button("encender-sala", "Encender sala")]);
    const all = [...room, macros];
    const layout = generateLayout("A", [room[0]!, camera, room[4]!]);
    const to = controlsOf(macros.device)[0]!;
    const find = (kind: string, command?: string) => widgets(layout).find((w) => w.kind === kind && (command === undefined || ("command" in w && w.command === command)))!;
    const place = ({ id, x, y, w, h }: Widget) => ({ id, x, y, w, h });

    const own = find("button", "power_on");
    expect(controlOf(own, all)).toMatchObject({ entry: room[0], control: { label: "Encender" } });
    const changed = changeControl(own, all, macros, to);
    expect(changed).toMatchObject({ ...place(own), label: "Encender sala", icon: "power", ref: { deviceId: MACROS }, command: "encender-sala" });
    expect(changeControl({ ...own, label: "Buenos días", icon: "🎉", confirm: "¿Ya?" } as Widget, all, macros, to)).toMatchObject({ label: "Buenos días", icon: "🎉", confirm: "¿Ya?" });
    // «Encender todo» pasa a ser la macro de la sala.
    const macro = find("macro");
    const room1 = changeControl(macro, all, macros, to);
    expect(room1).toMatchObject({ ...place(macro), kind: "button", label: "Encender todo", command: "encender-sala" });
    expect(room1).not.toHaveProperty("steps");
    // De flecha a preset: deja de pararse al soltar y pasa a guardarse al mantener. Y de botón a nivel.
    const arrow = changeControl(find("button", "ptz_up"), all, camera, controlsOf(camera.device).find((c) => c.command === "preset_6")!);
    expect(arrow).toMatchObject({ label: "Preset 6", hold: { action: { command: "save_6" }, message: "Preset 6 guardado" } });
    expect(arrow).not.toHaveProperty("release");
    expect(changeControl(own, all, camera, controlsOf(camera.device).find((c) => c.command === "ptz_speed")!)).toMatchObject({ kind: "slider", max: 100, command: "ptz_speed" });
    for (const w of [changed, room1, arrow]) layoutSchema.parse({ ...layout, pages: [{ ...layout.pages[0]!, widgets: [w] }] });
  });

  it("un bloque pasa entero a otra página", () => {
    const before = generateLayout("A", [room[0]!, room[4]!]);
    const two: Layout = { ...before, pages: [...before.pages, { id: "p2", title: "Otra", columns: 6, canvas: { w: 1280, h: 800 }, widgets: [] }] };
    const title = two.pages[0]!.widgets.find((w) => w.kind === "label" && w.text === "Tv")!;
    const ids = new Set(blockUnder(two.pages[0]!, title.id).map((w) => w.id));
    const { layout, pageIndex } = moveToPage(two, 0, ids, 1);
    check(layout);
    expect(pageIndex).toBe(1);
    expect(layout.pages[1]!.widgets).toHaveLength(7);
    expect(widgets(layout)).toHaveLength(widgets(two).length);
  });

  it("en una página fija el lienzo no crece: lo que no cabe va a otra", () => {
    const base = generateLayout("A", room.slice(0, 1));
    let layout: Layout = { ...base, pages: base.pages.map((p) => ({ ...p, fixed: true })) };
    for (const e of room.slice(1)) layout = addDevice(layout, 0, e).layout;
    expect(layout.pages[0]!.canvas).toEqual({ w: 1280, h: 800 });
    expect(layout.pages.length).toBeGreaterThan(1);
    for (const e of room) expect(missingControls(layout, e)).toEqual([]);
  });
});

describe("una matriz entera", () => {
  const big = (ins: number, outs: number, name = "Entrada") =>
    device("matriz", [
      ...Array.from({ length: outs }, (_, o) => Array.from({ length: ins }, (_, i): DeviceControl => ({ ...button(`out${o + 1}_in${i + 1}`, `${name} ${i + 1}`), group: `Salida ${o + 1}` }))).flat(),
      button("preset_1", "Preset 1"),
    ]);
  const matrices = (l: Layout) => widgets(l).filter((w): w is MatrixWidget => w.kind === "matrix");

  it("es un solo elemento, en un mando nuevo o añadida, con cualquier tamaño", () => {
    for (const [i, o] of [[2, 2], [4, 4], [16, 16], [8, 2], [32, 32]] as const) {
      const entry = big(i, o);
      for (const layout of [generateLayout("A", [entry]), generateLayout("A", [room[0]!, entry]), addDevice(generateLayout("A", room), 0, entry).layout]) {
        check(layout, `${i}x${o}`);
        expect(matrices(layout)).toHaveLength(1);
        expect(matrices(layout)[0]).toMatchObject({ inputs: { length: i }, outputs: { length: o } });
        expect(missingControls(layout, entry)).toEqual([]);
        expect(widgets(layout).filter((w) => w.kind === "button" && w.ref.deviceId === "matriz" && w.command === "preset_1")).toHaveLength(1);
      }
    }
    expect(matrices(generateLayout("A", [big(4, 1)]))).toHaveLength(0);
  });

  it("la tablet le da cuadros grandes, en cualquier pantalla", () => {
    const page = generateLayout("A", [big(16, 16)]).pages.find((p) => p.widgets.some((w) => w.kind === "matrix"))!;
    for (const [w, h] of [[1280, 800], [800, 1280], [390, 844], [844, 380]] as const) {
      const box = adaptPage(page, w, h)!.boxes.get(page.widgets.find((x) => x.kind === "matrix")!.id)!;
      expect(box.x + box.w).toBeLessThanOrEqual(w);
      expect(box.h).toBeGreaterThan(300);
    }
  });

  it("una entrada nueva entra en la que hay, y una que ya no existe sale", () => {
    const { layout } = addDevice(generateLayout("A", [room[0]!]), 0, big(4, 4));
    const missing = missingControls(layout, big(5, 4));
    expect(missing).toHaveLength(4);
    const more = addControls(layout, 0, big(5, 4), missing).layout;
    check(more);
    expect(matrices(more)).toHaveLength(1);
    expect(matrices(more)[0]!.inputs).toHaveLength(5);
    const known = (entry: RoomDevice) => goneIn({ devices: [room[0]!, entry], answered: ["s"], known: ["s"] });
    expect(matrices(prune(more, known(big(5, 2))))[0]).toMatchObject({ inputs: { length: 5 }, outputs: { length: 2 } });
    expect(matrices(prune(more, known(big(3, 4))))[0]).toMatchObject({ inputs: { length: 3 }, outputs: { length: 4 } });
    expect(matrices(prune(more, known(device("matriz", []))))).toHaveLength(0);
  });

  /** Una Extron con «Tapar imagen» en `n` salidas. */
  const extron = (ins: number, outs: number, n: number) => {
    const base = controlsOf(big(ins, outs).device);
    const covers = Array.from({ length: n }, (_, k) => [["on", "Tapar imagen"], ["off", "Mostrar imagen"]].map(([to, label]): DeviceControl => ({ ...button(`blank${k + 1}_${to}`, label), group: `Salida ${k + 1}` }))).flat();
    return device("matriz", [...base.slice(0, -1), ...covers, base.at(-1)!]);
  };

  it("tapar la imagen va dentro, con un botón por salida", () => {
    for (const [i, o, n] of [[8, 16, 16], [16, 16, 16], [4, 4, 1], [2, 2, 2]] as const) {
      const entry = extron(i, o, n);
      for (const layout of [generateLayout("A", [entry]), generateLayout("A", [room[0]!, entry]), addDevice(generateLayout("A", room), 0, entry).layout]) {
        check(layout, `${i}x${o}x${n}`);
        expect(matrices(layout).map((m) => m.covers?.length)).toEqual([n]);
        expect(missingControls(layout, entry)).toEqual([]);
        expect(hasLooseCrosses(layout, entry)).toBe(false);
        expect(widgets(layout).filter((w) => w.kind === "button" && w.command.startsWith("blank"))).toEqual([]);
      }
    }
  });

  it("si se marca después entra en la matriz, con su título; si estaba en botones sueltos, los recoge", () => {
    const entry = extron(8, 16, 16);
    const plain = addDevice(generateLayout("A", [room[0]!]), 0, big(8, 16)).layout;
    const named = { ...plain, pages: plain.pages.map((p) => ({ ...p, widgets: p.widgets.map((w) => (w.kind === "label" && w.text === "Matriz" ? { ...w, text: "Matriz del aula" } : w)) })) };
    const later = addControls(named, 0, entry, missingControls(named, entry)).layout;
    check(later);
    expect(matrices(later).map((m) => m.covers?.length)).toEqual([16]);
    expect(texts(later)).toContain("Matriz del aula");

    const loose = [...Array(16).keys()].map((k) => deviceBlock(entry, 270, controlsOf(entry.device).filter((c) => c.command.startsWith(`blank${k + 1}_`)), `Matriz · Salida ${k + 1}`).widgets.map((w) => ({ ...w, x: w.x + 40 + (k % 4) * 300, y: w.y + 40 + Math.floor(k / 4) * 170 })));
    const old: Layout = { ...named, pages: [...named.pages, { ...named.pages[0]!, id: "sueltos", title: "Página 9", widgets: loose.flat() }] };
    expect(hasLooseCovers(old, entry)).toBe(true);
    const { layout, pageIndex } = toMatrix(old, entry);
    check(layout);
    expect(layout.pages).toHaveLength(named.pages.length);
    expect(layout.pages[pageIndex]!.widgets.some((w) => w.kind === "matrix")).toBe(true);
    expect(matrices(layout).map((m) => m.covers?.length)).toEqual([16]);
    expect(hasLooseCrosses(layout, entry)).toBe(false);
    expect(texts(layout).filter((t) => t.startsWith("Matriz"))).toEqual(["Matriz · más", "Matriz del aula"]);
  });

  it("una salida que ya no se puede tapar sale de ahí, y lo demás se queda", () => {
    const layout = generateLayout("A", [extron(4, 4, 4)]);
    const known = (entry: RoomDevice) => goneIn({ devices: [entry], answered: ["s"], known: ["s"] });
    expect(matrices(prune(layout, known(extron(4, 4, 2))))[0]).toMatchObject({ outputs: { length: 4 }, covers: { length: 2 } });
    expect(matrices(prune(layout, known(big(4, 4))))[0]!.covers).toBeUndefined();
  });

  it("toma los nombres del equipo", () => {
    const { layout } = addDevice(generateLayout("A", [room[0]!]), 0, big(4, 4));
    expect(renamedWidgets(layout, big(4, 4)).size).toBe(0);
    expect(renamedWidgets(layout, big(4, 4, "PC")).size).toBe(1);
    expect(matrices(applyNames(layout, big(4, 4, "PC")))[0]!.inputs[1]!.label).toBe("PC 2");
  });

  it("un cruce suelto sigue siendo un botón", () => {
    const entry = big(4, 4);
    const { layout } = addControls(generateLayout("A", [room[0]!]), 0, entry, [controlsOf(entry.device)[0]!]);
    expect(matrices(layout)).toHaveLength(0);
    expect(widgets(layout).filter((w) => w.kind === "button" && w.command === "out1_in1")).toHaveLength(1);
    expect(hasLooseCrosses(layout, entry)).toBe(false);
  });

  it("la que estaba con un botón por cruce se cambia por la matriz, y las páginas vacías sobran", () => {
    const entry = big(16, 16);
    const before = generateLayout("A", [room[0]!]);
    const old: Layout = { ...before, pages: [...before.pages] };
    for (let p = 0; p < 4; p++) {
      const blocks = [0, 1, 2].flatMap((k) => {
        const controls = controlsOf(entry.device).filter((c) => c.group === `Salida ${p * 3 + k + 1}`);
        return deviceBlock(entry, 378, controls, `Matriz · Salida ${p * 3 + k + 1}`).widgets.map((w) => ({ ...w, x: w.x + 40 + k * 410, y: w.y + 40 }));
      });
      old.pages.push({ ...before.pages[0]!, id: `m${p}`, title: p === 0 ? "Matriz Video" : `Página ${p}`, widgets: blocks });
    }
    expect(hasLooseCrosses(old, entry)).toBe(true);
    const { layout, pageIndex } = toMatrix(old, entry);
    check(layout);
    expect(layout.pages).toHaveLength(before.pages.length + 1);
    expect(layout.pages[pageIndex]!.title).toBe("Matriz Video");
    expect(matrices(layout)).toHaveLength(1);
    expect(hasLooseCrosses(layout, entry)).toBe(false);
    expect(texts(layout).filter((t) => t.includes("Salida"))).toEqual([]);
  });
});
