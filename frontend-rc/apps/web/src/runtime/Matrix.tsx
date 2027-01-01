import { crossCommand, type MatrixWidget, type StatusSnapshot, type StepResult } from "@jaso-panel/shared";
import { useEffect, useState } from "react";
import { inputColor, matrixFit, MATRIX_BAR, MATRIX_GAP, MATRIX_HEAD, MATRIX_MID } from "./matrix.js";

/** Lo que se espera a que el equipo diga que ya está. */
const CONFIRM_MS = 10_000;

export interface MatrixProps {
  widget: MatrixWidget;
  width: number;
  height: number;
  disabled: boolean;
  snapshot: StatusSnapshot | undefined;
  /** Manda los cruces de una vez. Falla entera, o dice qué pasó con cada uno. */
  send: (commands: string[]) => Promise<StepResult[]>;
}

type Routes = Readonly<Record<string, string>>;

/** La entrada que hay en una salida, según el equipo. `null` = ninguna; `undefined` = no lo dice. */
export function routedTo(widget: MatrixWidget, output: string, snapshot: StatusSnapshot | undefined): string | null | undefined {
  const status = snapshot?.status;
  if (!status || status.reachable === false) return undefined;
  const flags = widget.inputs.map((i) => status[crossCommand(output, i.key)]);
  const at = flags.indexOf(true);
  if (at >= 0) return widget.inputs[at]!.key;
  return flags.some((f) => f === false) ? null : undefined;
}

/**
 * Como en el frontal de una matriz: se toca una entrada, las salidas a las que va, y Enter. Hasta entonces
 * no se manda nada. Una salida solo tiene una entrada: manda la última que se le ha puesto.
 */
export function Matrix({ widget, width, height, disabled, snapshot, send }: MatrixProps) {
  const [picked, setPicked] = useState<string | null>(null);
  /** Lo marcado, sin mandar: de cada salida, su entrada. */
  const [pending, setPending] = useState<Routes>({});
  /** Lo mandado, hasta que el equipo lo confirma. Si no dice cómo está, es lo último que se sabe. */
  const [sent, setSent] = useState<Routes>({});
  const [sending, setSending] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const fit = matrixFit(width, height, widget.inputs.length, widget.outputs.length);
  const color = new Map(widget.inputs.map((i, n) => [i.key, inputColor(n)]));
  const inputName = new Map(widget.inputs.map((i) => [i.key, i.label]));
  const outputName = new Map(widget.outputs.map((o) => [o.key, o.label]));
  const live = new Map(widget.outputs.map((o) => [o.key, routedTo(widget, o.key, snapshot)]));
  // Un mando cambiado mientras se marcaba puede no tener ya esa salida o esa entrada.
  const marked = Object.entries(pending).filter(([o, i]) => outputName.has(o) && inputName.has(i));

  const drop = (routes: Routes, keys: string[]): Routes => Object.fromEntries(Object.entries(routes).filter(([o]) => !keys.includes(o)));

  // Confirmado: desde aquí manda lo que diga el equipo.
  const confirmed = Object.keys(sent).filter((o) => live.get(o) === sent[o]).join(" ");
  useEffect(() => {
    if (confirmed) setSent((s) => drop(s, confirmed.split(" ")));
  }, [confirmed]);

  // El equipo dice otra cosa, y ya ha tenido tiempo: se enseña lo que dice.
  const unconfirmed = Object.keys(sent).filter((o) => live.get(o) !== undefined && live.get(o) !== sent[o]).join(" ");
  useEffect(() => {
    if (!unconfirmed || sending) return;
    const timer = setTimeout(() => {
      const keys = unconfirmed.split(" ");
      setSent((s) => drop(s, keys));
      setError(`Enviado, pero el equipo no lo confirma: ${keys.map((o) => outputName.get(o) ?? o).join(", ")}`);
    }, CONFIRM_MS);
    return () => clearTimeout(timer);
  }, [unconfirmed, sending, sent]);

  useEffect(() => {
    if (error === null) return;
    const timer = setTimeout(() => setError(null), 8000);
    return () => clearTimeout(timer);
  }, [error]);

  const tapOutput = (output: string) => {
    if (picked === null) return setError("Toca antes una entrada");
    setError(null);
    setPending((p) => (p[output] === picked ? drop(p, [output]) : { ...p, [output]: picked }));
  };
  const cancel = () => {
    setPending({});
    setPicked(null);
  };
  const enter = async () => {
    if (marked.length === 0 || sending) return;
    setSending(true);
    setError(null);
    try {
      const results = await send(marked.map(([o, i]) => crossCommand(o, i)));
      const failed = results.flatMap((r) => (r.ok ? [] : [{ output: marked[r.step]![0], message: r.error.message }]));
      const bad = failed.map((f) => f.output);
      const done = marked.filter(([o]) => !bad.includes(o));
      setSent((s) => ({ ...s, ...Object.fromEntries(done) }));
      // Lo que ha fallado se queda marcado: Enter lo vuelve a intentar.
      setPending((p) => Object.fromEntries(Object.entries(p).filter(([o, i]) => !done.some(([x, y]) => x === o && y === i))));
      if (failed.length > 0) setError(`${bad.map((o) => outputName.get(o)).join(", ")}: ${failed[0]!.message}`);
      setPicked(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : "No se pudo ejecutar.");
    } finally {
      setSending(false);
    }
  };

  const shownIn = (o: string) => pending[o] ?? sent[o] ?? live.get(o) ?? undefined;
  const inUse = new Set(widget.outputs.map((o) => shownIn(o.key)));
  const hint = picked !== null ? `${inputName.get(picked) ?? ""}: toca sus salidas` : marked.length > 0 ? "Pulsa Enter para aplicar" : "Toca una entrada";
  const grid = (cols: number): React.CSSProperties => ({ gridTemplateColumns: `repeat(${cols}, ${fit.cell}px)`, gridAutoRows: fit.cell, gap: MATRIX_GAP });
  const head = { height: MATRIX_HEAD };
  const font = Math.round(Math.max(11, Math.min(19, fit.cell * 0.15)));

  return (
    <div className="matrix" style={{ fontSize: font }}>
      <div className={fit.beside ? "matrix-sides" : "matrix-sides stacked"} style={{ gap: fit.beside ? MATRIX_MID : MATRIX_GAP }}>
        <section aria-label="Entradas">
          <h3 style={head}>Entradas</h3>
          <div className="matrix-grid" style={grid(fit.inCols)}>
            {widget.inputs.map((i) => (
              <button
                key={i.key}
                className={["matrix-in", picked === i.key && "picked", inUse.has(i.key) && "used"].filter(Boolean).join(" ")}
                style={{ "--c": color.get(i.key) } as React.CSSProperties}
                aria-pressed={picked === i.key}
                disabled={disabled}
                onClick={() => { setError(null); setPicked(picked === i.key ? null : i.key); }}
              >
                <span>{i.label}</span>
              </button>
            ))}
          </div>
        </section>
        <section aria-label="Salidas">
          <h3 style={head}>Salidas</h3>
          <div className="matrix-grid" style={grid(fit.outCols)}>
            {widget.outputs.map((o) => {
              const from = shownIn(o.key);
              const isPending = pending[o.key] !== undefined;
              const waiting = !isPending && sent[o.key] !== undefined && live.get(o.key) !== undefined && live.get(o.key) !== sent[o.key];
              return (
                <button
                  key={o.key}
                  className={["matrix-out", from && "on", isPending && "pending", waiting && "sending"].filter(Boolean).join(" ")}
                  style={from ? ({ "--c": color.get(from) } as React.CSSProperties) : undefined}
                  aria-pressed={isPending}
                  disabled={disabled}
                  onClick={() => tapOutput(o.key)}
                >
                  <span>{o.label}</span>
                  <small>{from ? inputName.get(from) : "—"}</small>
                </button>
              );
            })}
          </div>
        </section>
      </div>
      <div className={fit.width < 420 ? "matrix-bar narrow" : "matrix-bar"} style={{ height: MATRIX_BAR, width: Math.max(fit.width, Math.min(width, 320)) }}>
        <span className={fit.width < 420 ? "matrix-hint sr-only" : "matrix-hint"} role="status">{hint}</span>
        {(marked.length > 0 || picked !== null) && <button onClick={cancel} disabled={sending}>Cancelar</button>}
        <button className="matrix-enter" disabled={disabled || sending || marked.length === 0} onClick={() => void enter()}>
          {sending ? "Aplicando…" : marked.length > 0 ? `Enter · ${marked.length}` : "Enter"}
        </button>
      </div>
      {error && <p className="error small failed" role="alert">{error}</p>}
    </div>
  );
}
