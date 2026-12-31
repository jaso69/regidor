import type { DeviceStatus, JasoRcFailure } from "./jasorc.js";
import type { DeviceRef } from "./layout.js";

/** Lo que el motor de estado sabe de un equipo en un instante. */
export interface StatusSnapshot {
  ref: DeviceRef;
  /** Instante del último **intento** de lectura. `0` = todavía no se ha intentado. */
  at: number;
  /**
   * `null` cuando no se pudo preguntar. Deliberadamente no se conserva la última lectura
   * buena: una lista de equipos rancia es inofensiva, un estado rancio no. Enseñar
   * «encendido» de hace un minuto junto a un aviso de fallo lleva a alguien a pulsar
   * «apagar» sobre un proyector que ya está apagado.
   */
  status: DeviceStatus | null;
  /**
   * Presente cuando no se pudo *preguntar* por el equipo. Es distinto de
   * `status.reachable === false`, que es una respuesta: preguntamos y el equipo está caído.
   */
  error?: JasoRcFailure;
}

/** Eventos del flujo `GET /api/panel/stream`. El `event:` de SSE lleva el `type`. */
export type StatusEvent =
  /** Primero y una sola vez: todo lo que se sabe al conectar, sin sondear nada. */
  | { type: "snapshot"; devices: StatusSnapshot[]; busy: DeviceRef[] }
  /** Cada vez que un equipo se relee. */
  | { type: "update"; device: StatusSnapshot }
  /**
   * Un equipo tiene un comando en vuelo (o encolado detrás de otro), o acaba de soltarlo.
   *
   * El candado que serializa los comandos vive en el servidor, no en cada tablet, y por eso
   * puede contarlo: veinte tablets pulsando el mismo botón son veinte clientes que no saben
   * nada unos de otros. Sin esto, las otras diecinueve ven el botón habilitado y encolan a
   * ciegas comandos sobre un socket que los va a atender de uno en uno.
   */
  | { type: "busy"; ref: DeviceRef; busy: boolean };
