/**
 * Formas que publica la API de jaso-rc. Espejo de la API de `jaso-rc/README.md`.
 * No inventar campos aquí: si no está en ese documento, no existe en la API.
 */

export interface DeviceView {
  id: string;
  driver: string;
  /** Vacío en las cargas DALI: no tienen red propia, hablan por su pasarela (§4.2). */
  host: string;
  /** 0 en las cargas DALI. Nunca mostrar ":0" en la UI. */
  port: number;
  commands: string[];
  /** Ausente con un jaso-rc anterior, que no lo publica. */
  controls?: DeviceControl[];
}

/** Un comando listo para ponerlo en un mando: lo decide jaso-rc, que sabe qué manda cada uno. */
export interface DeviceControl {
  command: string;
  label: string;
  kind: "button" | "slider";
  /** Solo en los niveles. `min` ausente = 0. */
  min?: number;
  max?: number;
  step?: number;
  statusKey?: string;
  display?: "db";
  /** El silencio que acompaña a un fader; con `light`, el apagado de una luz. */
  mute?: { on: string; off: string; statusKey: string; light?: boolean };
  /** La salida de una matriz a la que lleva este botón: va en un bloque con los de la misma. */
  group?: string;
  /** Lo que se manda al soltar (parar la cámara) y al mantener pulsado (guardar el preset). */
  release?: string;
  hold?: string;
  /** Lo que graba encima del preset o de la escena. No va puesto: se activa en el diseñador. */
  save?: string;
  /** Carga algo guardado en el equipo, aunque su orden no se llame preset ni escena. */
  preset?: boolean;
  /** Lo que hace una macro de la sala. */
  steps?: ControlStep[];
}

export interface ControlStep {
  device: string;
  command: string;
}

/**
 * Mapa abierto. Solo `reachable` lo ponen todos los drivers; el resto depende del
 * driver y un driver nuevo traerá claves que hoy no conocemos (§4.4).
 */
export interface DeviceStatus {
  reachable?: boolean;
  error?: string;
  [key: string]: unknown;
}

export interface CommandResult {
  /** Respuesta cruda del equipo, o vacío. NO sirve para confirmar el estado (§4.5). */
  raw?: string;
  [key: string]: unknown;
}

/** Un equipo DALI no tiene dirección de red propia. */
export function hasNetworkAddress(device: DeviceView): boolean {
  return device.host !== "" && device.port !== 0;
}

/**
 * Los errores que jaso-rc sabe producir, ya desambiguados. Dos 403 distintos que se
 * parecen mucho y significan cosas opuestas (§3.3, §5):
 *
 * - `forbidden_network`: 403 en **texto plano**, la IP no está en `allow_cidrs`.
 *   Es un problema de red, no de credencial. Corta incluso `/health`.
 * - `readonly`: 403 con `{"error": ...}`, el token no puede ejecutar comandos.
 */
export type JasoRcErrorKind =
  | "unreachable"
  | "unauthorized"
  | "readonly"
  | "forbidden_network"
  | "not_found"
  /** 502: jaso-rc está bien, el **equipo** no responde. El error más común en producción. */
  | "device_error"
  | "bad_request"
  | "method_not_allowed"
  | "server_error";

/** Un fallo al hablar con un equipo, ya tipado, tal y como cruza el cable hacia la tablet. */
export interface JasoRcFailure {
  kind: JasoRcErrorKind;
  message: string;
  /** Un equipo caído no es culpa nuestra ni del servidor: reintentar tiene sentido. */
  retryable: boolean;
}

export const JASO_RC_ERROR_MESSAGES: Record<JasoRcErrorKind, string> = {
  unreachable: "No se puede contactar con el servidor de control.",
  unauthorized: "El token no es válido o falta.",
  readonly: "Este token es de solo lectura y no puede ejecutar comandos.",
  forbidden_network: "El servidor de control rechaza nuestra IP: no está en su lista blanca de redes.",
  not_found: "El equipo no existe en el servidor de control.",
  device_error: "El equipo no respondió.",
  bad_request: "El servidor de control rechazó la petición.",
  method_not_allowed: "Método no soportado por el servidor de control.",
  server_error: "Fallo interno del servidor de control.",
};
