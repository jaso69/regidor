import type { Widget, WidgetExecution } from "@jaso-panel/shared";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ApiError } from "../api/client.js";
import { WidgetCell } from "./Runtime.js";

// Solo se simula el transporte. `ApiError` sigue siendo el real: el reintento depende de un
// `instanceof ApiError` con `retryable`, y un doble rompería justo lo que se quiere probar.
vi.mock("../api/panel.js", () => ({
  executeWidget: vi.fn(),
  fetchSession: vi.fn(),
  forgetCredential: vi.fn(),
  readCredential: vi.fn(),
}));
import { executeWidget } from "../api/panel.js";

const execute = vi.mocked(executeWidget);

const CREDENTIAL = "cred-xyz";

const button: Widget = {
  id: "b1",
  kind: "button",
  label: "Encender",
  x: 0,
  y: 0,
  w: 1,
  h: 1,
  ref: { serverId: "s1", deviceId: "proyector" },
  command: "power_on",
};

const slider: Widget = {
  id: "sl1",
  kind: "slider",
  label: "Luz",
  x: 0,
  y: 0,
  w: 1,
  h: 1,
  ref: { serverId: "s1", deviceId: "dali" },
  command: "set_level",
  param: "value",
  min: 0,
  max: 100,
  step: 1,
  display: "raw",
};

/** Props por defecto: widget vivo, no roto, no readonly, no ocupado. */
function cell(widget: Widget) {
  return (
    <WidgetCell
      widget={widget}
      credential={CREDENTIAL}
      brokenReason={undefined}
      readonly={false}
      explainReadonly={true}
      busy={false}
      snapshot={undefined}
    />
  );
}

const ok: WidgetExecution = { results: [{ step: 0, ok: true, result: {} }] };

beforeEach(() => vi.clearAllMocks());
afterEach(cleanup);

describe("WidgetCell — reintento del 502 retryable", () => {
  it("ofrece «Reintentar» cuando el 502 es retryable y reejecuta la misma acción", async () => {
    execute
      .mockRejectedValueOnce(new ApiError(502, "El proyector no responde", "device_unreachable", true))
      .mockResolvedValueOnce(ok);

    render(cell(button));
    fireEvent.click(screen.getByRole("button", { name: "Encender" }));

    // El error se pinta y aparece el enlace de reintento.
    await screen.findByText("El proyector no responde");
    const retry = screen.getByRole("button", { name: "Reintentar" });

    fireEvent.click(retry);

    // Reejecuta el mismo widget; un botón no lleva valor.
    await waitFor(() => expect(execute).toHaveBeenCalledTimes(2));
    expect(execute).toHaveBeenNthCalledWith(2, CREDENTIAL, "b1", undefined);
    // Y al salir bien, el error desaparece.
    await waitFor(() => expect(screen.queryByText("El proyector no responde")).toBeNull());
  });

  it("no ofrece «Reintentar» cuando el 502 no es retryable", async () => {
    execute.mockRejectedValueOnce(new ApiError(502, "Comando desconocido", "unknown_command", false));

    render(cell(button));
    fireEvent.click(screen.getByRole("button", { name: "Encender" }));

    await screen.findByText("Comando desconocido");
    expect(screen.queryByRole("button", { name: "Reintentar" })).toBeNull();
  });

  it("reintenta el slider con el mismo valor que lanzó el 502", async () => {
    execute
      .mockRejectedValueOnce(new ApiError(502, "La carga DALI no responde", "device_unreachable", true))
      .mockResolvedValueOnce(ok);

    render(cell(slider));
    const range = screen.getByRole("slider");
    fireEvent.change(range, { target: { value: "75" } });
    fireEvent.pointerUp(range);

    await screen.findByText("La carga DALI no responde");
    expect(execute).toHaveBeenNthCalledWith(1, CREDENTIAL, "sl1", 75);

    fireEvent.click(screen.getByRole("button", { name: "Reintentar" }));

    await waitFor(() => expect(execute).toHaveBeenCalledTimes(2));
    // El valor se guardó y se reusa: el reintento no lo readivina.
    expect(execute).toHaveBeenNthCalledWith(2, CREDENTIAL, "sl1", 75);
  });
});

describe("WidgetCell — elementos presentacionales v2", () => {
  const at = { x: 0, y: 0, w: 1, h: 1 };

  it("una etiqueta decorativa (sin action) pinta su texto y no es un control", () => {
    const label: Widget = { ...at, id: "lb1", kind: "label", text: "Aula 3" };
    render(cell(label));

    expect(screen.getByText("Aula 3")).toBeTruthy();
    // Sin binding no hay nada que pulsar: no debe existir un botón.
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("un icono con action se pulsa y ejecuta el widget, como un botón", async () => {
    execute.mockResolvedValueOnce(ok);
    const icon: Widget = {
      ...at,
      id: "ic1",
      kind: "icon",
      iconId: "projector",
      action: { ref: { serverId: "s1", deviceId: "proy" }, command: "power_off" },
    };

    render(cell(icon));
    fireEvent.click(screen.getByRole("button"));

    await waitFor(() => expect(execute).toHaveBeenCalledTimes(1));
    // El servidor resuelve el comando por el id del widget (P6.1 stepsOf); un icono no lleva valor.
    expect(execute).toHaveBeenCalledWith(CREDENTIAL, "ic1", undefined);
  });

  it("una imagen apunta al asset servido same-origin", () => {
    const image: Widget = { ...at, id: "im1", kind: "image", assetId: "logo-123", fit: "contain" };
    const { container } = render(cell(image));

    const img = container.querySelector("img");
    expect(img).not.toBeNull();
    expect(img!.getAttribute("src")).toBe("/api/assets/logo-123");
  });
});

// P7: mantener pulsado graba el preset (y salta el aviso para saber cuándo soltar); soltar
// para la cámara. Tiempos reales con el mínimo de 300 ms: los temporizadores falsos y las
// promesas del envío no se llevan bien con `waitFor`.
describe("WidgetCell — gestos: mantener y soltar", () => {
  const at = { x: 0, y: 0, w: 1, h: 1 };
  const cam = { serverId: "s1", deviceId: "camara" };

  const preset: Widget = {
    ...at,
    id: "preset1",
    kind: "button",
    label: "Preset 1",
    ref: cam,
    command: "preset_recall_1",
    hold: { ms: 300, message: "Preset 1 guardado", action: { ref: cam, command: "preset_store_1" } },
  };

  const arriba: Widget = {
    ...at,
    id: "arriba",
    kind: "icon",
    iconId: "camera",
    action: { ref: cam, command: "tilt_up" },
    release: { ref: cam, command: "ptz_stop" },
  };

  const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

  it("un toque corto recupera el preset y no graba", async () => {
    execute.mockResolvedValue(ok);
    render(cell(preset));
    const boton = screen.getByRole("button", { name: "Preset 1" });

    fireEvent.pointerDown(boton);
    await sleep(50);
    fireEvent.pointerUp(boton);

    await waitFor(() => expect(execute).toHaveBeenCalledTimes(1));
    expect(execute).toHaveBeenCalledWith(CREDENTIAL, "preset1", undefined);
    await sleep(400);
    expect(execute).toHaveBeenCalledTimes(1);
  });

  it("al cumplirse el tiempo graba con el dedo aún puesto, avisa, y soltar no envía nada más", async () => {
    let contestar!: (value: WidgetExecution) => void;
    execute.mockReturnValueOnce(new Promise((resolve) => (contestar = resolve)));
    render(cell(preset));
    const boton = screen.getByRole("button", { name: "Preset 1" });

    fireEvent.pointerDown(boton);
    // El aviso sale en cuanto se cumple el tiempo, antes de que el equipo conteste: es lo que
    // dice cuándo soltar.
    await screen.findByText("Preset 1 guardado");
    expect(screen.getByText("Ya puedes soltar")).toBeTruthy();
    expect(execute).toHaveBeenCalledWith(CREDENTIAL, "preset1", undefined, "hold");

    contestar(ok);
    await screen.findByText("✓");

    fireEvent.pointerUp(boton);
    await sleep(50);
    expect(execute).toHaveBeenCalledTimes(1); // nunca los dos
  });

  it("si el equipo no confirma la grabación, el aviso lo dice", async () => {
    execute.mockRejectedValueOnce(new ApiError(502, "La cámara no responde", "device_unreachable", true));
    render(cell(preset));

    fireEvent.pointerDown(screen.getByRole("button", { name: "Preset 1" }));

    expect(await screen.findByText("No se pudo guardar")).toBeTruthy();
    expect(screen.getByRole("alert")).toBeTruthy();
  });

  describe("si pregunta antes de grabar (todo menos las cámaras)", () => {
    const escena: Widget = { ...preset, id: "escena7", label: "Escena 7", hold: { ms: 300, ask: true, action: { ref: cam, command: "scene_7_save" } } };
    const mantener = async () => {
      render(cell(escena));
      const boton = screen.getByRole("button", { name: "Escena 7" });
      fireEvent.pointerDown(boton);
      await screen.findByRole("alertdialog", { name: "¿Cambiar «Escena 7»?" });
      const si = screen.getByRole<HTMLButtonElement>("button", { name: "Sí, cambiar" });
      expect(si.disabled).toBe(true); // con el dedo puesto no se contesta
      fireEvent.pointerUp(boton);
      await waitFor(() => expect(si.disabled).toBe(false));
      expect(execute).not.toHaveBeenCalled();
      return si;
    };

    it("solo graba si se dice que sí", async () => {
      execute.mockResolvedValue(ok);
      fireEvent.click(await mantener());
      await screen.findByText("Guardado: Escena 7");
      expect(execute).toHaveBeenCalledTimes(1);
      expect(execute).toHaveBeenCalledWith(CREDENTIAL, "escena7", undefined, "hold");
    });

    it("cancelar no envía nada, ni siquiera el toque", async () => {
      await mantener();
      fireEvent.click(screen.getByRole("button", { name: "Cancelar" }));
      await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
      expect(execute).not.toHaveBeenCalled();
    });
  });

  it("si el gesto se cancela antes de tiempo no se envía nada", async () => {
    render(cell(preset));
    const boton = screen.getByRole("button", { name: "Preset 1" });

    fireEvent.pointerDown(boton);
    fireEvent.pointerCancel(boton);
    await sleep(400);

    expect(execute).not.toHaveBeenCalled();
  });

  it("una flecha mueve al pulsar y para al soltar, en ese orden", async () => {
    let contestarPress!: (value: WidgetExecution) => void;
    execute.mockReturnValueOnce(new Promise((resolve) => (contestarPress = resolve))).mockResolvedValue(ok);
    render(cell(arriba));
    const flecha = screen.getByRole("button");

    fireEvent.pointerDown(flecha);
    expect(execute).toHaveBeenCalledWith(CREDENTIAL, "arriba", undefined);

    fireEvent.pointerUp(flecha);
    // El «parar» espera al «mover»: si llegara antes, la cámara se quedaría girando.
    await sleep(20);
    expect(execute).toHaveBeenCalledTimes(1);

    contestarPress(ok);
    await waitFor(() => expect(execute).toHaveBeenCalledTimes(2));
    expect(execute).toHaveBeenNthCalledWith(2, CREDENTIAL, "arriba", undefined, "release");
  });

  it("si la tablet apaga la pantalla con el dedo puesto, la cámara se para igual", async () => {
    execute.mockResolvedValue(ok);
    render(cell(arriba));

    fireEvent.pointerDown(screen.getByRole("button"));
    Object.defineProperty(document, "visibilityState", { configurable: true, value: "hidden" });
    fireEvent(document, new Event("visibilitychange"));
    Object.defineProperty(document, "visibilityState", { configurable: true, value: "visible" });

    await waitFor(() => expect(execute).toHaveBeenCalledTimes(2));
    expect(execute).toHaveBeenNthCalledWith(2, CREDENTIAL, "arriba", undefined, "release");
  });
});

describe("WidgetCell — nivel sin valor conocido", () => {
  it("no dice un valor hasta que se toca", () => {
    render(cell(slider));
    expect(screen.getByText("—")).toBeTruthy();
    fireEvent.change(screen.getByRole("slider"), { target: { value: "40" } });
    expect(screen.getByText("40")).toBeTruthy();
  });
});

describe("WidgetCell — hasta que el equipo lo confirma", () => {
  const at = (status: Record<string, unknown>) => ({ ref: { serverId: "s1", deviceId: "proyector" }, at: 1, status: { reachable: true, ...status } });
  const live = (widget: Widget, status: Record<string, unknown>, macro?: { on: boolean | undefined; missing: string[] }) => (
    <WidgetCell widget={widget} credential={CREDENTIAL} brokenReason={undefined} readonly={false} explainReadonly busy={false} snapshot={at(status)} macro={macro} />
  );
  const press = async (name: string) => {
    fireEvent.click(screen.getByRole("button", { name }));
    await act(async () => {});
  };
  const classes = (name = "Encender") => screen.getByRole("button", { name }).className;
  beforeEach(() => {
    vi.useFakeTimers();
    execute.mockResolvedValue(ok);
  });
  afterEach(() => vi.useRealTimers());

  it("parpadea desde que se manda hasta que se enciende", async () => {
    const { rerender } = render(live(button, { power_on: false }));
    expect(classes()).toBe("action");
    await press("Encender");
    expect(classes()).toContain("waiting");
    await act(async () => vi.advanceTimersByTime(20_000));
    expect(classes()).toContain("waiting");
    rerender(live(button, { power_on: true }));
    expect(classes()).toBe("action active");
    await act(async () => vi.advanceTimersByTime(60_000));
    expect(screen.queryByText(/no confirma/)).toBeNull();
  });

  it("si no lo confirma, lo dice", async () => {
    render(live(button, { power_on: false }));
    await press("Encender");
    await act(async () => vi.advanceTimersByTime(45_000));
    expect(classes()).toBe("action");
    expect(screen.getByText(/el equipo no confirma/)).toBeTruthy();
  });

  it("no espera nada si ya está hecho o si el equipo no sabe decirlo", async () => {
    const { rerender } = render(live(button, { power_on: true }));
    await press("Encender");
    expect(classes()).toBe("action active");
    rerender(live(button, {}));
    await press("Encender");
    expect(classes()).toBe("action");
  });

  it("apagar deja sin sentido la espera de encender", async () => {
    const off: Widget = { ...button, id: "b2", label: "Apagar", command: "power_off" };
    render(<>{live(button, { power_on: false })}{live(off, { power_on: false })}</>);
    await press("Encender");
    expect([classes(), classes("Apagar")]).toEqual(["action waiting", "action active"]);
    await press("Apagar");
    expect([classes(), classes("Apagar")]).toEqual(["action", "action active"]);
    await act(async () => vi.advanceTimersByTime(60_000));
    expect(screen.queryByText(/no confirma/)).toBeNull();
  });

  it("una macro dice qué equipos faltan", async () => {
    const room: Widget = { ...button, label: "Encender sala", ref: { serverId: "s1", deviceId: "@macros" }, command: "encender-sala" };
    render(live(room, {}, { on: false, missing: ["tele-1"] }));
    await press("Encender sala");
    expect(classes("Encender sala")).toContain("waiting");
    await act(async () => vi.advanceTimersByTime(45_000));
    expect(screen.getByText("Sin confirmar: Tele 1")).toBeTruthy();
  });
});
