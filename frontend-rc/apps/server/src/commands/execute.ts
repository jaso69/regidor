import {
  actionOf,
  findWidget,
  gestureActionOf,
  type Layout,
  type MacroStep,
  type StepResult,
  type Trigger,
  type Widget,
} from "@jaso-panel/shared";
import { JasoRcError } from "../jasorc/errors.js";
import type { ServerRegistry } from "../servers/registry.js";
import type { DeviceLock } from "./lock.js";

export class WidgetExecutionError extends Error {
  constructor(
    readonly code: "not_found" | "not_executable" | "bad_value",
    message: string,
  ) {
    super(message);
    this.name = "WidgetExecutionError";
  }
}

export interface ExecutionDeps {
  registry: ServerRegistry;
  lock: DeviceLock;
}

/**
 * Ejecuta un widget **del layout de ese panel**, y nada más.
 *
 * Aquí está la autorización del runtime, y por eso no se acepta un `deviceId` suelto: una
 * tablet emparejada al Aula 3 no puede apagar el proyector del auditorio aunque alguien
 * manipule la petición desde el navegador. Lo único que la tablet elige es *qué botón de
 * su propio panel* pulsa, con qué gesto (`press`, `hold`, `release`; solo los que el editor
 * declaró para ese elemento), y —en un slider— un número que se valida contra el rango que
 * el editor declaró.
 *
 * Devuelve un parte por paso. Un botón o un slider tienen un paso; una macro, uno por
 * comando. Los fallos de un equipo **no cortan** la ejecución: «Apagar la sala» con el
 * proyector desenchufado apaga la luz igualmente y reporta que el proyector no contestó.
 * Los errores que sí cortan —widget ajeno, valor fuera de rango— se lanzan, porque no hay
 * nada que ejecutar.
 */
export async function executeWidget(
  layout: Layout,
  widgetId: string,
  input: { value?: unknown; trigger?: Trigger },
  deps: ExecutionDeps,
): Promise<StepResult[]> {
  const widget = findWidget(layout, widgetId);
  if (!widget) throw new WidgetExecutionError("not_found", "ese widget no está en tu panel");

  const steps = stepsOf(widget, input);

  const results: StepResult[] = [];
  for (const [index, step] of steps.entries()) {
    if (step.delayMs) await sleep(step.delayMs);
    results.push(await runStep(index, step, deps));
  }
  return results;
}

/** Los comandos concretos que un widget dispara, ya con el valor del slider resuelto. */
function stepsOf(widget: Widget, input: { value?: unknown; trigger?: Trigger }): MacroStep[] {
  const trigger = input.trigger ?? "press";
  if (trigger !== "press") {
    // Mantener o soltar solo ejecutan lo que el editor colgó de ese gesto. Un elemento sin
    // ese gesto no cae en su acción de toque: «soltar» no puede volver a encender nada.
    const action = gestureActionOf(widget, trigger);
    if (!action) {
      const gesto = trigger === "hold" ? "mantener pulsado" : "soltar";
      throw new WidgetExecutionError("not_executable", `este elemento no hace nada al ${gesto}`);
    }
    return [{ ref: action.ref, command: action.command, params: action.params }];
  }

  switch (widget.kind) {
    case "button":
      return [{ ref: widget.ref, command: widget.command, params: widget.params }];

    case "slider": {
      const value = readSliderValue(widget.min, widget.max, input.value);
      return [{ ref: widget.ref, command: widget.command, params: { [widget.param]: value } }];
    }

    case "macro":
      // Sin atomicidad: jaso-rc no la ofrece (§7.5). Pero con orden garantizado, ejecutado
      // en el servidor, y con un solo viaje desde la tablet.
      return widget.steps;
  }

  // Un elemento presentacional (etiqueta, imagen, icono) con `action` dispara su comando como
  // un botón. Sin `action` es decorativo y no ejecuta nada: se falla seguro.
  const action = actionOf(widget);
  if (action) return [{ ref: action.ref, command: action.command, params: action.params }];

  throw new WidgetExecutionError("not_executable", `un widget "${widget.kind}" no ejecuta nada`);
}

async function runStep(step: number, { ref, command, params }: MacroStep, { registry, lock }: ExecutionDeps): Promise<StepResult> {
  try {
    const result = await lock.run(ref, () => registry.client(ref.serverId).runCommand(ref.deviceId, command, params));
    return { step, ok: true, result };
  } catch (err) {
    // Un equipo caído es el fallo más común en producción (§5): un proyector desenchufado.
    // Se registra en el parte y la macro sigue con el resto de pasos.
    if (err instanceof JasoRcError) {
      return { step, ok: false, error: { kind: err.kind, message: err.message, retryable: err.retryable } };
    }
    throw err;
  }
}

/**
 * El rango lo fijó el editor; el navegador no puede ampliarlo.
 *
 * Se exige un número de verdad, sin coerción: `Number(null)`, `Number("")` y `Number(false)`
 * valen 0, que está dentro de casi cualquier rango. Mandar `null` a un slider apagaría la luz.
 */
function readSliderValue(min: number, max: number, raw: unknown): number {
  if (typeof raw !== "number" || !Number.isFinite(raw)) {
    throw new WidgetExecutionError("bad_value", "el slider necesita un número");
  }
  if (raw < min || raw > max) {
    throw new WidgetExecutionError("bad_value", `el valor debe estar entre ${min} y ${max}`);
  }
  return raw;
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}
