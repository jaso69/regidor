import { crossCommand, type MatrixWidget, type StatusSnapshot, type StepResult } from "@jaso-panel/shared";
import { useEffect, useState } from "react";
import { inputColor, matrixFit, matrixSizes, MATRIX_BAR, MATRIX_GAP, MATRIX_HEAD, MATRIX_MID } from "./matrix.js";
import { tr } from "../idioma.js";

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

/** Si una salida está tapada, según el equipo. `undefined` = no lo dice. */
export function coveredIn(cover: string, snapshot: StatusSnapshot | undefined): "on" | "off" | undefined {
  const status = snapshot?.status;
  if (!status || status.reachable === false) return undefined;
  const [on, off] = [status[crossCommand(cover, "on")], status[crossCommand(cover, "off")]];
  return on === true || off === false ? "on" : on === false || off === true ? "off" : undefined;
}

/**
 * Como en el frontal de una matriz: se toca una entrada, las salidas a las que va, y Enter. Hasta entonces
 * no se manda nada. Una salida solo tiene una entrada: manda la última que se le ha puesto.
 * Tapar la imagen va aparte y al momento: pulsado, la salida está tapada; sin pulsar, se ve.
 */
export function Matrix({ widget, width, height, disabled, snapshot, send }: MatrixProps) {
  const [picked, setPicked] = useState<string | null>(null);
  /** Lo marcado, sin mandar: de cada salida, su entrada. */
  const [pending, setPending] = useState<Routes>({});
  /** Lo mandado, también lo de tapar, hasta que el equipo lo confirma. Si no dice cómo está, es lo último que se sabe. */
  const [sent, setSent] = useState<Routes>({});
  const [sending, setSending] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const fit = matrixFit(width, height, matrixSizes(widget));
  const color = new Map(widget.inputs.map((i, n) => [i.key, inputColor(n)]));
  const inputName = new Map(widget.inputs.map((i) => [i.key, i.label]));
  const covers = widget.covers ?? [];
  const outputName = new Map([...widget.outputs, ...covers].map((o) => [o.key, o.label]));
  const live = new Map<string, string | null | undefined>([
    ...widget.outputs.map((o) => [o.key, routedTo(widget, o.key, snapshot)] as const),
    ...covers.map((c) => [c.key, coveredIn(c.key, snapshot)] as const),
  ]);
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
      setError(tr(`Enviado, pero el equipo no lo confirma: ${keys.map((o) => outputName.get(o) ?? o).join(", ")}`, `Sent, but the device does not confirm it: ${keys.map((o) => outputName.get(o) ?? o).join(", ")}`));
    }, CONFIRM_MS);
    return () => clearTimeout(timer);
  }, [unconfirmed, sending, sent]);

  useEffect(() => {
    if (error === null) return;
    const timer = setTimeout(() => setError(null), 8000);
    return () => clearTimeout(timer);
  }, [error]);

  const tapOutput = (output: string) => {
    if (picked === null) return setError(tr("Toca antes una entrada", "Tap an input first"));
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
      setError(err instanceof Error ? err.message : tr("No se pudo ejecutar.", "It could not be done."));
    } finally {
      setSending(false);
    }
  };

  const isCovered = (cover: string) => (sent[cover] ?? live.get(cover)) === "on";
  const tapCover = async (cover: string) => {
    const to = isCovered(cover) ? "off" : "on";
    const before = sent[cover];
    setError(null);
    setSent((s) => ({ ...s, [cover]: to }));
    let problem: string | undefined;
    try {
      const [result] = await send([crossCommand(cover, to)]);
      if (result && !result.ok) problem = result.error.message;
    } catch (err) {
      problem = err instanceof Error ? err.message : tr("No se pudo ejecutar.", "It could not be done.");
    }
    if (problem === undefined) return;
    // No ha cambiado: como estaba.
    setSent((s) => (s[cover] !== to ? s : before === undefined ? drop(s, [cover]) : { ...s, [cover]: before }));
    setError(`${outputName.get(cover)}: ${problem}`);
  };

  const waits = (key: string) => sent[key] !== undefined && live.get(key) !== undefined && live.get(key) !== sent[key];
  const shownIn = (o: string) => pending[o] ?? sent[o] ?? live.get(o) ?? undefined;
  const inUse = new Set(widget.outputs.map((o) => shownIn(o.key)));
  const hint = picked !== null ? tr(`${inputName.get(picked) ?? ""}: toca sus salidas`, `${inputName.get(picked) ?? ""}: tap its outputs`) : marked.length > 0 ? tr("Pulsa Enter para aplicar", "Press Enter to apply") : tr("Toca una entrada", "Tap an input");
  const hidden = new Set(covers.filter((c) => isCovered(c.key)).map((c) => c.key.replace(/^\D+/, "")));
  const grid = (cols: number): React.CSSProperties => ({ gridTemplateColumns: `repeat(${cols}, ${fit.cell}px)`, gridAutoRows: fit.cell, gap: MATRIX_GAP });
  const head = { height: MATRIX_HEAD };
  const font = Math.round(Math.max(11, Math.min(19, fit.cell * 0.15)));

  const groups = [
    <section key="in" aria-label={tr("Entradas", "Inputs")}>
      <h3 style={head}>{tr("Entradas", "Inputs")}</h3>
      <div className="matrix-grid" style={grid(fit.cols[0]!)}>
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
    </section>,
    <section key="out" aria-label={tr("Salidas", "Outputs")}>
      <h3 style={head}>{tr("Salidas", "Outputs")}</h3>
      <div className="matrix-grid" style={grid(fit.cols[1]!)}>
        {widget.outputs.map((o) => {
          const from = shownIn(o.key);
          const isPending = pending[o.key] !== undefined;
          const waiting = !isPending && waits(o.key);
          return (
            <button
              key={o.key}
              className={["matrix-out", from && "on", isPending && "pending", waiting && "sending", hidden.has(o.key.replace(/^\D+/, "")) && "covered"].filter(Boolean).join(" ")}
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
    </section>,
    <section key="cover" aria-label={tr("Tapar imagen", "Blank picture")}>
      <h3 style={head}>{tr("Tapar imagen", "Blank picture")}</h3>
      <div className="matrix-grid" style={grid(fit.cols[2] ?? 1)}>
        {covers.map((c) => {
          const on = isCovered(c.key);
          return (
            <button
              key={c.key}
              className={["matrix-cover", on && "on", waits(c.key) && "sending"].filter(Boolean).join(" ")}
              aria-pressed={on}
              disabled={disabled}
              onClick={() => void tapCover(c.key)}
            >
              <span>{c.label}</span>
              <small>{on ? tr("Tapada", "Blanked") : tr("Se ve", "Visible")}</small>
            </button>
          );
        })}
      </div>
    </section>,
  ];

  return (
    <div className="matrix" style={{ fontSize: font }}>
      {fit.rows.map((row) => (
        <div key={row.join()} className="matrix-sides" style={{ gap: MATRIX_MID }}>
          {row.map((i) => groups[i])}
        </div>
      ))}
      <div className={fit.width < 420 ? "matrix-bar narrow" : "matrix-bar"} style={{ height: MATRIX_BAR, width: Math.max(fit.width, Math.min(width, 320)) }}>
        <span className={fit.width < 420 ? "matrix-hint sr-only" : "matrix-hint"} role="status">{hint}</span>
        {(marked.length > 0 || picked !== null) && <button onClick={cancel} disabled={sending}>{tr("Cancelar", "Cancel")}</button>}
        <button className="matrix-enter" disabled={disabled || sending || marked.length === 0} onClick={() => void enter()}>
          {sending ? tr("Aplicando…", "Applying…") : marked.length > 0 ? `Enter · ${marked.length}` : "Enter"}
        </button>
      </div>
      {error && <p className="error small failed" role="alert">{error}</p>}
    </div>
  );
}
