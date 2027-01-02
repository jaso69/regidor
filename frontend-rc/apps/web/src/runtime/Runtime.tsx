import {
  actionOf,
  deviceRefsOf,
  failedSteps,
  gestureActionsOf,
  holdMsOf,
  refKey,
  refsOfWidget,
  type DeviceRef,
  type Page,
  type StatusSnapshot,
  type Trigger,
  type Widget,
} from "@jaso-panel/shared";
import { useQuery } from "@tanstack/react-query";
import { Fragment, useCallback, useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { ApiError } from "../api/client.js";
import { executeWidget, routeMatrix, fetchSession, forgetCredential, readCredential, takeCodeFromUrl } from "../api/panel.js";
import type { PanelSession } from "../api/types.js";
import { deviceTitle } from "../editor/generate.js";
import { iconOnly } from "../pad.js";
import { assetUrl, backgroundStyle, elementStyleToCss } from "../elements.js";
import { AvIcon } from "../icons/av.js";
import { familyOf, macroState, stateOf, stepsOf, type MacroState } from "./state.js";
import { adaptPage, drawnNotes, noteStyle, isStanding, type Box } from "./adapt.js";
import { AppOffer, useAppOffer } from "./AppOffer.js";
import { Matrix } from "./Matrix.js";
import { Strip } from "./Strip.js";
import { PairScreen } from "./PairScreen.js";
import { useDeviceStatus } from "./useDeviceStatus.js";
import { usePressGesture, type GestureHandlers } from "./usePressGesture.js";
import { tr } from "../idioma.js";

export function Runtime() {
  const [credential, setCredential] = useState(readCredential);
  const [code, setCode] = useState(takeCodeFromUrl);
  const [rejected, setRejected] = useState(false);
  const offer = useAppOffer(code);
  const [inBrowser, setInBrowser] = useState(false);

  // Escanear con la página ya abierta puede cambiar solo la almohadilla, sin recargar.
  useEffect(() => {
    const onHash = () => {
      const next = takeCodeFromUrl();
      if (next === null) return;
      setRejected(false);
      setCode(next);
    };
    window.addEventListener("hashchange", onHash);
    return () => window.removeEventListener("hashchange", onHash);
  }, []);

  const onPaired = useCallback((next: string) => {
    setCode(null);
    setCredential(next);
  }, []);

  const session = useQuery({
    queryKey: ["panel", credential],
    queryFn: () => fetchSession(credential!),
    enabled: credential !== null,
    retry: false,
    // Un mando que se acaba de guardar tiene que verse enseguida: quien lo cambia está mirando la tablet.
    // Y si el equipo se está reiniciando, volver en cuanto conteste.
    refetchInterval: (query) => (query.state.status === "error" ? 5_000 : 10_000),
  });

  const desemparejar = useCallback(() => {
    forgetCredential();
    setCredential(null);
  }, []);

  // Un QR nuevo manda sobre la conexión que hubiera (se le cambia el mando a la tablet), pero si no
  // vale no la estropea.
  if (credential === null || (code !== null && !rejected)) {
    if (code !== null && !inBrowser && offer !== "no") {
      return offer === "yes" ? <AppOffer code={code} onBrowser={() => setInBrowser(true)} /> : null;
    }
    return <PairScreen key={code} initialCode={code} onPaired={onPaired} onRejected={() => setRejected(true)} />;
  }

  // Credencial revocada desde el editor, o panel borrado. La tablet vuelve a pedir código.
  if (session.error instanceof ApiError && session.error.status === 401) {
    forgetCredential();
    return <PairScreen onPaired={onPaired} message={tr("Esta tablet ya no está conectada.", "This tablet is no longer connected.")} />;
  }

  if (session.isLoading) return <p className="centered muted">{tr("Cargando el mando…", "Loading the panel…")}</p>;
  if (session.error) return <p className="centered error">{tr("El equipo de la sala no responde. Se volverá a conectar solo.", "The room computer is not responding. It will reconnect by itself.")}</p>;

  return <PanelView session={session.data!} credential={credential} onUnauthorized={desemparejar} />;
}

interface PanelViewProps {
  session: PanelSession;
  credential: string;
  onUnauthorized: () => void;
}

function PanelView({ session, credential, onUnauthorized }: PanelViewProps) {
  const [pageIndex, setPageIndex] = useState(0);
  const watched = [
    ...deviceRefsOf(session.layout).map(refKey),
    ...Object.entries(session.macros ?? {}).flatMap(([serverId, macros]) => Object.values(macros).flat().map((s) => refKey({ serverId, deviceId: s.device }))),
  ];
  const live = useDeviceStatus(credential, [...new Set(watched)].sort().join(" "), onUnauthorized);

  const page = session.layout.pages[pageIndex] ?? session.layout.pages[0]!;
  const broken = new Map(session.brokenWidgets.map((p) => [p.widgetId, p.message]));

  // Una tablet emparejada con un token de solo lectura enseña el estado de la sala pero no
  // deja tocar nada. Decirlo una vez arriba —y no repetir «solo lectura» en cada botón— es la
  // diferencia entre «este panel es así» y «este botón está roto». Solo cuenta si hay algún
  // control que explicar: un tablero de puro estado no es «de solo lectura», simplemente no
  // tiene acciones.
  const panelReadonly = isPanelReadonly(session);

  // El layout siempre trae ≥1 página (el esquema lo exige), pero una página puede no tener
  // widgets, y el registro recién instalado puede no tener ninguno en ninguna página. Una
  // rejilla vacía es una pantalla en blanco delante de quien está en la sala: hay que decir qué
  // pasa. «Aún no hay controles» (nadie los ha puesto) y «esta pestaña está vacía» (los hay,
  // pero en otra página) son cosas distintas y se dicen distinto.
  const layoutHasWidgets = session.layout.pages.some((p) => p.widgets.length > 0);

  return (
    // En modo lienzo la pantalla es del diseño: el lienzo ocupa todo el alto y el nombre del
    // layout no se pinta encima (el autor ya pone el suyo dentro), aunque sigue ahí para el
    // lector de pantalla.
    <div className={page.canvas ? "runtime canvas-mode" : "runtime"}>
      <header>
        <h1 className={page.canvas ? "sr-only" : undefined}>{session.layout.name}</h1>
        {/* Con el flujo caído lo que se ve en pantalla es del pasado. Hay que decirlo.
            Mientras se abre no se dice nada: un aviso que parpadea en cada carga no se lee. */}
        {live.connected === false && <span className="badge warning offline">{tr("sin conexión", "offline")}</span>}
        {session.layout.pages.length > 1 && (
          <nav className="tabs">
            {session.layout.pages.map((p, i) => (
              <button key={p.id} className={i === pageIndex ? "tab active" : "tab"} onClick={() => setPageIndex(i)}>
                {p.title}
              </button>
            ))}
          </nav>
        )}
      </header>

      {panelReadonly && (
        <p className="banner readonly">{tr("Panel de solo lectura: muestra el estado de la sala, pero no permite controlar los equipos.", "Read-only panel: it shows the status of the room, but cannot control the devices.")}</p>
      )}

      {page.widgets.length === 0 ? (
        <div className="empty">
          {layoutHasWidgets ? (
            <p className="muted">{tr("Esta pestaña todavía no tiene controles.", "This tab has no controls yet.")}</p>
          ) : (
            <>
              <p>{tr("Este panel aún no tiene controles.", "This panel has no controls yet.")}</p>
              <p className="muted small">{tr("Añádelos desde el editor y aparecerán aquí solos.", "Add them in the editor and they will appear here by themselves.")}</p>
            </>
          )}
        </div>
      ) : (
        <PageSurface page={page} devices={live.devices}>
          {(widget, style, vertical) => {
            const statusRef = statusRefOf(widget);
            const steps = stepsOf(widget, session.macros);
            return (
              <WidgetCell
                key={widget.id}
                widget={widget}
                // El modo lienzo posiciona en absoluto (px sobre el lienzo); el de rejilla, por
                // celdas. La caja la calcula el padre; la celda solo pinta dentro.
                style={style}
                vertical={vertical}
                credential={credential}
                brokenReason={broken.get(widget.id)}
                readonly={isReadonly(widget, session)}
                // El motivo de «solo lectura» ya se dijo arriba una vez; no se repite por widget.
                explainReadonly={!panelReadonly}
                // El candado es del servidor: un equipo puede estar ocupado porque lo pulsó otra
                // tablet. Una macro está ocupada si lo está cualquiera de sus equipos; un elemento
                // con `action`, si lo está el suyo (refsOfWidget ya cuenta el action).
                busy={refsOfWidget(widget).some((ref) => live.busy.has(refKey(ref)))}
                snapshot={statusRef ? live.devices.get(refKey(statusRef)) : undefined}
                macro={steps && macroState(steps, live.devices)}
              />
            );
          }}
        </PageSurface>
      )}
    </div>
  );
}

/**
 * La superficie de una página. Un lienzo se recoloca para esta pantalla (`adapt.ts`), salvo que se
 * pida fijo o lleve cosas encima de otras. En **modo rejilla** (`columns`, layout v1) es la rejilla de
 * siempre. En **modo lienzo** (`page.canvas`) es un lienzo de tamaño fijo escalado uniforme al
 * viewport de la tablet (letterbox): el fondo y los elementos posicionados en px cuadran a
 * cualquier resolución. El fondo de página se pinta en ambos.
 */
function PageSurface({
  page,
  devices,
  children,
}: {
  page: Page;
  devices: ReadonlyMap<string, StatusSnapshot>;
  children: (widget: Widget, style: React.CSSProperties, vertical?: boolean) => React.ReactNode;
}) {
  const [ref, size] = useElementSize<HTMLDivElement>();
  const bg = backgroundStyle(page.background);

  if (!page.canvas) {
    return (
      <main className="grid" style={{ gridTemplateColumns: `repeat(${page.columns}, 1fr)`, ...bg }}>
        {page.widgets.map((w) => children(w, positionStyle(w, page)))}
      </main>
    );
  }

  const adapted = adaptPage(page, size.width, size.height);
  if (adapted) {
    const down = adapted.titles.filter((t) => t.refs.some((r) => isDown(devices.get(refKey(r)))));
    const titled = new Set(adapted.titles.flatMap((t) => t.widgets));
    return (
      <div className="canvas-stage adapted" ref={ref} style={bg}>
        <div className="canvas-surface" style={{ height: adapted.height }}>
          {adapted.titles.map(({ card }) => (
            <div key={`${card.x} ${card.y}`} className="block-card" style={{ left: card.x, top: card.y, width: card.w, height: card.h }} />
          ))}
          {page.widgets.map((w) => {
            const box = adapted.boxes.get(w.id);
            if (!box) return null;
            // El aviso va al final de la línea del título: que no lo pise.
            const shown = down.some((t) => t.box === box) ? { ...box, w: box.w - DOWN_W } : box;
            return children(withFont(w, box.font), { ...boxStyle(shown), ...(titled.has(w.id) ? { "--dot": "none" } : {}) }, box.vertical === true);
          })}
          {adapted.notes.map((n) => <p key={n.id} className="preset-note" style={noteStyle(n)}>{n.text}</p>)}
          {down.map(({ box }) => (
            <span key={`${box.x} ${box.y}`} className="block-down" style={{ top: box.y, height: box.h, left: box.x + box.w - DOWN_W, width: DOWN_W }}>{tr("No responde", "Not responding")}</span>
          ))}
        </div>
      </div>
    );
  }

  const { w, h } = page.canvas;
  // `1` mientras no se ha medido: en el primer pintado no hay tamaño y dividir daría NaN.
  const scale = size.width > 0 && size.height > 0 ? Math.min(size.width / w, size.height / h) : 1;

  return (
    <div className="canvas-stage" ref={ref}>
      <div
        className="canvas-surface"
        style={{ width: w, height: h, transform: `translate(-50%, -50%) scale(${scale})`, ...bg }}
      >
        {page.widgets.map((widget) => children(widget, positionStyle(widget, page)))}
        {drawnNotes(page).map((n) => <p key={n.id} className="preset-note" style={noteStyle(n)}>{n.text}</p>)}
      </div>
    </div>
  );
}

const DOWN_W = 100;

function boxStyle({ x, y, w, h, font }: Box): React.CSSProperties {
  return { position: "absolute", left: x, top: y, width: w, height: h, fontSize: font };
}

/** El tamaño de letra del dibujo es para el lienzo; en otra pantalla manda el suyo. */
function withFont(widget: Widget, fontSize: number): Widget {
  return widget.kind === "label" ? { ...widget, style: { ...widget.style, fontSize } } : widget;
}

/** Se ha preguntado y no contesta. Sin noticias todavía no se afirma nada. */
function isDown(snapshot: StatusSnapshot | undefined): boolean {
  if (!snapshot || snapshot.at === 0) return false;
  return snapshot.error !== undefined || snapshot.status?.reachable === false;
}

/** La caja de un widget: celda de rejilla, o rectángulo absoluto en px sobre el lienzo. */
function positionStyle(widget: Widget, page: Page): React.CSSProperties {
  if (!page.canvas) return { gridColumn: `span ${widget.w}`, gridRow: `span ${widget.h}` };
  return {
    position: "absolute",
    left: widget.x,
    top: widget.y,
    width: widget.w,
    height: widget.h,
    zIndex: widget.z ?? 0,
  };
}

/** El equipo cuyo estado se pinta en esta celda: el suyo, o el de su `action` si es presentacional. */
function statusRefOf(widget: Widget): DeviceRef | undefined {
  if ("ref" in widget) return widget.ref;
  return actionOf(widget)?.ref;
}

/** Mide su elemento con un `ResizeObserver`. El lienzo se reescala cuando cambia el viewport. */
function useElementSize<T extends HTMLElement>() {
  const ref = useRef<T | null>(null);
  const [size, setSize] = useState({ width: 0, height: 0 });
  useEffect(() => {
    const el = ref.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver((entries) => {
      const rect = entries[0]!.contentRect;
      setSize({ width: rect.width, height: rect.height });
    });
    observer.observe(el);
    return () => observer.disconnect();
  }, []);
  return [ref, size] as const;
}

/** Un token de solo lectura no ejecuta comandos: se esconde la acción en vez de fallar con 403. */
function isReadonly(widget: Widget, session: PanelSession): boolean {
  // `refsOfWidget` incluye el equipo del `action` de un elemento presentacional, así que una
  // etiqueta o un icono con binding también se atenúan si su servidor es de solo lectura.
  return refsOfWidget(widget).some((ref) => session.capabilities[ref.serverId] === "readonly");
}

/**
 * Los widgets que ejecutan algo. Un texto, un espaciador o un estado no tienen acción que negar;
 * un elemento presentacional cuenta solo si lleva `action` (uno decorativo, no).
 */
function isActionable(widget: Widget): boolean {
  return (
    widget.kind === "button" ||
    widget.kind === "slider" ||
    widget.kind === "macro" ||
    widget.kind === "matrix" ||
    actionOf(widget) !== undefined ||
    gestureActionsOf(widget).length > 0
  );
}

/**
 * El panel entero es de solo lectura cuando tiene algún control y todos apuntan a servidores
 * de solo lectura. Sin controles no es «de solo lectura» —no hay nada que negar—, así que un
 * tablero de puro estado no dispara el aviso.
 */
function isPanelReadonly(session: PanelSession): boolean {
  let hasActionable = false;
  for (const page of session.layout.pages) {
    for (const widget of page.widgets) {
      if (!isActionable(widget)) continue;
      hasActionable = true;
      if (!isReadonly(widget, session)) return false;
    }
  }
  return hasActionable;
}

const ERROR_MS = 8000;

interface CellProps {
  widget: Widget;
  credential: string;
  brokenReason: string | undefined;
  readonly: boolean;
  explainReadonly: boolean;
  busy: boolean;
  snapshot: StatusSnapshot | undefined;
  /** Si es una macro, cómo está la sala respecto a ella. */
  macro?: MacroState | undefined;
  /** La caja del widget (celda de rejilla o rectángulo del lienzo), calculada por el padre. */
  style?: React.CSSProperties;
  /** Un fader de pie, como en la mesa. */
  vertical?: boolean;
}

const buttonState = (widget: Extract<Widget, { kind: "button" }>, snapshot: StatusSnapshot | undefined) => {
  const flag = widget.statusKey ? snapshot?.status?.[widget.statusKey] : undefined;
  return typeof flag === "boolean" ? flag : stateOf(snapshot?.status, widget.command);
};

/** Una tele tarda en decir que está encendida. Lo demás, si lo dice, lo dice enseguida. */
const POWER_WAIT_MS = 45_000;
const WAIT_MS = 10_000;

/** Lo que está esperando a que el equipo lo confirme. Otra orden de lo mismo la deja sin sentido. */
const awaited = new Map<string, () => void>();

/** Desde que se manda hasta que el equipo dice que ya está. Si no lo dice, se avisa. */
function useConfirmation(widget: Widget, active: boolean | undefined, macro: MacroState | undefined, warn: (text: string) => void) {
  const [waiting, setWaiting] = useState(false);
  const now = useRef({ widget, active, macro, warn });
  now.current = { widget, active, macro, warn };

  const wait = useCallback(() => {
    const { widget: w, active: on, macro: m } = now.current;
    if (w.kind !== "button" && w.kind !== "macro") return;
    const key = w.kind === "macro" || m ? "macro" : `${refKey(w.ref)} ${familyOf(w.command)}`;
    awaited.get(key)?.();
    awaited.delete(key);
    if (on === true || (on === undefined && !(w.kind === "button" && w.statusKey))) return;
    awaited.set(key, () => setWaiting(false));
    setWaiting(true);
  }, []);

  useEffect(() => {
    if (!waiting) return;
    if (active === true) {
      setWaiting(false);
      return;
    }
    const w = now.current.widget;
    const family = w.kind === "button" && !now.current.macro ? familyOf(w.command) : "macro";
    const timer = setTimeout(
      () => {
        setWaiting(false);
        const { active: on, macro: m, warn: say } = now.current;
        // Sin noticias no se afirma nada; de un preset tampoco: hay cámaras que no lo dicen siempre.
        if (on !== false || family === "preset") return;
        say(m ? tr(`Sin confirmar: ${m.missing.map(deviceTitle).join(", ")}`, `Not confirmed: ${m.missing.map(deviceTitle).join(", ")}`) : tr("Enviado, pero el equipo no confirma que lo haya hecho.", "Sent, but the device does not confirm that it has done it."));
      },
      family === "power" || family === "macro" ? POWER_WAIT_MS : WAIT_MS,
    );
    return () => clearTimeout(timer);
  }, [waiting, active === true]);

  return { waiting, wait };
}

export function WidgetCell({
  widget,
  credential,
  brokenReason,
  readonly,
  explainReadonly,
  busy,
  snapshot,
  macro,
  style = {},
  vertical,
}: CellProps) {
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // El equipo respondió que el fallo es transitorio (502 `retryable`): guardamos el valor
  // con el que se lanzó para poder reintentar la misma acción sin adivinarlo.
  const [retry, setRetry] = useState<{ value?: number; trigger?: Trigger } | null>(null);
  // El aviso de «mantener pulsado»: salta al cumplirse el tiempo, con el dedo aún puesto.
  const [notice, setNotice] = useState<HoldNoticeState | null>(null);

  // El equipo dice si es lo que está puesto: la entrada activa, encendido.
  const active = macro ? macro.on : widget.kind === "button" ? buttonState(widget, snapshot) : undefined;
  const { waiting, wait } = useConfirmation(widget, active, macro, setError);

  // El aviso tapa parte de la pantalla: se quita solo.
  useEffect(() => {
    if (error === null) return;
    const timer = setTimeout(() => setError(null), ERROR_MS);
    return () => clearTimeout(timer);
  }, [error]);

  /** Ejecuta el widget. Devuelve si salió bien, para que el aviso de `hold` lo cuente. */
  const run = useCallback(
    async (value?: number, trigger?: Trigger): Promise<boolean> => {
      setPending(true);
      setError(null);
      setRetry(null);
      try {
        const { results } =
          trigger === undefined
            ? await executeWidget(credential, widget.id, value)
            : await executeWidget(credential, widget.id, value, trigger);
        // Una macro responde 200 aunque algún paso falle: apagó lo que pudo. Se cuenta lo
        // que no, en vez de callarlo o de fingir que todo salió.
        const fallidos = failedSteps(results);
        if (fallidos.length > 0) {
          setError(tr(`${fallidos.length} de ${results.length} no respondieron: ${fallidos[0]!.error.message}`, `${fallidos.length} of ${results.length} did not respond: ${fallidos[0]!.error.message}`));
          return false;
        }
        if (value === undefined && (trigger === undefined || trigger === "press")) wait();
        return true;
      } catch (err) {
        // Un botón o un slider fallan con 502: no es «error del sistema», es «el equipo no
        // respondió». Es el fallo más común en producción: un proyector desenchufado.
        setError(err instanceof ApiError ? err.message : tr("No se pudo ejecutar.", "It could not be done."));
        // El servidor marca `retryable` cuando el equipo puede volver: se ofrece reintentar,
        // en vez de dejar al operador pulsando a ciegas. No se reintenta solo: encolar detrás
        // del candado `busy` sin que nadie lo pida duplica comandos.
        if (err instanceof ApiError && err.retryable) setRetry({ value, trigger });
        return false;
      } finally {
        setPending(false);
      }
    },
    [credential, widget.id, wait],
  );

  // Gestos (P7): mantener pulsado (grabar un preset) y soltar (parar la cámara). Un hook no
  // puede ir detrás de los `return` de abajo, así que se monta siempre; sin gestos no se usa.
  const hold = "hold" in widget ? widget.hold : undefined;
  const momentary = "release" in widget && widget.release !== undefined;
  const hasPress = widget.kind === "button" || widget.kind === "macro" || actionOf(widget) !== undefined;
  const confirmText = "confirm" in widget ? widget.confirm : actionOf(widget)?.confirm;

  const holdName = "label" in widget && widget.label ? widget.label : tr("lo guardado", "what is saved");
  const save = async () => {
    const message = hold?.message || (hold?.ask ? tr(`Guardado: ${holdName}`, `Saved: ${holdName}`) : tr("Guardado", "Saved"));
    setNotice({ state: "sending", message: hold?.ask ? tr("Guardando…", "Saving…") : message });
    const ok = await run(undefined, "hold");
    setNotice(ok ? { state: "done", message } : { state: "failed", message: tr("No se pudo guardar", "Could not save") });
  };

  const gesture = usePressGesture(
    { holdMs: hold ? holdMsOf(hold) : undefined, momentary },
    async (trigger) => {
      if (trigger === "press") {
        // Un elemento que solo graba (sin acción de toque): un toque corto no hace nada.
        if (!hasPress) return;
        // La confirmación es del toque; mantener ya es un gesto deliberado.
        if (!momentary && confirmText && !confirm(confirmText)) return;
        await run();
        return;
      }
      if (trigger === "hold") {
        navigator.vibrate?.(60);
        // Grabar encima del ajuste de la sala se pregunta; un preset de cámara, no.
        if (hold?.ask) setNotice({ state: "ask", message: tr(`¿Cambiar «${holdName}»?`, `Replace “${holdName}”?`) });
        else await save();
        return;
      }
      await run(undefined, "release");
    },
  );
  const usesGestures = hold !== undefined || momentary;

  /** Atributos del control que se pulsa: gestos si los tiene, el `onClick` de siempre si no. */
  const pressProps = (onTap: () => void): PressProps =>
    usesGestures
      ? {
          ...gesture.handlers,
          className: gesture.holding ? "gesture holding" : "gesture",
          style: hold ? ({ "--hold-ms": `${holdMsOf(hold)}ms` } as React.CSSProperties) : undefined,
        }
      : { onClick: onTap };

  const noticeView = notice && <HoldNotice notice={notice} fingerDown={gesture.active} onSave={() => void save()} onClose={() => setNotice(null)} />;

  if (widget.kind === "text") {
    return (
      <div className={widget.size === "title" ? "cell title" : "cell text"} style={style}>
        {widget.text}
      </div>
    );
  }
  if (widget.kind === "spacer") return <div style={style} />;
  if (widget.kind === "status") return <StatusCell widget={widget} snapshot={snapshot} style={style} />;

  if (widget.kind === "matrix") {
    // Ni se apaga mientras manda, ni porque le falte un cruce: los demás siguen valiendo.
    const px = (n: unknown, or: number) => (typeof n === "number" ? n : or);
    return (
      <div className="matrix-cell" style={style} title={brokenReason}>
        <Matrix widget={widget} width={px(style.width, 800)} height={px(style.height, 500)} disabled={readonly} snapshot={snapshot}
          send={async (commands) => (await routeMatrix(credential, widget.id, commands)).results} />
      </div>
    );
  }

  // `busy` sí deshabilita: hay un comando en vuelo sobre ese equipo (lo lanzó esta tablet o
  // cualquier otra) y el driver lo serializa. Encolar detrás es pedir un comando que tardará.
  //
  // Con el dedo puesto en un gesto no se deshabilita: un botón deshabilitado no recibe el
  // `pointerup`, y el «soltar» que para la cámara no llegaría nunca.
  // Una flecha se pulsa a toques seguidos: ni se apaga ni parpadea entre uno y otro.
  const inFlight = (pending || busy) && !gesture.active && !momentary;
  const disabled = inFlight || brokenReason !== undefined || readonly;
  const title = brokenReason ?? (readonly && explainReadonly ? tr("Este servidor es de solo lectura", "This server is read-only") : undefined);

  const upright = vertical ?? isStanding(widget);
  if (widget.kind === "slider" && (widget.mute || upright)) {
    // Un fader se mueve de continuo: ni se apaga ni parpadea con cada orden que manda.
    return (
      <div className="cell strip-cell" style={style} title={title}>
        <Strip widget={widget} vertical={upright} disabled={brokenReason !== undefined || readonly} snapshot={snapshot} send={run} />
        {error && <p className="error small failed">{error}</p>}
      </div>
    );
  }

  if (widget.kind === "slider") {
    return (
      <div className="cell slider" style={style} title={title}>
        <label>
          <Reachable snapshot={snapshot} compact /> {widget.label}
        </label>
        <Slider widget={widget} disabled={disabled} snapshot={snapshot} onCommit={run} />
        {error && (
          <p className="error small failed">
            {error}
            {retry && (
              <button className="link" disabled={disabled} onClick={() => void run(retry.value, retry.trigger)}>{tr("Reintentar", "Retry")}</button>
            )}
          </p>
        )}
      </div>
    );
  }

  if (widget.kind === "button" || widget.kind === "macro") {
    // Con sitio, el icono va encima del texto.
    const tall = typeof style.height === "number" && style.height >= 84;
    return (
      <div className="cell control" style={style} title={title}>
        <PressButton
          base={["action", active && "active", waiting && "waiting", widget.icon && (tall ? "tall" : "wide")].filter(Boolean).join(" ")}
          pressed={active}
          aria-busy={waiting}
          disabled={disabled}
          {...pressProps(() => {
            if (widget.confirm && !confirm(widget.confirm)) return;
            void run();
          })}
        >
          {widget.icon && <AvIcon id={widget.icon} className="with-text" />}
          <span className={iconOnly(widget) ? "sr-only" : undefined}>{inFlight ? "…" : widget.label}</span>
        </PressButton>
        {noticeView}
        {/* El equipo caído **no** deshabilita el botón: el estado tiene hasta cinco segundos
            de retraso, y quien está de pie delante de la pantalla sabe más que nosotros. */}
        <Reachable snapshot={snapshot} compact />
        {brokenReason && <p className="error small">{brokenReason}</p>}
        {error && (
          <p className="error small failed">
            {error}
            {retry && (
              <button className="link" disabled={disabled} onClick={() => void run(retry.value, retry.trigger)}>{tr("Reintentar", "Retry")}</button>
            )}
          </p>
        )}
      </div>
    );
  }

  // Elementos presentacionales de v2 (label/image/icon). El estilo del elemento se funde con la
  // caja que calculó el padre. Con `action` es un control (se pulsa y ejecuta, con el mismo
  // andamiaje de busy/readonly/roto/reintento que un botón); sin `action` es pura decoración.
  const action = actionOf(widget);
  const boxStyle = { ...style, ...elementStyleToCss("style" in widget ? widget.style : undefined) };

  const content =
    widget.kind === "image" ? (
      <img className="element-media" src={assetUrl(widget.assetId)} alt="" style={{ objectFit: widget.fit }} />
    ) : widget.kind === "icon" ? (
      <AvIcon id={widget.iconId} className="element-media" size="100%" />
    ) : (
      <span className="element-label">
        {widget.icon && <AvIcon id={widget.icon} className="with-text" />}
        {widget.text}
      </span>
    );

  if (!action && !usesGestures) {
    return (
      <div className={`element ${widget.kind}`} style={boxStyle} title={title}>
        {content}
      </div>
    );
  }

  return (
    <div className={`element ${widget.kind} bound`} style={boxStyle} title={title}>
      <PressButton
        base="element-button"
        disabled={disabled}
        {...pressProps(() => {
          if (action?.confirm && !confirm(action.confirm)) return;
          void run();
        })}
      >
        {content}
      </PressButton>
      {noticeView}
      {brokenReason && <p className="error small">{brokenReason}</p>}
      {error && (
        <p className="error small failed">
          {error}
          {retry && (
            <button className="link" disabled={disabled} onClick={() => void run(retry.value, retry.trigger)}>{tr("Reintentar", "Retry")}</button>
          )}
        </p>
      )}
    </div>
  );
}

type PressProps = Partial<GestureHandlers> & { className?: string; style?: React.CSSProperties };

/** El botón de un control, con gestos o con `onClick`. `base` es su clase de siempre. */
function PressButton({
  base,
  className,
  children,
  pressed,
  ...rest
}: PressProps & { base: string; disabled: boolean; pressed?: boolean | undefined; "aria-busy"?: boolean; children: React.ReactNode }) {
  return (
    <button className={className ? `${base} ${className}` : base} aria-pressed={pressed} {...rest}>
      {children}
    </button>
  );
}

type HoldNoticeState = { state: "ask" | "sending" | "done" | "failed"; message: string };

/** Lo que tarda en cerrarse solo el aviso cuando salió bien. Un fallo se queda hasta que se cierra. */
const HOLD_NOTICE_MS = 2500;

/**
 * El aviso de «mantener pulsado». Salta en cuanto se cumple el tiempo —con el dedo aún puesto—
 * porque es lo que le dice a quien lo mantiene que ya puede soltar; después confirma lo que
 * contestó el equipo, o dice que falló.
 *
 * Va en un portal sobre `body`: el lienzo se escala con `transform`, y dentro de un ancestro
 * transformado un `position: fixed` deja de ser relativo a la pantalla.
 */
function HoldNotice({ notice, fingerDown, onSave, onClose }: {
  notice: HoldNoticeState;
  /** Sigue pulsando el botón del mando: levantar el dedo no puede contestar a la pregunta. */
  fingerDown: boolean;
  onSave: () => void;
  onClose: () => void;
}) {
  useEffect(() => {
    if (notice.state !== "done") return;
    const timer = setTimeout(onClose, HOLD_NOTICE_MS);
    return () => clearTimeout(timer);
  }, [notice.state, onClose]);

  return createPortal(
    <div className="hold-notice-backdrop" onClick={notice.state === "sending" || notice.state === "ask" ? undefined : onClose}>
      <div className={`hold-notice ${notice.state}`} role={notice.state === "ask" ? "alertdialog" : notice.state === "failed" ? "alert" : "status"} aria-label={notice.state === "ask" ? notice.message : undefined}>
        <span className="hold-notice-mark" aria-hidden="true">
          {notice.state === "done" ? "✓" : notice.state === "failed" ? "!" : notice.state === "ask" ? "?" : "…"}
        </span>
        <strong>{notice.message}</strong>
        {notice.state === "ask" && (
          <>
            <span className="muted small">{tr("Lo que tenía guardado se pierde, y queda lo que hay puesto ahora.", "What was stored is lost, and replaced with what is set now.")}</span>
            <div className="hold-notice-answer">
              <button disabled={fingerDown} onClick={onClose}>{tr("Cancelar", "Cancel")}</button>
              <button className="danger" disabled={fingerDown} onClick={onSave}>{tr("Sí, cambiar", "Yes, replace")}</button>
            </div>
          </>
        )}
        {notice.state === "sending" && fingerDown && <span className="muted small">{tr("Ya puedes soltar", "You can let go now")}</span>}
        {notice.state === "failed" && <span className="muted small">{tr("El equipo no lo confirmó. Inténtalo de nuevo.", "The device did not confirm it. Try again.")}</span>}
      </div>
    </div>,
    document.body,
  );
}

/**
 * `reachable` es la única clave de `status` que ponen todos los drivers (§4.4), y por eso
 * es la única que se pinta con forma propia. El resto del mapa es abierto y se muestra tal
 * cual: un driver nuevo traerá claves que hoy no existen y deben aparecer igual.
 */
function StatusCell({
  widget,
  snapshot,
  style,
}: {
  widget: Extract<Widget, { kind: "status" }>;
  snapshot: StatusSnapshot | undefined;
  style: React.CSSProperties;
}) {
  const entries = visibleEntries(snapshot, widget.keys);
  const motivo = typeof snapshot?.status?.["error"] === "string" ? snapshot.status["error"] : undefined;

  return (
    <div className="cell status" style={style}>
      <div className="status-head">
        <span className="muted">{widget.label ?? widget.ref.deviceId}</span>
        <Reachable snapshot={snapshot} />
      </div>

      {/* «No pude preguntar» y «pregunté y está caído» son cosas distintas, y se dicen distinto. */}
      {snapshot?.error && <p className="error small">{snapshot.error.message}</p>}
      {motivo && <p className="muted small">{motivo}</p>}

      {entries.length > 0 && (
        <dl className="status-map">
          {entries.map(([key, value]) => (
            <Fragment key={key}>
              <dt className="muted small">{key}</dt>
              <dd className="small">{formatValue(value)}</dd>
            </Fragment>
          ))}
        </dl>
      )}
    </div>
  );
}

function Reachable({ snapshot, compact = false }: { snapshot: StatusSnapshot | undefined; compact?: boolean }) {
  // Todavía no se sabe nada de este equipo: no se afirma que esté bien ni que esté mal.
  if (!snapshot || snapshot.at === 0) {
    return compact ? null : <span className="badge muted">{tr("sin datos", "no data")}</span>;
  }
  if (snapshot.error) {
    return compact ? (
      <span className="dot bad" title={snapshot.error.message} />
    ) : (
      <span className="badge bad">{tr("sin contacto", "no contact")}</span>
    );
  }

  const reachable = snapshot.status?.reachable;
  if (reachable === undefined) return compact ? null : <span className="badge muted">{tr("sin datos", "no data")}</span>;

  if (compact) return reachable ? null : <span className="dot bad" title={tr("El equipo no responde", "The device is not responding")} />;
  return <span className={reachable ? "badge ok" : "badge bad"}>{reachable ? tr("en línea", "online") : tr("no responde", "not responding")}</span>;
}

/** `reachable` y `error` ya se pintan aparte; el resto del mapa va tal cual, en su orden. */
function visibleEntries(snapshot: StatusSnapshot | undefined, keys: string[] | undefined): [string, unknown][] {
  const status = snapshot?.status;
  if (!status) return [];

  const shown = (keys ?? Object.keys(status)).filter((key) => key !== "reachable" && key !== "error");
  return shown.filter((key) => key in status).map((key) => [key, status[key]]);
}

function formatValue(value: unknown): string {
  if (typeof value === "boolean") return value ? tr("sí", "yes") : "no";
  if (typeof value === "string" || typeof value === "number") return String(value);
  return JSON.stringify(value);
}

function Slider({
  widget,
  disabled,
  snapshot,
  onCommit,
}: {
  widget: Extract<Widget, { kind: "slider" }>;
  disabled: boolean;
  snapshot: StatusSnapshot | undefined;
  onCommit: (value: number) => void;
}) {
  // El valor que el equipo dice tener ahora mismo, si el editor declaró dónde publicarlo.
  const live = liveValue(widget, snapshot);

  // El valor que el dedo eligió, hasta que el equipo confirme otro. Es «pegajoso»: no se
  // suelta al soltar el dedo —eso haría saltar el mando al valor viejo durante los segundos
  // que tarda el siguiente sondeo—, sino cuando llega una lectura nueva. Y cuando llega, es
  // ya la que este comando provocó, así que no hay salto. Una lectura que la mueva otra
  // tablet, o el mando físico de la pared, también la suelta: el slider sigue a la verdad.
  const [local, setLocal] = useState<number | null>(null);
  useEffect(() => setLocal(null), [live]);

  const value = local ?? live ?? widget.min;
  // Muchos equipos no dicen su nivel: hasta que se toque no se sabe, y «0 %» sería mentira.
  const known = local !== null || live !== null;
  const shown = !known
    ? "—"
    : widget.display === "percent" ? `${Math.round(((value - widget.min) / (widget.max - widget.min)) * 100)}%` : value;

  return (
    <>
      <input
        type="range"
        min={widget.min}
        max={widget.max}
        step={widget.step}
        value={value}
        disabled={disabled}
        onChange={(e) => setLocal(Number(e.target.value))}
        // Al soltar, no en cada píxel: arrastrar un slider dispararía cien comandos sobre
        // un socket que los serializa, y el equipo tardaría minutos en alcanzarlos.
        onPointerUp={() => onCommit(value)}
        onKeyUp={() => onCommit(value)}
      />
      <span className="muted small">{shown}</span>
    </>
  );
}

/** El valor actual del equipo según su `status`, acotado al rango del slider. `null` si no se sabe. */
function liveValue(widget: Extract<Widget, { kind: "slider" }>, snapshot: StatusSnapshot | undefined): number | null {
  if (!widget.statusKey || snapshot?.status == null) return null;
  const raw = snapshot.status[widget.statusKey];
  if (typeof raw !== "number" || !Number.isFinite(raw)) return null;
  return Math.min(widget.max, Math.max(widget.min, raw));
}
