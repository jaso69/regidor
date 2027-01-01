import { type StatusSnapshot, type Trigger, type Widget } from "@jaso-panel/shared";
import { useEffect, useRef, useState } from "react";
import { tr } from "../idioma.js";

type SliderWidget = Extract<Widget, { kind: "slider" }>;

/** Mientras se arrastra se oye el cambio: se manda como mucho uno cada tanto, y siempre el último. */
const LIVE_MS = 100;
/** Las luces van por un bus o una radio lentos: menos órdenes. */
const LIGHT_MS = 250;
/** Un fader tumbado está en una lista que se desplaza: hasta aquí, el dedo puede estar solo de paso. */
const PASSING_PX = 8;

/** Los decibelios de un fader M32/X32, que en la mesa va de 0 a 1 en cuatro tramos. */
export function faderDb(f: number): string {
  if (f <= 0) return "−∞ dB";
  const db = f >= 0.5 ? f * 40 - 30 : f >= 0.25 ? f * 80 - 50 : f >= 0.0625 ? f * 160 - 70 : f * 480 - 90;
  const text = Math.abs(db) < 0.05 ? "0" : Math.abs(db) < 9.95 ? db.toFixed(1).replace(".", tr(",", ".")) : db.toFixed(0);
  return `${db >= 0.05 ? "+" : ""}${text.replace("-", "−")} dB`;
}

export interface StripProps {
  widget: SliderWidget;
  vertical: boolean;
  disabled: boolean;
  snapshot: StatusSnapshot | undefined;
  send: (value?: number, trigger?: Trigger) => Promise<boolean>;
}

/** Un canal de una mesa o una luz: su nombre, su fader y su botón de silencio o de apagar. */
export function Strip({ widget, vertical, disabled, snapshot, send }: StripProps) {
  const live = readNumber(snapshot, widget.statusKey);
  const liveMuted = readFlag(snapshot, widget.mute?.statusKey);
  const [local, setLocal] = useState<number | null>(null);
  const [localMuted, setLocalMuted] = useState<boolean | null>(null);
  const drag = useRef<{ from: number; at: number; length: number; moving: boolean } | null>(null);
  const track = useRef<HTMLDivElement>(null);

  // Lo que dice el equipo manda, salvo con el dedo puesto. Si no lo dice, vale lo último que se pidió.
  useEffect(() => { if (!drag.current && live !== null) setLocal(null); }, [live, snapshot?.at]);
  useEffect(() => { if (liveMuted !== null) setLocalMuted(null); }, [liveMuted, snapshot?.at]);
  const light = widget.mute?.light === true;

  const value = local ?? live;
  const muted = localMuted ?? liveMuted;
  const range = widget.max - widget.min;
  const share = value === null ? 0 : (value - widget.min) / range;

  // Una orden en vuelo como mucho; al volver sale la última posición, si ha cambiado.
  // Sin silencio no es un fader de sonido ni una luz, sino un volumen o un brillo de una pantalla:
  // su conexión es lenta, y se manda al soltar, no mientras se arrastra.
  const onRelease = widget.mute === undefined;
  const waiting = useRef<number | null>(null);
  const release = () => {
    drag.current = null;
    if (waiting.current !== null) void push(waiting.current);
    waiting.current = null;
  };
  const next = useRef<number | null>(null);
  const flying = useRef(false);
  const push = async (v: number) => {
    next.current = v;
    if (flying.current) return;
    flying.current = true;
    while (next.current !== null) {
      const now = next.current;
      next.current = null;
      const [ok] = await Promise.all([send(now), new Promise((r) => setTimeout(r, light ? LIGHT_MS : LIVE_MS))]);
      if (!ok) {
        next.current = null;
        setLocal(null);
      }
    }
    flying.current = false;
  };
  const move = (v: number) => {
    const stepped = Math.round(Math.min(widget.max, Math.max(widget.min, v)) / widget.step) * widget.step;
    const clean = Number(Math.min(widget.max, stepped).toFixed(4));
    if (clean === value) return;
    setLocal(clean);
    if (light) setLocalMuted(clean <= widget.min);
    if (onRelease && drag.current) waiting.current = clean;
    else void push(clean);
  };

  const shown = value === null ? "—" : widget.display === "db" ? faderDb(value) : widget.display === "percent" ? `${Math.round(share * 100)}%` : String(value);
  const at = (e: React.PointerEvent) => (vertical ? -e.clientY : e.clientX);

  return (
    <div className={`strip${vertical ? " vertical" : ""}${light ? " light" : ""}${muted ? " muted-on" : ""}`}>
      <span className="strip-name">{widget.label}</span>
      <span className="strip-value">{shown}</span>
      <div
        ref={track}
        className="strip-track"
        role="slider"
        tabIndex={disabled ? -1 : 0}
        aria-label={widget.label}
        aria-orientation={vertical ? "vertical" : "horizontal"}
        aria-valuemin={widget.min}
        aria-valuemax={widget.max}
        aria-valuenow={value ?? undefined}
        aria-valuetext={shown}
        aria-disabled={disabled}
        onPointerDown={(e) => {
          if (disabled) return;
          const box = track.current!.getBoundingClientRect();
          // Se mueve desde donde está: apoyar el dedo no puede dar un golpe de volumen.
          drag.current = { from: value ?? widget.min, at: at(e), length: Math.max(1, (vertical ? box.height : box.width) - KNOB), moving: vertical };
          e.currentTarget.setPointerCapture?.(e.pointerId);
        }}
        onPointerMove={(e) => {
          const d = drag.current;
          if (!d) return;
          if (!d.moving) {
            if (Math.abs(at(e) - d.at) < PASSING_PX) return;
            d.moving = true;
            d.at = at(e);
          }
          move(d.from + ((at(e) - d.at) / d.length) * range);
        }}
        onPointerUp={release}
        onPointerCancel={release}
        onKeyDown={(e) => {
          const way = e.key === "ArrowUp" || e.key === "ArrowRight" ? 1 : e.key === "ArrowDown" || e.key === "ArrowLeft" ? -1 : 0;
          if (disabled || way === 0) return;
          e.preventDefault();
          move((value ?? widget.min) + way * range * 0.02);
        }}
      >
        {widget.display === "db" && <i className="strip-zero" style={place(vertical, 0.75)} />}
        <i className="strip-fill" style={vertical ? { height: `calc(${KNOB / 2}px + (100% - ${KNOB}px) * ${share})` } : { width: `calc(${KNOB / 2}px + (100% - ${KNOB}px) * ${share})` }} />
        {value !== null && <i className="strip-knob" style={place(vertical, share)} />}
      </div>
      {widget.mute && (
        <button
          className="strip-mute"
          disabled={disabled}
          aria-pressed={muted ?? undefined}
          onClick={() => {
            const to = !muted;
            setLocalMuted(to);
            if (light) setLocal(to ? widget.min : widget.max);
            void send(undefined, to ? "mute" : "unmute").then((ok) => {
              if (ok) return;
              setLocalMuted(null);
              if (light) setLocal(null);
            });
          }}
        >
          {light ? (muted ? tr("Encender", "Turn on") : tr("Apagar", "Turn off")) : muted ? tr("Silenciado", "Muted") : tr("Silenciar", "Mute")}
        </button>
      )}
    </div>
  );
}

const KNOB = 26;

/** El centro del mando a esa altura: no se sale por los extremos. */
function place(vertical: boolean, share: number): React.CSSProperties {
  const at = `calc(${KNOB / 2}px + (100% - ${KNOB}px) * ${share})`;
  return vertical ? { bottom: at } : { left: at };
}

function readNumber(snapshot: StatusSnapshot | undefined, key: string | undefined): number | null {
  const raw = key ? snapshot?.status?.[key] : undefined;
  return typeof raw === "number" && Number.isFinite(raw) ? raw : null;
}

function readFlag(snapshot: StatusSnapshot | undefined, key: string | undefined): boolean | null {
  const raw = key ? snapshot?.status?.[key] : undefined;
  return typeof raw === "boolean" ? raw : null;
}
