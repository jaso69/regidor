import { describe, expect, it } from "vitest";
import {
  LAYOUT_SCHEMA_VERSION,
  assetIdsOf,
  commandRefsOf,
  deviceRefsOf,
  gestureActionOf,
  holdMsOf,
  layoutSchema,
  upgradeLayout,
  type Layout,
} from "./layout.js";

const at = { x: 0, y: 0, w: 1, h: 1 };

const layout: Layout = {
  schemaVersion: LAYOUT_SCHEMA_VERSION,
  name: "Aula 3",
  pages: [
    {
      id: "p1",
      title: "Principal",
      columns: 6,
      widgets: [
        { ...at, id: "b1", kind: "button", label: "Encender", ref: { serverId: "s1", deviceId: "proy" }, command: "power_on" },
        { ...at, id: "b2", kind: "button", label: "Apagar", ref: { serverId: "s1", deviceId: "proy" }, command: "power_off" },
        { ...at, id: "s1", kind: "status", ref: { serverId: "s1", deviceId: "proy" } },
        {
          ...at,
          id: "sl",
          kind: "slider",
          label: "Luz",
          ref: { serverId: "s1", deviceId: "luz" },
          command: "level",
          param: "value",
          min: 0,
          max: 254,
          step: 1,
          display: "percent",
        },
        {
          ...at,
          id: "m1",
          kind: "macro",
          label: "Apagar sala",
          steps: [
            { ref: { serverId: "s1", deviceId: "proy" }, command: "power_off" },
            { ref: { serverId: "s2", deviceId: "pantalla" }, command: "off", delayMs: 2000 },
          ],
        },
      ],
    },
  ],
};

describe("esquema", () => {
  it("valida un layout completo", () => {
    expect(layoutSchema.safeParse(layout).success).toBe(true);
  });

  it("rechaza un slider con el rango del revés", () => {
    const roto = structuredClone(layout);
    const slider = roto.pages[0]!.widgets[3]!;
    if (slider.kind !== "slider") throw new Error("el fixture cambió");
    slider.min = 254;
    slider.max = 0;

    expect(layoutSchema.safeParse(roto).success).toBe(false);
  });

  it("rechaza una macro sin pasos", () => {
    const roto = structuredClone(layout);
    const macro = roto.pages[0]!.widgets[4]!;
    if (macro.kind !== "macro") throw new Error("el fixture cambió");
    macro.steps = [];

    expect(layoutSchema.safeParse(roto).success).toBe(false);
  });
});

describe("deviceRefsOf", () => {
  it("recoge los equipos de todos los widgets, sin repetir, macros incluidas", () => {
    expect(deviceRefsOf(layout)).toEqual([
      { serverId: "s1", deviceId: "proy" },
      { serverId: "s1", deviceId: "luz" },
      { serverId: "s2", deviceId: "pantalla" },
    ]);
  });
});

describe("commandRefsOf", () => {
  it("recoge cada par (equipo, comando) ejecutable", () => {
    expect(commandRefsOf(layout)).toEqual([
      { ref: { serverId: "s1", deviceId: "proy" }, command: "power_on" },
      { ref: { serverId: "s1", deviceId: "proy" }, command: "power_off" },
      { ref: { serverId: "s1", deviceId: "luz" }, command: "level" },
      { ref: { serverId: "s2", deviceId: "pantalla" }, command: "off" },
    ]);
  });

  it("no incluye los equipos que solo se observan", () => {
    const soloEstado: Layout = {
      schemaVersion: LAYOUT_SCHEMA_VERSION,
      name: "Cartelera",
      pages: [
        {
          id: "p1",
          title: "Estado",
          columns: 6,
          widgets: [{ ...at, id: "s1", kind: "status", ref: { serverId: "s1", deviceId: "proy" } }],
        },
      ],
    };

    // Un panel de solo estado no autoriza ningún comando: es la lista blanca del servidor.
    expect(commandRefsOf(soloEstado)).toEqual([]);
    expect(deviceRefsOf(soloEstado)).toHaveLength(1);
  });
});

// v2: cualquier elemento presentacional puede llevar un `action`. La autorización, el sondeo y
// la validación tienen que verlo igual que el enlace plano de un botón.
describe("action en elementos presentacionales (v2)", () => {
  const conAction: Layout = {
    schemaVersion: LAYOUT_SCHEMA_VERSION,
    name: "Aula libre",
    pages: [
      {
        id: "p1",
        title: "Lienzo",
        columns: 6,
        canvas: { w: 1280, h: 800 },
        background: { kind: "image", assetId: "bg1", fit: "cover" },
        widgets: [
          // Un icono que apaga el proyector: elemento presentacional + action.
          {
            ...at,
            id: "ic1",
            kind: "icon",
            iconId: "projector",
            action: { ref: { serverId: "s1", deviceId: "proy" }, command: "power_off" },
          },
          // Una imagen que además dispara un comando.
          {
            ...at,
            id: "im1",
            kind: "image",
            assetId: "logo1",
            action: { ref: { serverId: "s2", deviceId: "pantalla" }, command: "down" },
          },
          // Una etiqueta puramente decorativa: no autoriza ni sondea nada.
          { ...at, id: "lb1", kind: "label", text: "Aula 3" },
        ],
      },
    ],
  };

  it("valida un layout de lienzo con fondo, elementos nuevos y action", () => {
    expect(layoutSchema.safeParse(conAction).success).toBe(true);
  });

  it("un action cuenta para el sondeo y la autorización; un elemento decorativo no", () => {
    expect(deviceRefsOf(conAction)).toEqual([
      { serverId: "s1", deviceId: "proy" },
      { serverId: "s2", deviceId: "pantalla" },
    ]);
    expect(commandRefsOf(conAction)).toEqual([
      { ref: { serverId: "s1", deviceId: "proy" }, command: "power_off" },
      { ref: { serverId: "s2", deviceId: "pantalla" }, command: "down" },
    ]);
  });

  it("assetIdsOf recoge el fondo imagen y los elementos image", () => {
    expect(assetIdsOf(conAction).sort()).toEqual(["bg1", "logo1"]);
  });
});

// Mantener y soltar: los presets de una cámara se graban manteniendo pulsado, y el movimiento
// PTZ se para al soltar. Son comandos como cualquier otro y la autorización tiene que verlos.
describe("gestos: mantener y soltar", () => {
  const cam = { serverId: "s1", deviceId: "cam" };
  const conGestos: Layout = {
    schemaVersion: LAYOUT_SCHEMA_VERSION,
    name: "Cámara",
    pages: [
      {
        id: "p1",
        title: "Cámara",
        columns: 6,
        widgets: [
          {
            ...at,
            id: "preset1",
            kind: "button",
            label: "Preset 1",
            ref: cam,
            command: "preset_recall_1",
            hold: { action: { ref: cam, command: "preset_store_1" } },
          },
          {
            ...at,
            id: "arriba",
            kind: "icon",
            iconId: "camera",
            action: { ref: cam, command: "tilt_up" },
            release: { ref: { serverId: "s1", deviceId: "cam-stop" }, command: "ptz_stop" },
          },
        ],
      },
    ],
  };

  it("valida un layout con hold y release", () => {
    expect(layoutSchema.safeParse(conGestos).success).toBe(true);
  });

  it("los comandos de mantener y soltar cuentan para la autorización y el sondeo", () => {
    expect(commandRefsOf(conGestos)).toEqual([
      { ref: cam, command: "preset_recall_1" },
      { ref: cam, command: "preset_store_1" },
      { ref: cam, command: "tilt_up" },
      { ref: { serverId: "s1", deviceId: "cam-stop" }, command: "ptz_stop" },
    ]);
    expect(deviceRefsOf(conGestos)).toContainEqual({ serverId: "s1", deviceId: "cam-stop" });
  });

  it("gestureActionOf devuelve solo el gesto declarado", () => {
    const [preset, arriba] = conGestos.pages[0]!.widgets;
    expect(gestureActionOf(preset!, "hold")?.command).toBe("preset_store_1");
    expect(gestureActionOf(preset!, "release")).toBeUndefined();
    expect(gestureActionOf(arriba!, "release")?.command).toBe("ptz_stop");
    expect(gestureActionOf(arriba!, "hold")).toBeUndefined();
  });

  it("mantener dura 2 s por defecto y no acepta tiempos absurdos", () => {
    expect(holdMsOf({ action: { ref: cam, command: "x" } })).toBe(2000);
    expect(holdMsOf({ ms: 800, action: { ref: cam, command: "x" } })).toBe(800);

    const conMs = (ms: number) => {
      const doc = structuredClone(conGestos);
      const preset = doc.pages[0]!.widgets[0]! as Extract<(typeof doc.pages)[0]["widgets"][0], { kind: "button" }>;
      preset.hold = { ms, action: { ref: cam, command: "preset_store_1" } };
      return layoutSchema.safeParse(doc).success;
    };
    expect(conMs(100)).toBe(false); // un roce no puede grabar un preset
    expect(conMs(60_000)).toBe(false);
    expect(conMs(1500)).toBe(true);
  });
});

describe("upgradeLayout", () => {
  it("re-sella un doc v1 a la versión actual sin tocar nada más", () => {
    const v1 = {
      schemaVersion: 1,
      name: "Antiguo",
      pages: [{ id: "p1", title: "Principal", columns: 6, widgets: [] }],
    };
    const upgraded = upgradeLayout(v1);

    expect((upgraded as { schemaVersion: number }).schemaVersion).toBe(LAYOUT_SCHEMA_VERSION);
    // Y sigue validando: una página de rejilla v1 es una página de rejilla v2 válida.
    expect(layoutSchema.safeParse(upgraded).success).toBe(true);
  });

  it("deja intacto un doc que ya está en la versión actual", () => {
    expect(upgradeLayout(layout)).toBe(layout);
  });
});
