import type { Trigger } from "@jaso-panel/shared";
import { useCallback, useEffect, useRef, useState } from "react";

/**
 * Lo que un elemento declara para cada gesto. Sin `holdMs` ni `momentary` es un botón de toda
 * la vida y no hace falta este hook (se usa `onClick`).
 */
export interface GestureSpec {
  /** Tiene acción al mantener pulsado: cuánto hay que mantener. */
  holdMs?: number;
  /** Tiene acción al soltar: es un control momentáneo (flecha PTZ: pulsar mueve, soltar para). */
  momentary: boolean;
}

export interface GestureHandlers {
  onPointerDown: (e: React.PointerEvent<HTMLElement>) => void;
  onPointerUp: (e: React.PointerEvent<HTMLElement>) => void;
  onPointerCancel: () => void;
  onLostPointerCapture: () => void;
  /** Solo el teclado (Intro/Espacio llega como click con `detail === 0`): equivale a un toque. */
  onClick: (e: React.MouseEvent<HTMLElement>) => void;
  onContextMenu: (e: React.MouseEvent<HTMLElement>) => void;
}

/**
 * Convierte el dedo en gestos: `press`, `hold` y `release`.
 *
 * - **Solo `hold`** (preset de cámara): soltar antes de `holdMs` es un toque (`press`); llegar
 *   a `holdMs` dispara `hold` **en ese instante**, con el dedo aún puesto, para que el aviso
 *   salte y se sepa cuándo soltar. Al soltar después no se envía nada: **nunca los dos**.
 *   Si el dedo se va (scroll, cancelación) antes de tiempo, no se envía nada.
 * - **`release`** (momentáneo): `press` al bajar el dedo y `release` al soltarlo. Si además
 *   hay `hold`, se dispara también al cumplirse el tiempo, con el dedo todavía puesto.
 *
 * El `release` es lo que para la cámara, así que se manda **siempre** que hubo un `press`:
 * al soltar, al cancelarse el puntero, al perder la captura, al ocultarse la pestaña o al
 * desmontarse el elemento. Y se encadena detrás del `press`: dos peticiones sueltas pueden
 * llegar en otro orden, y un «parar» que llega antes que el «mover» deja la cámara girando.
 */
export function usePressGesture(
  spec: GestureSpec,
  fire: (trigger: Trigger) => Promise<void>,
): { handlers: GestureHandlers; active: boolean; holding: boolean } {
  const [active, setActive] = useState(false);
  const [holding, setHolding] = useState(false);

  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const held = useRef(false);
  const down = useRef(false);
  // El `press` en vuelo de un control momentáneo; el `release` espera a que termine.
  const pressed = useRef<Promise<void> | null>(null);

  // `fire` y `spec` cambian en cada render; las salidas de emergencia (desmontar, ocultar la
  // pestaña) se registran una vez y tienen que ver los de ahora.
  const latest = useRef({ spec, fire });
  latest.current = { spec, fire };

  const clearTimer = () => {
    if (timer.current !== null) clearTimeout(timer.current);
    timer.current = null;
  };

  const sendRelease = useCallback(() => {
    const previous = pressed.current;
    if (!previous) return;
    pressed.current = null;
    void previous.catch(() => undefined).then(() => latest.current.fire("release"));
  }, []);

  /** Fin del gesto. `completed` = el dedo se levantó sobre el elemento (no se canceló). */
  const end = useCallback(
    (completed: boolean) => {
      if (!down.current) return;
      down.current = false;
      clearTimer();
      setActive(false);
      setHolding(false);

      const { spec: current, fire: send } = latest.current;
      if (current.momentary) {
        sendRelease();
      } else if (completed && !held.current) {
        // Soltó antes de tiempo: es un toque.
        void send("press");
      }
      held.current = false;
    },
    [sendRelease],
  );

  const onPointerDown = (e: React.PointerEvent<HTMLElement>) => {
    // Un segundo dedo o el botón derecho no empiezan otro gesto.
    if (down.current || (e.pointerType === "mouse" && e.button !== 0)) return;
    // La captura hace que el `pointerup` llegue aquí aunque el dedo resbale fuera del botón.
    e.currentTarget.setPointerCapture?.(e.pointerId);
    down.current = true;
    held.current = false;
    setActive(true);

    if (spec.momentary) pressed.current = fire("press");

    if (spec.holdMs !== undefined) {
      setHolding(true);
      timer.current = setTimeout(() => {
        timer.current = null;
        held.current = true;
        setHolding(false);
        void latest.current.fire("hold");
      }, spec.holdMs);
    }
  };

  // Salidas de emergencia: un control momentáneo no puede quedarse «pulsado» porque la tablet
  // apagó la pantalla o el panel cambió de página con el dedo puesto.
  useEffect(() => {
    const onHidden = () => {
      if (document.visibilityState === "hidden") end(false);
    };
    document.addEventListener("visibilitychange", onHidden);
    window.addEventListener("pagehide", onHidden);
    return () => {
      document.removeEventListener("visibilitychange", onHidden);
      window.removeEventListener("pagehide", onHidden);
      end(false);
    };
  }, [end]);

  return {
    active,
    holding,
    handlers: {
      onPointerDown,
      onPointerUp: () => end(true),
      onPointerCancel: () => end(false),
      onLostPointerCapture: () => end(false),
      onClick: (e) => {
        if (e.detail !== 0 || down.current) return;
        if (!spec.momentary) {
          void fire("press");
          return;
        }
        // Con teclado no hay «soltar»: un momentáneo da un toque corto (mover y parar), en vez
        // de dejar la cámara girando hasta que alguien vuelva a pulsar.
        pressed.current = fire("press");
        sendRelease();
      },
      // Mantener pulsado en una tablet abre el menú contextual del navegador.
      onContextMenu: (e) => e.preventDefault(),
    },
  };
}
