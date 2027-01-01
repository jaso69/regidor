import { type ControlStep, type DeviceControl, type DeviceView, type StatusEvent, type Trigger, type Widget } from "@jaso-panel/shared";
import type { PanelSession } from "../src/api/types.js";
import { generateLayout } from "../src/editor/generate.js";
import { tr } from "../src/idioma.js";
import { MACROS } from "../src/macros.js";

/** Una sala de mentira: contesta lo que contestaría el equipo de la sala, sin red ni equipos. */

const SERVER = "demo";
// Los nombres de los equipos se ven en los títulos.
const PROJECTOR = tr("proyector", "projector");
const SCREEN = tr("pantalla", "screen");
const SOUND = tr("sonido", "sound");
const CAMERA = tr("cámara", "camera");
const LIGHTS = tr("luces", "lights");
type Status = Record<string, unknown>;

const device = (id: string, controls: DeviceControl[], commands: string[] = []): DeviceView => ({
  id, driver: "demo", host: "", port: 0, controls, commands: [...controls.map((c) => c.command), ...commands],
});
const button = (command: string, label: string, more: Partial<DeviceControl> = {}): DeviceControl => ({ command, label, kind: "button", ...more });
const fader = (id: string, label: string): DeviceControl => ({
  command: `${id}_level`, label, kind: "slider", min: 0, max: 1, step: 0.01, display: "db", statusKey: `${id}_level`,
  mute: { on: `${id}_mute_on`, off: `${id}_mute_off`, statusKey: `${id}_mute` },
});
const light = (id: string, label: string): DeviceControl => ({
  command: `${id}_level`, label, kind: "slider", min: 0, max: 100, step: 1, statusKey: `${id}_level`,
  mute: { on: `${id}_off`, off: `${id}_on`, statusKey: `${id}_dark`, light: true },
});

const MACRO_STEPS: Record<string, ControlStep[]> = {
  encender: [{ device: PROJECTOR, command: "power_on" }, { device: SCREEN, command: "on" }],
  apagar: [{ device: PROJECTOR, command: "power_off" }, { device: SCREEN, command: "off" }],
};

const DEVICES: DeviceView[] = [
  device(MACROS, [button("encender", tr("Encender sala", "Turn room on"), { steps: MACRO_STEPS.encender! }), button("apagar", tr("Apagar sala", "Turn room off"), { steps: MACRO_STEPS.apagar! })]),
  // Las macros ya los encienden y los apagan: sin sus órdenes no salen, además, «Encender todo» y «Apagar todo».
  device(PROJECTOR, [button("source_1", tr("Portátil", "Laptop"), { statusKey: "source_1" }), button("source_2", tr("PC sala", "Room PC"), { statusKey: "source_2" })]),
  device(SOUND, [fader("atril", tr("Atril", "Lectern")), fader("mano", tr("Micro de mano", "Handheld mic")), fader("musica", tr("Música", "Music"))]),
  device(CAMERA, [
    ...[["ptz_up", tr("Arriba", "Up")], ["ptz_left", tr("Izquierda", "Left")], ["ptz_right", tr("Derecha", "Right")], ["ptz_down", tr("Abajo", "Down")]].map(([c, l]) => button(c!, l!, { release: "ptz_stop" })),
    button("ptz_home", tr("Centro", "Center")),
    button("zoom_in", tr("Acercar", "Zoom in"), { release: "zoom_stop" }),
    button("zoom_out", tr("Alejar", "Zoom out"), { release: "zoom_stop" }),
    button("preset_1", tr("Atril", "Lectern"), { hold: "preset_save_1", statusKey: "preset_1" }),
    button("preset_2", tr("General", "Wide"), { hold: "preset_save_2", statusKey: "preset_2" }),
  ]),
  device(LIGHTS, [light("escenario", tr("Escenario", "Stage")), light("publico", tr("Público", "Audience"))]),
];

const layout = generateLayout(tr("Sala de demostración", "Demo room"), DEVICES.map((d) => ({ serverId: SERVER, device: d })));

const statuses = new Map<string, Status>([
  [PROJECTOR, { power: "off", source_1: true, source_2: false }],
  [SCREEN, { power: "off" }],
  [SOUND, { atril_level: 0.72, atril_mute: false, mano_level: 0.6, mano_mute: true, musica_level: 0.4, musica_mute: false }],
  [LIGHTS, { escenario_level: 80, escenario_dark: false, publico_level: 35, publico_dark: false }],
  [CAMERA, { preset_1: true, preset_2: false }],
]);

/** Como un proyector de verdad: tarda en decir que ya está. */
const WARM_MS = 2500;

let tell: ((event: StatusEvent) => void) | undefined;
const snapshot = (id: string) => ({ ref: { serverId: SERVER, deviceId: id }, at: Date.now(), status: { reachable: true, ...statuses.get(id) } });
function set(id: string, changes: Status) {
  statuses.set(id, { ...statuses.get(id), ...changes });
  tell?.({ type: "update", device: snapshot(id) });
}

/** Lo que hace una orden en un equipo. */
function apply(id: string, command: string, value: number | undefined) {
  if (id === MACROS) {
    for (const step of MACRO_STEPS[command] ?? []) apply(step.device, step.command, undefined);
    return;
  }
  const power = /^(?:power_)?(on|off)$/.exec(command);
  if (power) {
    setTimeout(() => set(id, { power: power[1] }), WARM_MS);
    return;
  }
  // Una entrada quita a la otra, y un preset al otro.
  const choice = /^(source|preset)_\d$/.exec(command);
  if (choice) {
    const others = Object.keys(statuses.get(id) ?? {}).filter((k) => k.startsWith(`${choice[1]}_`));
    set(id, Object.fromEntries(others.map((k) => [k, k === command])));
    return;
  }
  if (/^(ptz|zoom)_(?!stop)/.test(command)) {
    set(id, { preset_1: false, preset_2: false });
    return;
  }
  const mute = /^(.+)_mute_(on|off)$/.exec(command);
  if (mute) {
    set(id, { [`${mute[1]}_mute`]: mute[2] === "on" });
    return;
  }
  const lamp = /^(.+)_(on|off)$/.exec(command);
  if (lamp) {
    set(id, { [`${lamp[1]}_level`]: lamp[2] === "on" ? 100 : 0, [`${lamp[1]}_dark`]: lamp[2] === "off" });
    return;
  }
  if (command.endsWith("_level") && value !== undefined) set(id, { [command]: value, ...(id === LIGHTS ? { [command.replace("_level", "_dark")]: value === 0 } : {}) });
}

export function press(widgetId: string, value?: number, trigger: Trigger = "press") {
  const widget = layout.pages.flatMap((p): Widget[] => p.widgets).find((w) => w.id === widgetId);
  if (!widget || (widget.kind !== "button" && widget.kind !== "slider")) return;
  const { deviceId } = widget.ref;
  if (widget.kind === "slider" && (trigger === "mute" || trigger === "unmute")) apply(deviceId, trigger === "mute" ? widget.mute!.on : widget.mute!.off, undefined);
  else if (trigger === "press") apply(deviceId, widget.command, value);
}

export const session: PanelSession = {
  panel: { id: "demo", name: tr("Demostración", "Demo") },
  layout,
  brokenWidgets: [],
  capabilities: { [SERVER]: "full" },
  macros: { [SERVER]: MACRO_STEPS },
};

const json = (body: unknown) => new Response(JSON.stringify(body), { headers: { "content-type": "application/json" } });

function stream(signal: AbortSignal | null | undefined): Response {
  const encoder = new TextEncoder();
  let mine: typeof tell;
  const body = new ReadableStream<Uint8Array>({
    start(controller) {
      mine = (event) => controller.enqueue(encoder.encode(`data: ${JSON.stringify(event)}\n\n`));
      tell = mine;
      mine({ type: "snapshot", devices: [...statuses.keys()].map(snapshot), busy: [] });
      signal?.addEventListener("abort", () => {
        if (tell === mine) tell = undefined;
        controller.error(new DOMException("Aborted", "AbortError"));
      }, { once: true });
    },
  });
  return new Response(body);
}

/** En lugar de `fetch`: nada sale de la tablet. */
export async function answer(input: RequestInfo | URL, init?: RequestInit): Promise<Response> {
  const path = String(input);
  if (path === "/api/panel/me") return json(session);
  if (path === "/api/panel/stream") return stream(init?.signal);
  const widget = /^\/api\/panel\/widgets\/([^/]+)\/execute$/.exec(path);
  if (!widget) return new Response("{}", { status: 404, headers: { "content-type": "application/json" } });
  await new Promise((r) => setTimeout(r, 120));
  const { value, trigger } = JSON.parse(String(init?.body ?? "{}")) as { value?: number; trigger?: Trigger };
  press(decodeURIComponent(widget[1]!), value, trigger);
  return json({ results: [] });
}

