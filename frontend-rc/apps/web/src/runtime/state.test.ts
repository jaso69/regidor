import { refKey, type StatusSnapshot, type Widget } from "@jaso-panel/shared";
import { describe, expect, it } from "vitest";
import { familyOf, macroState, stateOf, stepsOf } from "./state.js";

const up = { reachable: true };
const ref = (deviceId: string) => ({ serverId: "s", deviceId });
const step = (deviceId: string, command: string) => ({ ref: ref(deviceId), command });
const seen = (list: Record<string, Record<string, unknown> | null>) =>
  new Map(Object.entries(list).map(([id, status]) => [refKey(ref(id)), { ref: ref(id), at: status ? 1 : 0, status } as StatusSnapshot]));

describe("lo que un equipo dice de una orden", () => {
  it("lo dicho, lo contrario y lo que no se sabe", () => {
    const on = { ...up, power: "on", power_on: true, input_hdmi1: true, input_hdmi2: false, mute: true };
    expect(["power_on", "power_off", "input_hdmi1", "input_hdmi2", "mute_on", "volume_mute_on", "mute_off", "preset_1"].map((c) => stateOf(on, c))).toEqual([
      true, false, true, false, true, true, undefined, undefined,
    ]);
    // Un proyector que se enfría: ya no está encendido.
    expect(stateOf({ ...up, power: "cooling", power_on: false }, "power_off")).toBe(true);
    expect(stateOf({ ...up, power: false }, "off")).toBe(true);
    expect(stateOf({ ...up, power: "off" }, "power_on")).toBe(false);
    expect(stateOf({ ...up, tracking_on: false }, "tracking_off")).toBe(true);
    expect(stateOf(up, "power_on")).toBeUndefined();
    expect(stateOf({ reachable: false, power: "on" }, "power_on")).toBeUndefined();
    expect(stateOf(undefined, "power_on")).toBeUndefined();
  });

  it("las órdenes que se pisan", () => {
    expect(["power_on", "off", "out1_in2", "out2_in2", "preset_3", "input_hdmi1", "volume_mute_on"].map(familyOf)).toEqual(["power", "power", "out1", "out2", "preset", "source", "mute"]);
  });
});

describe("una macro", () => {
  const start = [step("tv", "power_on"), step("tv", "input_hdmi1"), step("cam", "power_on"), step("cam", "preset_1"), step("rele", "power_on")];

  it("está hecha cuando todos sus equipos están encendidos, aunque luego se cambie de entrada o de preset", () => {
    const cam = { ...up, power_on: true, preset_1: false };
    const tv = { ...up, power_on: true, input_hdmi1: false };
    // El relé contesta, pero no sabe decir si está encendido: no cuenta.
    expect(macroState(start, seen({ tv, cam, rele: up }))).toEqual({ on: true, missing: [] });
    expect(macroState(start, seen({ tv: { ...up, power_on: false }, cam, rele: up }))).toEqual({ on: false, missing: ["tv"] });
    expect(macroState(start, seen({ tv: { reachable: false }, cam, rele: up }))).toEqual({ on: false, missing: ["tv"] });
  });

  it("sin noticias de nadie no se sabe, y con las de uno no se da por hecha", () => {
    expect(macroState(start, seen({})).on).toBeUndefined();
    expect(macroState(start, seen({ tv: null, cam: null })).on).toBeUndefined();
    expect(macroState(start, seen({ tv: { ...up, power_on: true }, cam: null })).on).toBe(false);
    expect(macroState([step("rele", "power_on")], seen({ rele: up })).on).toBeUndefined();
  });

  it("si no enciende nada, cuenta lo último que manda a cada cosa", () => {
    const show = [step("matriz", "out1_in1"), step("matriz", "out2_in1"), step("matriz", "out1_in3")];
    expect(macroState(show, seen({ matriz: { ...up, out1_in1: false, out1_in3: true, out2_in1: true } })).on).toBe(true);
    expect(macroState(show, seen({ matriz: { ...up, out1_in1: true, out1_in3: false, out2_in1: true } })).on).toBe(false);
  });

  it("la de la sala trae sus pasos del servidor", () => {
    const box = { id: "w", label: "x", x: 0, y: 0, w: 1, h: 1 };
    const button: Widget = { ...box, kind: "button", ref: ref("@macros"), command: "encender" };
    const macros = { s: { encender: [{ device: "tv", command: "power_on" }] } };
    expect(stepsOf(button, macros)).toEqual([step("tv", "power_on")]);
    expect(stepsOf(button, undefined)).toBeUndefined();
    expect(stepsOf({ ...button, ref: ref("tv") }, macros)).toBeUndefined();
    expect(stepsOf({ ...box, kind: "macro", steps: [step("@macros", "encender"), step("luz", "on")] }, macros)).toEqual([step("tv", "power_on"), step("luz", "on")]);
  });
});
