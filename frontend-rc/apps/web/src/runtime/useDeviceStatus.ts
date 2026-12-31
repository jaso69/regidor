import { refKey, type StatusSnapshot } from "@jaso-panel/shared";
import { useEffect, useRef, useState } from "react";
import { openStatusStream } from "../api/stream.js";

export interface LiveStatus {
  /** Indexado por `refKey(ref)`. Ausente = el servidor todavía no ha dicho nada de ese equipo. */
  devices: Map<string, StatusSnapshot>;
  /**
   * Equipos con un comando en vuelo, indexados por `refKey`. Lo puebla el candado del
   * servidor, así que incluye lo que están haciendo las otras diecinueve tablets, no solo
   * esta. Un botón sobre un equipo aquí presente se deshabilita.
   */
  busy: Set<string>;
  /**
   * Con el flujo caído lo que se ve en pantalla es del pasado, y hay que decirlo.
   * `undefined` mientras se abre: no se afirma que haya conexión ni que falte.
   */
  connected: boolean | undefined;
}

/** `watched` cambia con los equipos del mando: el servidor los mira al abrir el flujo, y hay que volver a abrirlo. */
export function useDeviceStatus(credential: string, watched: string, onUnauthorized: () => void): LiveStatus {
  const [live, setLive] = useState<LiveStatus>({ devices: new Map(), busy: new Set(), connected: undefined });

  // El flujo no se reabre porque el padre haya re-renderizado y traiga otra función.
  const unauthorized = useRef(onUnauthorized);
  unauthorized.current = onUnauthorized;

  useEffect(() => {
    const controller = new AbortController();

    openStatusStream(
      credential,
      {
        onSnapshot: (devices, busy) =>
          setLive((prev) => ({
            ...prev,
            devices: new Map(devices.map((d) => [refKey(d.ref), d])),
            busy: new Set(busy.map(refKey)),
          })),
        onUpdate: (device) =>
          setLive((prev) => ({ ...prev, devices: new Map(prev.devices).set(refKey(device.ref), device) })),
        onBusy: (ref, busy) =>
          setLive((prev) => {
            const next = new Set(prev.busy);
            if (busy) next.add(refKey(ref));
            else next.delete(refKey(ref));
            return { ...prev, busy: next };
          }),
        // El flujo se reabre solo tras una caída y reenvía su snapshot: `busy` se recalcula
        // entero en cada reconexión, así que un evento de «libre» perdido en el corte no
        // deja un botón muerto para siempre.
        onConnected: (connected) => setLive((prev) => ({ ...prev, connected })),
        onUnauthorized: () => unauthorized.current(),
      },
      controller.signal,
    );

    return () => controller.abort();
  }, [credential, watched]);

  return live;
}
