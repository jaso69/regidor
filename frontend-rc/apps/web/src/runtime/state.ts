import { refKey, type DeviceRef, type StatusSnapshot, type Widget } from "@jaso-panel/shared";
import type { PanelSession } from "../api/types.js";
import { MACROS } from "../macros.js";

type Status = NonNullable<StatusSnapshot["status"]>;

/** Si lo que hace una orden es lo que hay ahora, según el equipo. `undefined` = no lo dice. */
export function stateOf(status: Status | null | undefined, command: string): boolean | undefined {
  if (!status || status.reachable === false) return undefined;
  const own = status[command];
  if (typeof own === "boolean") return own;
  // Lo contrario de lo que sí dice: apagado es que no está encendido.
  const off = /^(power_|tracking_)?off$/.exec(command);
  const on = off && status[`${off[1] ?? ""}on`];
  if (typeof on === "boolean") return !on;
  if (/^(power_)?(on|off)$/.test(command)) {
    const { power } = status;
    if (typeof power !== "boolean" && power !== "on" && power !== "off") return undefined;
    return (power === true || power === "on") === !off;
  }
  // «Quitar silencio» no se ilumina: estaría siempre encendido.
  if (/^(volume_)?mute_on$/.test(command) && typeof status.mute === "boolean") return status.mute;
  return undefined;
}

type Step = { ref: DeviceRef; command: string };

/** Lo que hace una macro del mando o de la sala, paso a paso. `undefined` = no es una macro, o no se sabe. */
export function stepsOf(widget: Widget, macros: PanelSession["macros"]): Step[] | undefined {
  const ofRoom = ({ ref, command }: Step): Step[] | undefined =>
    macros?.[ref.serverId]?.[command]?.map((s) => ({ ref: { serverId: ref.serverId, deviceId: s.device }, command: s.command }));
  if (widget.kind === "macro") return widget.steps.flatMap((s) => (s.ref.deviceId === MACROS ? (ofRoom(s) ?? []) : [s]));
  if (widget.kind === "button" && widget.ref.deviceId === MACROS) return ofRoom(widget);
  return undefined;
}

export interface MacroState {
  on: boolean | undefined;
  /** Los equipos que no están como la macro los deja. */
  missing: string[];
}

/**
 * Si la sala está como la deja una macro. Si enciende o apaga equipos, solo cuenta eso: con otra entrada
 * o con otro preset, la sala sigue encendida. Los que no saben decir cómo están no cuentan.
 */
export function macroState(steps: Step[], devices: ReadonlyMap<string, StatusSnapshot>): MacroState {
  const power = steps.filter((s) => /^(power_)?(on|off)$/.test(s.command));
  // Lo que cuenta es lo último que se le manda a cada uno.
  const last = new Map((power.length > 0 ? power : steps).map((s) => [power.length > 0 ? refKey(s.ref) : `${refKey(s.ref)} ${familyOf(s.command)}`, s]));
  const missing = new Set<string>();
  let known = false;
  for (const { ref, command } of last.values()) {
    const snapshot = devices.get(refKey(ref));
    const asked = snapshot !== undefined && (snapshot.at > 0 || snapshot.status != null);
    const down = !asked || snapshot.error !== undefined || snapshot.status?.reachable === false;
    const state = down ? false : stateOf(snapshot.status, command);
    if (state === undefined) continue;
    if (asked) known = true;
    if (!state) missing.add(ref.deviceId);
  }
  return { on: known ? missing.size === 0 : undefined, missing: [...missing] };
}

/** Las órdenes que se pisan entre sí: la última que se manda es la que se espera. */
export function familyOf(command: string): string {
  if (/^(power_)?(on|off)$/.test(command)) return "power";
  const output = /^(out\d+)_/.exec(command);
  if (output) return output[1]!;
  return /^(volume_)?mute_/.test(command) ? "mute" : /^tracking_/.test(command) ? "tracking" : /^preset/.test(command) ? "preset" : "source";
}
