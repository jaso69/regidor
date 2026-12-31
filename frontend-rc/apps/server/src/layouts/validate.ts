import { actionOf, gestureActionsOf, type DeviceRef, type DeviceView, type Layout, type Widget } from "@jaso-panel/shared";
import type { ServerRegistry } from "../servers/registry.js";
import type { ServerRepo } from "../servers/repo.js";

export type ProblemKind = "unknown_server" | "unknown_device" | "unknown_command";

export interface WidgetProblem {
  widgetId: string;
  kind: ProblemKind;
  message: string;
}

export interface LayoutValidation {
  /** Widgets que **con certeza** apuntan a algo que ya no existe. El runtime los deshabilita. */
  problems: WidgetProblem[];
  /**
   * Servidores que no se pudieron consultar. Sus widgets no aparecen en `problems`:
   * no saber si un equipo existe no es lo mismo que saber que no existe, y atenuar media
   * pantalla porque una instancia está reiniciando sería peor que dejarla intentarlo.
   */
  unverifiedServers: { serverId: string; reason: string }[];
}

/**
 * El registro de jaso-rc cambia en caliente (§6.4): el integrador puede borrar un equipo
 * o renombrar un comando mientras el layout sigue guardado. Esto lo detecta.
 */
export async function validateLayout(
  layout: Layout,
  servers: ServerRepo,
  registry: ServerRegistry,
): Promise<LayoutValidation> {
  const problems: WidgetProblem[] = [];
  const unverifiedServers: { serverId: string; reason: string }[] = [];
  const known = new Map<string, Map<string, DeviceView>>();

  for (const serverId of serverIdsOf(layout)) {
    if (!servers.get(serverId)) continue; // se reporta por widget, más abajo

    try {
      const devices = await registry.devices(serverId);
      known.set(serverId, new Map(devices.map((d) => [d.id, d])));
    } catch (err) {
      unverifiedServers.push({ serverId, reason: err instanceof Error ? err.message : String(err) });
    }
  }

  for (const page of layout.pages) {
    for (const widget of page.widgets) {
      for (const use of usesOf(widget)) {
        const problem = check(widget.id, use, servers, known);
        if (problem) problems.push(problem);
      }
    }
  }

  return { problems, unverifiedServers };
}

interface Use {
  ref: DeviceRef;
  /** Ausente en los widgets que solo observan (`status`). */
  command?: string;
}

function check(
  widgetId: string,
  use: Use,
  servers: ServerRepo,
  known: Map<string, Map<string, DeviceView>>,
): WidgetProblem | undefined {
  const { serverId, deviceId } = use.ref;

  if (!servers.get(serverId)) {
    return { widgetId, kind: "unknown_server", message: `el servidor ${serverId} ya no existe` };
  }

  const devices = known.get(serverId);
  if (!devices) return undefined; // servidor no verificable; ya está en `unverifiedServers`

  const device = devices.get(deviceId);
  if (!device) {
    return { widgetId, kind: "unknown_device", message: `el equipo "${deviceId}" ya no existe` };
  }

  if (use.command !== undefined && !device.commands.includes(use.command)) {
    return {
      widgetId,
      kind: "unknown_command",
      message: `el equipo "${deviceId}" ya no publica el comando "${use.command}"`,
    };
  }

  return undefined;
}

function usesOf(widget: Widget): Use[] {
  const uses: Use[] = [];
  switch (widget.kind) {
    case "button":
    case "slider":
      uses.push({ ref: widget.ref, command: widget.command });
      break;
    case "status":
      uses.push({ ref: widget.ref });
      break;
    case "macro":
      for (const step of widget.steps) uses.push({ ref: step.ref, command: step.command });
      break;
  }
  // Un elemento presentacional (etiqueta, imagen, icono) con `action` también apunta a un
  // equipo y un comando: si no se comprueba, un binding colgado no se marcaría como roto.
  const action = actionOf(widget);
  if (action) uses.push({ ref: action.ref, command: action.command });
  // Lo mismo con mantener y soltar: un «grabar preset» que la cámara ya no publica es roto.
  for (const gesture of gestureActionsOf(widget)) uses.push({ ref: gesture.ref, command: gesture.command });
  return uses;
}

function serverIdsOf(layout: Layout): string[] {
  const ids = new Set<string>();
  for (const page of layout.pages) {
    for (const widget of page.widgets) {
      for (const use of usesOf(widget)) ids.add(use.ref.serverId);
    }
  }
  return [...ids];
}
