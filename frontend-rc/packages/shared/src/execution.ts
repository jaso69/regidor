import type { CommandResult, JasoRcFailure } from "./jasorc.js";

/**
 * Qué pasó con cada paso de un widget ejecutado. `step` es el índice dentro de la macro
 * —o `0` en un botón o un slider, que son macros de un paso que no se llaman así.
 */
export type StepResult =
  | { step: number; ok: true; result: CommandResult }
  | { step: number; ok: false; error: JasoRcFailure };

/**
 * Respuesta de `POST /api/panel/widgets/{id}/execute`.
 *
 * Un botón que falla responde **502**, porque no hizo nada. Una macro responde **200**
 * aunque un paso falle, porque los demás sí se hicieron: «Apagar la sala» con el proyector
 * desenchufado tiene que apagar la luz igualmente, y decir que el proyector no contestó. Si
 * abortase en el primer fallo, un equipo muerto dejaría la sala encendida toda la noche.
 *
 * No hay atomicidad, y no puede haberla: jaso-rc no la ofrece (§7.5). Lo que sí hay es
 * orden garantizado, un solo viaje desde la tablet, y un parte de lo que se consiguió.
 */
export interface WidgetExecution {
  results: StepResult[];
}

export function failedSteps(results: StepResult[]): Extract<StepResult, { ok: false }>[] {
  return results.filter((r): r is Extract<StepResult, { ok: false }> => !r.ok);
}
