import {
  type Action,
  type DeviceControl,
  type DeviceRef,
  type Layout,
  type Page,
  type StatusSnapshot,
  type Widget,
} from "@jaso-panel/shared";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { useParams } from "react-router-dom";
import { assets, layouts, servers } from "../api/editor.js";
import type { DeviceView } from "../api/types.js";
import { assetUrl, backgroundStyle, elementStyleToCss } from "../elements.js";
import { iconOnly } from "../pad.js";
import { AvIcon } from "../icons/av.js";
import { buttonIcon, titleIcon } from "../icons/auto.js";
import { IconPicker } from "../icons/IconPicker.js";
import { MACROS } from "../macros.js";
import { isStanding } from "../runtime/adapt.js";
import { Matrix } from "../runtime/Matrix.js";
import { Strip } from "../runtime/Strip.js";
import { GRID, guidesFor, snapMove, snapResize, straighten, type Rect } from "./align.js";
import { controlsOf, deviceTitle, matrixControls, type RoomDevice } from "./generate.js";
import {
  addControls,
  addDevice,
  addPowerMacros,
  applyNames,
  blockUnder,
  brokenWidgets,
  changeControl,
  controlOf,
  goneIn,
  hasLooseCovers,
  hasLooseCrosses,
  hasPowerMacros,
  isDrawnAsIs,
  isPresent,
  looseWidget,
  missingControls,
  moveToPage,
  placeWidgets,
  powerMacros,
  prune,
  removeDevice,
  renamedWidgets,
  renameLayout,
  toMatrix,
  turn,
  type Edited,
} from "./edit.js";
import { useRoomDevices } from "./room.js";
import { DEFAULT_CANVAS, convertPageToCanvas, newId } from "./canvas.js";

const KIND_NAMES: Record<Widget["kind"], string> = {
  button: "Botón",
  slider: "Nivel",
  status: "Estado",
  macro: "Macro",
  text: "Texto",
  spacer: "Hueco",
  label: "Etiqueta",
  image: "Imagen",
  icon: "Icono",
  matrix: "Matriz",
};

type Geometry = Partial<Pick<Widget, "x" | "y" | "w" | "h" | "z">>;

/** Lo que está a medias sigue ahí al volver de dar de alta un equipo. */
const drafts = new Map<string, Layout>();
export const forgetDraft = (id: string) => void drafts.delete(id);

/** Los cambios más seguidos que esto son uno solo al deshacer: arrastrar, escribir un nombre. */
const SAME_CHANGE_MS = 600;
const MAX_UNDO = 100;

/** La opción que se está arrastrando desde la columna, y dónde caería. */
interface Carried {
  widget: Widget;
  /** El puntero, en la ventana. */
  x: number;
  y: number;
  over: boolean;
  guides: Rect[];
}
type Carry = (entry: RoomDevice, control: DeviceControl, e: React.PointerEvent) => void;

const ARROWS: Record<string, [number, number]> = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] };
/** A cuánto tira el imán, en píxeles de la pantalla. */
const REACH = 8;

export function LayoutEditor() {
  const { id } = useParams<{ id: string }>();
  const queryClient = useQueryClient();

  const record = useQuery({ queryKey: ["layout", id], queryFn: () => layouts.get(id!), retry: false });
  const room = useRoomDevices();

  const [draft, setDraftState] = useState<Layout | null>(() => drafts.get(id!) ?? null);
  const setDraft = (next: Layout | null) => {
    if (next) drafts.set(id!, next);
    else drafts.delete(id!);
    setDraftState(next);
  };
  const undo = useRef<{ stack: Layout[]; at: number }>({ stack: [], at: 0 });
  const [pageIndex, setPageIndex] = useState(0);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [carried, setCarried] = useState<Carried | null>(null);

  const save = useMutation({
    mutationFn: (layout: Layout) => layouts.save(id!, layout),
    onSuccess: (saved, sent) => {
      queryClient.setQueryData(["layout", id], saved);
      void queryClient.invalidateQueries({ queryKey: ["layouts"] });
      // Lo que se haya cambiado mientras se guardaba sigue sin guardar.
      if (drafts.get(id!) === sent) setDraft(null);
    },
  });

  const goBack = () => {
    const last = undo.current.stack.pop();
    if (!last) return;
    undo.current.at = 0;
    setSelectedId(null);
    setDraft(last === record.data?.layout ? null : last);
  };
  const keys = useRef<(e: KeyboardEvent) => void>(() => {});
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => keys.current(e);
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  if (record.isLoading) return <p className="muted">Cargando…</p>;
  if (!record.data) return <p className="error">No se pudo cargar el mando.</p>;

  const layout = draft ?? record.data.layout;
  const current = Math.min(pageIndex, layout.pages.length - 1);
  const page = layout.pages[current]!;
  const gone = room.data ? goneIn(room.data) : () => false;
  const broken = brokenWidgets(layout, gone);
  const selected = page.widgets.find((w) => w.id === selectedId);

  const change = (next: Layout) => {
    const now = Date.now();
    if (now - undo.current.at > SAME_CHANGE_MS) undo.current.stack = [...undo.current.stack.slice(1 - MAX_UNDO), layout];
    undo.current.at = now;
    setDraft(next);
  };
  /** Un cambio de un golpe: se deshace solo, y enseña la página donde ha quedado. */
  const edit = (next: Edited) => {
    undo.current.at = 0;
    change(next.layout);
    undo.current.at = 0;
    setPageIndex(next.pageIndex);
    setSelectedId(null);
  };
  const replacePage = (updater: (page: Page) => Page) =>
    change({ ...layout, pages: layout.pages.map((p, i) => (i === current ? updater(p) : p)) });

  const addElement = (widget: Widget) => {
    const placed = placeWidgets(layout, current, [{ ...widget, x: 0, y: 0 }]);
    edit(placed);
    setSelectedId(widget.id);
  };
  const updateElement = (elId: string, updater: (w: Widget) => Widget) =>
    replacePage((p) => ({ ...p, widgets: p.widgets.map((w) => (w.id === elId ? updater(w) : w)) }));
  const setGeometry = (boxes: ReadonlyMap<string, Geometry>) =>
    replacePage((p) => ({ ...p, widgets: p.widgets.map((w) => (boxes.has(w.id) ? { ...w, ...boxes.get(w.id) } : w)) }));

  /** Arrastrar una opción desde la columna hasta su sitio. Sin moverse es un toque, y la pone el programa. */
  const startCarry: Carry = (entry, control, e) => {
    if (!page.canvas || e.button !== 0) return;
    const canvas = page.canvas;
    const loose = looseWidget(page, entry, control);
    const from = { x: e.clientX, y: e.clientY };
    let now: Carried | null = null;
    const move = (ev: PointerEvent) => {
      if (!now && Math.hypot(ev.clientX - from.x, ev.clientY - from.y) < 6) return;
      ev.preventDefault();
      now = { widget: loose, x: ev.clientX, y: ev.clientY, over: false, guides: [] };
      const stage = document.querySelector(".editor-stage")?.getBoundingClientRect();
      const surface = document.querySelector(".editor-stage .canvas-surface")?.getBoundingClientRect();
      const inside = (r?: DOMRect) => r !== undefined && ev.clientX >= r.left && ev.clientX <= r.right && ev.clientY >= r.top && ev.clientY <= r.bottom;
      if (surface && inside(stage) && inside(surface)) {
        const scale = surface.width / canvas.w;
        const fit = (n: number, size: number, total: number) => Math.max(0, Math.min(Math.round(n), total - size));
        const box = {
          x: fit((ev.clientX - surface.left) / scale - loose.w / 2, loose.w, canvas.w),
          y: fit((ev.clientY - surface.top) / scale - loose.h / 2, loose.h, canvas.h),
          w: loose.w, h: loose.h,
        };
        const others = page.widgets.filter((w) => w.kind !== "spacer");
        const to = ev.altKey ? box : snapMove(box, others, canvas, REACH / scale);
        const at = { x: fit(to.x, box.w, canvas.w), y: fit(to.y, box.h, canvas.h) };
        now = { ...now, over: true, widget: { ...loose, ...at }, guides: ev.altKey ? [] : guidesFor({ ...box, ...at }, others) };
      }
      setCarried(now);
    };
    const stop = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", drop);
      window.removeEventListener("pointercancel", stop);
      window.removeEventListener("keydown", escape, true);
      setCarried(null);
    };
    const drop = () => {
      const last = now;
      stop();
      if (!last) return;
      // Soltar encima del mismo botón no es tocarlo.
      const mute = (ev: MouseEvent) => { ev.stopPropagation(); ev.preventDefault(); };
      window.addEventListener("click", mute, true);
      setTimeout(() => window.removeEventListener("click", mute, true), 0);
      if (!last.over) return;
      edit({ layout: { ...layout, pages: layout.pages.map((p, i) => (i === current ? { ...p, widgets: [...p.widgets, last.widget] } : p)) }, pageIndex: current });
      setSelectedId(last.widget.id);
    };
    const escape = (ev: KeyboardEvent) => { if (ev.key === "Escape") stop(); };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", drop);
    window.addEventListener("pointercancel", stop);
    window.addEventListener("keydown", escape, true);
  };
  const removeElement = (elId: string) =>
    edit({ layout: { ...layout, pages: layout.pages.map((p, i) => (i === current ? { ...p, widgets: p.widgets.filter((w) => w.id !== elId) } : p)) }, pageIndex: current });

  keys.current = (e) => {
    if (e.target instanceof Element && e.target.closest("input, select, textarea")) return;
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "z") goBack();
    else if ((e.key === "Delete" || e.key === "Backspace") && selected) removeElement(selected.id);
    else if (selected && e.key in ARROWS) {
      // Con las flechas, de uno en uno: es para el último ajuste. Con mayúsculas, un paso de la rejilla.
      const [dx, dy] = ARROWS[e.key]!;
      const step = e.shiftKey ? GRID : 1;
      const block = blockUnder(page, selected.id);
      const moving = block.length > 0 ? block : [selected];
      const mx = Math.max(dx * step, -Math.min(...moving.map((w) => w.x)));
      const my = Math.max(dy * step, -Math.min(...moving.map((w) => w.y)));
      setGeometry(new Map(moving.map((w) => [w.id, { x: w.x + mx, y: w.y + my }])));
    } else return;
    e.preventDefault();
  };

  return (
    <div className={carried ? "editor carrying" : "editor"}>
      {carried && !carried.over && <span className="chip carried" style={{ left: carried.x, top: carried.y }}>{"label" in carried.widget ? carried.widget.label : ""}</span>}
      <header className="toolbar">
        <input className="name" aria-label="Nombre del mando" value={layout.name} onChange={(e) => change(renameLayout(layout, e.target.value))} />
        <span className="spacer" />
        {draft && <span className="muted small">Sin guardar: las tablets siguen como estaban</span>}
        <button disabled={undo.current.stack.length === 0} onClick={goBack}>Deshacer</button>
        <button className="primary" disabled={!draft || save.isPending} onClick={() => save.mutate(layout)}>
          {save.isPending ? "Guardando…" : "Guardar"}
        </button>
      </header>

      {save.error && <p className="error">No se pudo guardar: {save.error.message}</p>}
      {broken.size > 0 && (
        <p className="warning small">
          {broken.size === 1 ? "Un botón usa" : `${broken.size} botones usan`} algo que ya no existe en los equipos. En rojo, los de esta página.{" "}
          <button className="link" onClick={() => edit({ layout: prune(layout, gone), pageIndex: current })}>Quitar lo que ya no existe</button>
        </p>
      )}

      <nav className="tabs">
        {layout.pages.map((p, i) => (
          <button key={p.id} className={i === current ? "tab active" : "tab"} onClick={() => { setPageIndex(i); setSelectedId(null); }}>
            {p.title}
          </button>
        ))}
        <button
          className="tab"
          aria-label="Añadir una página"
          onClick={() => {
            const p: Page = { id: newId(), title: `Página ${layout.pages.length + 1}`, columns: 6, canvas: DEFAULT_CANVAS, widgets: [] };
            edit({ layout: { ...layout, pages: [...layout.pages, p] }, pageIndex: layout.pages.length });
          }}
        >
          +
        </button>
      </nav>

      <div className="editor-body">
        {page.canvas ? (
          <EditorCanvas page={page} selectedId={selectedId} broken={broken} onSelect={setSelectedId} onGeometry={setGeometry} carried={carried?.over ? carried : null} />
        ) : (
          <section className="canvas-convert">
            <p className="muted">Esta página usa la rejilla antigua.</p>
            <button onClick={() => replacePage((p) => convertPageToCanvas(p))}>Convertir a lienzo</button>
          </section>
        )}

        <aside className="palette">
          {selected ? (
            <Inspector
              key={selected.id}
              widget={selected}
              servers={room.data?.servers ?? []}
              room={room.data?.devices ?? []}
              pages={layout.pages}
              pageIndex={current}
              onGeometry={(patch) => setGeometry(new Map([[selected.id, patch]]))}
              onUpdate={(updater) => updateElement(selected.id, updater)}
              onRemove={() => removeElement(selected.id)}
              onEdit={(fn) => edit(fn(layout, current))}
              onDeselect={() => setSelectedId(null)}
            />
          ) : (
            <AddPalette key={page.id} layout={layout} page={page} pageIndex={current} room={room} onAdd={addElement} onEdit={edit} onPage={replacePage} onCarry={startCarry} />
          )}
        </aside>
      </div>
    </div>
  );
}

// ---------- lienzo editable ----------

function EditorCanvas({
  page,
  selectedId,
  broken,
  onSelect,
  onGeometry,
  carried,
}: {
  carried: Carried | null;
  page: Page;
  selectedId: string | null;
  broken: ReadonlySet<string>;
  onSelect: (id: string | null) => void;
  onGeometry: (boxes: ReadonlyMap<string, Geometry>) => void;
}) {
  const [ref, size] = useElementSize<HTMLDivElement>();
  const canvas = page.canvas!;
  const [guides, setGuides] = useState<Rect[]>([]);
  const scale = size.width > 0 && size.height > 0 ? Math.min(size.width / canvas.w, size.height / canvas.h) : 1;

  return (
    <div className="canvas-stage editor-stage" ref={ref} onPointerDown={() => onSelect(null)}>
      {page.widgets.length === 0 && <p className="muted stage-hint">Añade elementos desde el panel de la derecha.</p>}
      <div
        className="canvas-surface"
        style={{ width: canvas.w, height: canvas.h, transform: `translate(-50%, -50%) scale(${scale})`, ...backgroundStyle(page.background) }}
      >
        <span className="canvas-grid" style={{ backgroundSize: `${GRID * 5}px ${GRID * 5}px` }} />
        {page.widgets.map((widget) => (
          <ElementBox
            key={widget.id}
            widget={widget}
            selected={widget.id === selectedId}
            broken={broken.has(widget.id)}
            scale={scale}
            onSelect={() => onSelect(widget.id)}
            group={() => blockUnder(page, widget.id)}
            onGeometry={onGeometry}
            page={page}
            onGuides={setGuides}
          />
        ))}
        {carried && (
          <div className="el landing" style={{ position: "absolute", left: carried.widget.x, top: carried.widget.y, width: carried.widget.w, height: carried.widget.h, zIndex: 998 }}>
            <ElementPreview widget={carried.widget} />
          </div>
        )}
        {(carried?.guides ?? guides).map((g, i) => (
          <span key={i} className="guide" style={{ left: g.x, top: g.y, width: Math.max(g.w, 1 / scale), height: Math.max(g.h, 1 / scale) }} />
        ))}
      </div>
    </div>
  );
}

interface Drag {
  mode: "move" | "resize";
  px: number;
  py: number;
  x: number;
  y: number;
  w: number;
  h: number;
  /** Lo que se mueve con él, como estaba: un título lleva su equipo. */
  group: Widget[];
}

function ElementBox({
  widget,
  selected,
  broken,
  scale,
  group,
  onSelect,
  onGeometry,
  page,
  onGuides,
}: {
  page: Page;
  onGuides: (guides: Rect[]) => void;
  widget: Widget;
  selected: boolean;
  broken: boolean;
  scale: number;
  group: () => Widget[];
  onSelect: () => void;
  onGeometry: (boxes: ReadonlyMap<string, Geometry>) => void;
}) {
  const drag = useRef<Drag | null>(null);

  const start = (mode: "move" | "resize") => (e: React.PointerEvent) => {
    e.stopPropagation();
    onSelect();
    drag.current = { mode, px: e.clientX, py: e.clientY, x: widget.x, y: widget.y, w: widget.w, h: widget.h, group: mode === "move" ? group() : [] };
    const target = e.currentTarget as Element;
    if (typeof target.setPointerCapture === "function") target.setPointerCapture(e.pointerId);
  };
  const move = (e: React.PointerEvent) => {
    const d = drag.current;
    if (!d) return;
    // El lienzo está escalado: un píxel de pantalla son 1/scale píxeles de diseño.
    const dx = Math.round((e.clientX - d.px) / scale);
    const dy = Math.round((e.clientY - d.py) / scale);
    if (dx === 0 && dy === 0) return;
    const moving: (Rect & { id: string })[] = d.group.length > 0 ? d.group : [{ id: widget.id, x: d.x, y: d.y, w: d.w, h: d.h }];
    const others = page.widgets.filter((w) => w.kind !== "spacer" && !moving.some((m) => m.id === w.id));
    // Con Alt no hay imán.
    const reach = REACH / scale;
    if (d.mode === "resize") {
      const free = { x: d.x, y: d.y, w: Math.max(20, d.w + dx), h: Math.max(20, d.h + dy) };
      const size = e.altKey ? free : snapResize(free, others, page.canvas!, reach);
      onGuides(e.altKey ? [] : guidesFor({ ...free, ...size }, others));
      return onGeometry(new Map([[widget.id, { w: size.w, h: size.h }]]));
    }
    const left = Math.min(...moving.map((w) => w.x));
    const top = Math.min(...moving.map((w) => w.y));
    const box = { x: Math.max(0, left + dx), y: Math.max(0, top + dy), w: Math.max(...moving.map((w) => w.x + w.w)) - left, h: Math.max(...moving.map((w) => w.y + w.h)) - top };
    const to = e.altKey ? box : snapMove(box, others, page.canvas!, reach);
    onGuides(e.altKey ? [] : guidesFor({ ...box, ...to }, others));
    const mx = to.x - left;
    const my = to.y - top;
    onGeometry(new Map(moving.map((w) => [w.id, { x: w.x + mx, y: w.y + my }])));
  };
  const end = (e: React.PointerEvent) => {
    drag.current = null;
    onGuides([]);
    try {
      (e.currentTarget as Element).releasePointerCapture(e.pointerId);
    } catch {
      /* el navegador ya lo soltó */
    }
  };

  const className = ["el", selected && "selected", broken && "broken"].filter(Boolean).join(" ");

  return (
    <div
      className={className}
      style={{ position: "absolute", left: widget.x, top: widget.y, width: widget.w, height: widget.h, zIndex: widget.z ?? 0 }}
      onPointerDown={start("move")}
      onPointerMove={move}
      onPointerUp={end}
      onPointerCancel={end}
    >
      <ElementPreview widget={widget} />
      {selected && <span className="el-resize" onPointerDown={start("resize")} onPointerMove={move} onPointerUp={end} />}
    </div>
  );
}

/** El aspecto de un elemento dentro del lienzo. No captura el puntero: el arrastre es del padre. */
function ElementPreview({ widget }: { widget: Widget }) {
  switch (widget.kind) {
    case "label":
      // Una etiqueta sin texto pero con fondo es un rectángulo (el fondo de un grupo de
      // controles): se pinta como tal, sin el rótulo de relleno.
      return (
        <span className="el-label" style={elementStyleToCss(widget.style)}>
          {widget.icon && <AvIcon id={widget.icon} className="with-text" />}
          {widget.text || (widget.style?.background ? "" : "Etiqueta")}
        </span>
      );
    case "icon":
      return <AvIcon id={widget.iconId} size="100%" />;
    case "image":
      return <img className="el-media" src={assetUrl(widget.assetId)} alt="" style={{ objectFit: widget.fit }} />;
    case "button":
    case "macro":
      return <span className="el-control action-look">{widget.icon && <AvIcon id={widget.icon} className="with-text" />}{!iconOnly(widget) && widget.label}</span>;
    case "slider":
      return <SliderPreview widget={widget} />;
    case "status":
      return <span className="el-control muted">estado · {widget.ref.deviceId}</span>;
    case "matrix":
      return (
        <span className="el-control el-matrix" inert>
          <Matrix widget={widget} width={widget.w} height={widget.h} disabled={false} snapshot={undefined} send={async () => []} />
        </span>
      );
    case "text":
      return <span className="el-label">{widget.text}</span>;
    case "spacer":
      return null;
  }
}

/** El mismo fader de la tablet, quieto y a media altura: aquí no hay equipo que diga cómo está. */
function SliderPreview({ widget }: { widget: Extract<Widget, { kind: "slider" }> }) {
  const at = widget.display === "db" ? 0.75 : 0.5;
  const shown = { ...widget, statusKey: "muestra" };
  const snapshot: StatusSnapshot = { ref: widget.ref, at: 0, status: { reachable: true, muestra: widget.min + (widget.max - widget.min) * at } };
  return (
    <span className="el-control el-strip" inert>
      <Strip widget={shown} vertical={isStanding(widget)} disabled snapshot={snapshot} send={nothing} />
    </span>
  );
}

const nothing = async () => true;

// ---------- inspector del elemento seleccionado ----------

/** Los que llevan un icono junto al texto. */
function hasIcon(w: Widget): w is Extract<Widget, { kind: "button" | "macro" | "label" }> {
  return w.kind === "button" || w.kind === "macro" || w.kind === "label";
}

const PRESENTATIONAL = ["label", "image", "icon"] as const;
function isPresentational(w: Widget): w is Extract<Widget, { kind: "label" | "image" | "icon" }> {
  return (PRESENTATIONAL as readonly string[]).includes(w.kind);
}

function Inspector({
  widget,
  servers,
  room,
  pages,
  pageIndex,
  onGeometry,
  onUpdate,
  onRemove,
  onEdit,
  onDeselect,
}: {
  widget: Widget;
  servers: { id: string; name: string }[];
  room: RoomDevice[];
  pages: Page[];
  pageIndex: number;
  onGeometry: (patch: Geometry) => void;
  onUpdate: (updater: (w: Widget) => Widget) => void;
  onRemove: () => void;
  onEdit: (fn: (layout: Layout, pageIndex: number) => Edited) => void;
  onDeselect: () => void;
}) {
  const num = (v: string) => {
    const n = Number(v);
    return Number.isFinite(n) ? n : 0;
  };

  // Un título lleva todo su bloque: se mueve o se quita entero.
  const block = blockUnder(pages[pageIndex]!, widget.id);
  const moving = new Set(block.length > 0 ? block.map((w) => w.id) : [widget.id]);

  return (
    <div className="inspector">
      <div className="inspector-head">
        <strong>{KIND_NAMES[widget.kind]}</strong>
        <span className="spacer" />
        <button className="link" onClick={onDeselect}>cerrar</button>
        <button className="danger" onClick={onRemove}>Eliminar</button>
      </div>

      {block.length > 0 && (
        <p className="small">
          Arrástralo y se mueve con todo lo que tiene debajo.{" "}
          <button className="link" onClick={() => onEdit((l, i) => ({ layout: { ...l, pages: l.pages.map((p, k) => (k === i ? { ...p, widgets: p.widgets.filter((w) => !moving.has(w.id)) } : p)) }, pageIndex: i }))}>
            Quitar el bloque entero
          </button>
        </p>
      )}
      {pages.length > 1 && (
        <label>
          Página
          <select value={pageIndex} onChange={(e) => onEdit((l, i) => moveToPage(l, i, moving, Number(e.target.value)))}>
            {pages.map((p, i) => (
              <option key={p.id} value={i} disabled={!p.canvas}>{p.title}</option>
            ))}
          </select>
        </label>
      )}

      {(widget.kind === "button" || widget.kind === "slider" || widget.kind === "macro") && (
        <WhatField widget={widget} room={room} onUpdate={onUpdate} />
      )}
      {widget.kind === "matrix" && (
        <p className="small">
          {deviceTitle(widget.ref.deviceId)}: {widget.inputs.length} entradas y {widget.outputs.length} salidas. Se toca una entrada, sus salidas y Enter.
          {widget.covers ? " Tapar la imagen va aparte: pulsado, esa salida está tapada." : ""}
          Sus nombres, y cuáles salen, se eligen en Equipos.
        </p>
      )}
      {widget.kind === "label" && (
        <fieldset>
          <legend>Texto</legend>
          <input
            value={widget.text}
            onChange={(e) => onUpdate((w) => (w.kind === "label" ? { ...w, text: e.target.value } : w))}
          />
        </fieldset>
      )}

      {"label" in widget && (
        <fieldset>
          <legend>Etiqueta</legend>
          <input
            value={widget.label ?? ""}
            onChange={(e) => onUpdate((w) => ("label" in w ? { ...w, label: e.target.value } : w))}
          />
        </fieldset>
      )}

      {widget.kind === "slider" && (
        <fieldset>
          <legend>Posición del fader</legend>
          <div className="grid2">
            {(["vertical", "horizontal"] as const).map((to) => (
              <button key={to} className={(isStanding(widget) ? "vertical" : "horizontal") === to ? "chip active" : "chip"} aria-pressed={(isStanding(widget) ? "vertical" : "horizontal") === to}
                onClick={() => onUpdate((w) => turn(w, to, pages[pageIndex]!.canvas ?? DEFAULT_CANVAS))}>
                {to === "vertical" ? "Vertical" : "Horizontal"}
              </button>
            ))}
          </div>
        </fieldset>
      )}
      {"hold" in widget && widget.hold && (
        <p className="small">
          Mantener pulsado guarda el preset.{" "}
          <button className="link" onClick={() => onUpdate((w) => ("hold" in w ? { ...w, hold: undefined } : w))}>quitar</button>
        </p>
      )}
      {hasIcon(widget) && (
        <fieldset>
          <legend>Icono</legend>
          <IconPicker
            value={widget.icon}
            onPick={(icon) => onUpdate((w) => (hasIcon(w) ? { ...w, icon } : w))}
            onClear={() => onUpdate((w) => (hasIcon(w) ? { ...w, icon: undefined } : w))}
          />
        </fieldset>
      )}
      {widget.kind === "icon" && <IconField widget={widget} onUpdate={onUpdate} />}
      {widget.kind === "image" && <ImageField widget={widget} onUpdate={onUpdate} />}

      {isPresentational(widget) && <StyleFields widget={widget} onUpdate={onUpdate} />}
      {isPresentational(widget) && <BindingField widget={widget} servers={servers} onUpdate={onUpdate} />}

      <fieldset>
        <legend>Posición</legend>
        <div className="grid2">
          <label>X<input type="number" value={widget.x} onChange={(e) => onGeometry({ x: num(e.target.value) })} /></label>
          <label>Y<input type="number" value={widget.y} onChange={(e) => onGeometry({ y: num(e.target.value) })} /></label>
          <label>Ancho<input type="number" value={widget.w} onChange={(e) => onGeometry({ w: num(e.target.value) })} /></label>
          <label>Alto<input type="number" value={widget.h} onChange={(e) => onGeometry({ h: num(e.target.value) })} /></label>
          <label>Capa<input type="number" value={widget.z ?? 0} onChange={(e) => onGeometry({ z: num(e.target.value) })} /></label>
        </div>
      </fieldset>
    </div>
  );
}

/** Qué hace un botón, un nivel o una macro, y cambiarlo por otra cosa. */
function WhatField({
  widget,
  room,
  onUpdate,
}: {
  widget: Extract<Widget, { kind: "button" | "slider" | "macro" }>;
  room: RoomDevice[];
  onUpdate: (updater: (w: Widget) => Widget) => void;
}) {
  const now = controlOf(widget, room);
  const [changing, setChanging] = useState(false);
  const [key, setKey] = useState(now ? deviceKey(now.entry) : "");
  const entry = room.find((e) => deviceKey(e) === key);
  const isRoomMacro = widget.kind !== "macro" && widget.ref.deviceId === MACROS;

  return (
    <>
      {widget.kind === "macro" ? (
        <StepsField widget={widget} room={room} onUpdate={onUpdate} />
      ) : (
        <fieldset>
          <legend>Qué hace</legend>
          <p>
            {isRoomMacro ? "Macro" : deviceTitle(widget.ref.deviceId)}: <strong>{now ? controlName(now.control) : widget.command}</strong>
          </p>
          {now?.control.steps && (
            <ol className="steps-list small">
              {now.control.steps.map((s, i) => {
                const of = room.find((e) => e.serverId === now.entry.serverId && e.device.id === s.device);
                const step = of && controlsOf(of.device).find((c) => c.command === s.command);
                return <li key={i}>{deviceTitle(s.device)}: {step ? controlName(step) : s.command}</li>;
              })}
            </ol>
          )}
          <p className="muted small">
            {isRoomMacro ? "Sus pasos se cambian en Equipos, en Macros." : <>Orden <code>{widget.command}</code></>}
            {"release" in widget && widget.release && <>; al soltar, <code>{widget.release.command}</code></>}
            {"hold" in widget && widget.hold && <>; al mantener, <code>{widget.hold.action.command}</code></>}
          </p>
        </fieldset>
      )}
      {!changing ? (
        <button onClick={() => setChanging(true)}>{widget.kind === "macro" ? "Usar una macro de la sala u otra orden" : "Cambiar lo que hace"}</button>
      ) : (
        <fieldset>
          <legend>Que haga esto</legend>
          <select aria-label="Equipo o macros" value={key} onChange={(e) => setKey(e.target.value)}>
            <option value="">elige el equipo o las macros</option>
            {[...room].sort((a, b) => Number(b.device.id === MACROS) - Number(a.device.id === MACROS)).map((e) => (
              <option key={deviceKey(e)} value={deviceKey(e)}>{e.device.id === MACROS ? "Macros de la sala" : deviceTitle(e.device.id)}</option>
            ))}
          </select>
          {!room.some((e) => e.device.id === MACROS) && <p className="muted small">Las macros se crean en Equipos, en Macros, y salen aquí.</p>}
          {entry && (
            <div className="chips">
              {controlsOf(entry.device).map((c) => (
                <button
                  key={c.command}
                  title={c.command}
                  className={now?.entry === entry && now.control === c ? "chip active" : "chip"}
                  onClick={() => {
                    onUpdate((w) => changeControl(w, room, entry, c));
                    setChanging(false);
                  }}
                >
                  {controlName(c)}
                </button>
              ))}
            </div>
          )}
          <button className="link" onClick={() => setChanging(false)}>dejarlo como está</button>
        </fieldset>
      )}
      {widget.kind !== "slider" && (
        <label>
          Preguntar antes (vacío: no pregunta)
          <input
            value={widget.confirm ?? ""}
            placeholder="¿Apagar la sala?"
            onChange={(e) => onUpdate((w) => (w.kind === "button" || w.kind === "macro" ? { ...w, confirm: e.target.value || undefined } : w))}
          />
        </label>
      )}
    </>
  );
}

const controlName = (c: DeviceControl) => (c.group ? `${c.group}: ${c.label}` : c.label);

/** Lo que hace una macro, paso a paso. */
function StepsField({
  widget,
  room,
  onUpdate,
}: {
  widget: Extract<Widget, { kind: "macro" }>;
  room: RoomDevice[];
  onUpdate: (updater: (w: Widget) => Widget) => void;
}) {
  const [key, setKey] = useState("");
  const setSteps = (steps: typeof widget.steps) => onUpdate((w) => (w.kind === "macro" ? { ...w, steps } : w));
  const find = (ref: DeviceRef) => room.find((e) => e.serverId === ref.serverId && e.device.id === ref.deviceId);
  const nameOf = (ref: DeviceRef, command: string) => {
    const entry = find(ref);
    return (entry && controlsOf(entry.device).find((c) => c.command === command)?.label) ?? command;
  };
  const entry = room.find((e) => deviceKey(e) === key);

  return (
    <fieldset>
      <legend>Qué hace</legend>
      <ol className="steps-list small">
        {widget.steps.map((step, i) => (
          <li key={i}>
            {deviceTitle(step.ref.deviceId)}: <strong>{nameOf(step.ref, step.command)}</strong>{" "}
            {widget.steps.length > 1 && <button className="link" onClick={() => setSteps(widget.steps.filter((_, k) => k !== i))}>quitar</button>}
          </li>
        ))}
      </ol>
      <label>
        Añadir una orden de
        <select value={key} onChange={(e) => setKey(e.target.value)}>
          <option value="">elige el equipo</option>
          {room.map((e) => (
            <option key={deviceKey(e)} value={deviceKey(e)}>{deviceTitle(e.device.id)}</option>
          ))}
        </select>
      </label>
      {entry && (
        <div className="chips">
          {controlsOf(entry.device).filter((c) => c.kind === "button" && !c.release).map((c) => (
            <button
              key={c.command}
              className="chip"
              onClick={() => setSteps([...widget.steps, { ref: { serverId: entry.serverId, deviceId: entry.device.id }, command: c.command }])}
            >
              {controlName(c)}
            </button>
          ))}
        </div>
      )}
    </fieldset>
  );
}

function IconField({
  widget,
  onUpdate,
}: {
  widget: Extract<Widget, { kind: "icon" }>;
  onUpdate: (updater: (w: Widget) => Widget) => void;
}) {
  return (
    <fieldset>
      <legend>Icono</legend>
      <IconPicker value={widget.iconId} onPick={(iconId) => onUpdate((w) => (w.kind === "icon" ? { ...w, iconId } : w))} />
    </fieldset>
  );
}

function ImageField({
  widget,
  onUpdate,
}: {
  widget: Extract<Widget, { kind: "image" }>;
  onUpdate: (updater: (w: Widget) => Widget) => void;
}) {
  const list = useQuery({ queryKey: ["assets"], queryFn: assets.list });
  return (
    <fieldset>
      <legend>Imagen</legend>
      <div className="asset-grid">
        {(list.data ?? []).map((a) => (
          <button
            key={a.id}
            title={a.name}
            className={a.id === widget.assetId ? "asset-btn active" : "asset-btn"}
            onClick={() => onUpdate((w) => (w.kind === "image" ? { ...w, assetId: a.id } : w))}
          >
            <img src={assetUrl(a.id)} alt={a.name} />
          </button>
        ))}
      </div>
      <label>
        Ajuste
        <select
          value={widget.fit}
          onChange={(e) => onUpdate((w) => (w.kind === "image" ? { ...w, fit: e.target.value as typeof w.fit } : w))}
        >
          <option value="contain">contener</option>
          <option value="cover">cubrir</option>
          <option value="fill">rellenar</option>
        </select>
      </label>
    </fieldset>
  );
}

function StyleFields({
  widget,
  onUpdate,
}: {
  widget: Extract<Widget, { kind: "label" | "image" | "icon" }>;
  onUpdate: (updater: (w: Widget) => Widget) => void;
}) {
  const style = widget.style ?? {};
  const patch = (p: Partial<NonNullable<typeof widget.style>>) =>
    onUpdate((w) => (isPresentational(w) ? { ...w, style: { ...w.style, ...p } } : w));

  return (
    <fieldset>
      <legend>Estilo</legend>
      <div className="grid2">
        <label>Color<input type="color" value={style.color ?? "#e6e8ec"} onChange={(e) => patch({ color: e.target.value })} /></label>
        <label>Fondo<input type="color" value={style.background ?? "#1d2026"} onChange={(e) => patch({ background: e.target.value })} /></label>
        <label>Tamaño<input type="number" value={style.fontSize ?? 0} onChange={(e) => patch({ fontSize: Number(e.target.value) || undefined })} /></label>
        <label>
          Peso
          <select value={style.fontWeight ?? "normal"} onChange={(e) => patch({ fontWeight: e.target.value as "normal" | "bold" })}>
            <option value="normal">normal</option>
            <option value="bold">negrita</option>
          </select>
        </label>
        <label>
          Alineado
          <select value={style.align ?? "left"} onChange={(e) => patch({ align: e.target.value as "left" | "center" | "right" })}>
            <option value="left">izquierda</option>
            <option value="center">centro</option>
            <option value="right">derecha</option>
          </select>
        </label>
        <label>Radio<input type="number" value={style.radius ?? 0} onChange={(e) => patch({ radius: Number(e.target.value) || undefined })} /></label>
      </div>
    </fieldset>
  );
}

// ---------- binding: asociar una función del equipo a un elemento ----------

function BindingField({
  widget,
  servers,
  onUpdate,
}: {
  widget: Extract<Widget, { kind: "label" | "image" | "icon" }>;
  servers: { id: string; name: string }[];
  onUpdate: (updater: (w: Widget) => Widget) => void;
}) {
  const action = widget.action;
  const [serverId, setServerId] = useState(action?.ref.serverId ?? (servers.length === 1 ? servers[0]!.id : ""));
  const [deviceId, setDeviceId] = useState(action?.ref.deviceId ?? "");
  // Los equipos del servidor elegido, para ofrecer sus comandos (habilitado solo con servidor).
  const deviceList = useQuery({
    queryKey: ["devices", serverId],
    queryFn: () => servers2devices(serverId),
    enabled: serverId !== "",
  });

  const setAction = (next: Action | undefined) =>
    onUpdate((w) => (isPresentational(w) ? { ...w, action: next } : w));

  const chooseCommand = (command: string) => {
    if (!serverId || !deviceId) return;
    setAction({ ref: { serverId, deviceId }, command, confirm: action?.confirm });
  };

  const device = (deviceList.data ?? []).find((d) => d.id === deviceId);

  return (
    <fieldset>
      <legend>Función asociada</legend>
      {action ? (
        <p className="small">
          {action.ref.deviceId} · <strong>{action.command}</strong>{" "}
          <button className="link" onClick={() => setAction(undefined)}>quitar</button>
        </p>
      ) : (
        <p className="muted small">Sin función: es decorativo.</p>
      )}

      {servers.length > 1 && (
        <label>
          Servidor
          <select value={serverId} onChange={(e) => { setServerId(e.target.value); setDeviceId(""); }}>
            <option value="">—</option>
            {servers.map((s) => (
              <option key={s.id} value={s.id}>{s.name}</option>
            ))}
          </select>
        </label>
      )}

      {serverId && (
        <label>
          Equipo
          <select value={deviceId} onChange={(e) => setDeviceId(e.target.value)}>
            <option value="">—</option>
            {(deviceList.data ?? []).map((d) => (
              <option key={d.id} value={d.id}>{deviceTitle(d.id)}</option>
            ))}
          </select>
        </label>
      )}

      {device && (
        <div className="chips">
          {controlsOf(device).filter((c) => c.kind === "button").map(({ command, label }) => (
            <button
              key={command}
              title={command}
              className={action?.command === command && action.ref.deviceId === deviceId ? "chip active" : "chip"}
              onClick={() => chooseCommand(command)}
            >
              {label}
            </button>
          ))}
        </div>
      )}

      {action && (
        <label>
          Confirmación
          <input
            value={action.confirm ?? ""}
            placeholder="texto del diálogo (opcional)"
            onChange={(e) => setAction({ ...action, confirm: e.target.value || undefined })}
          />
        </label>
      )}
    </fieldset>
  );
}

// ---------- paleta de añadir elementos + fondo + equipos ----------

function AddPalette({
  layout,
  page,
  pageIndex,
  room,
  onAdd,
  onEdit,
  onPage,
  onCarry,
}: {
  onCarry: Carry;
  layout: Layout;
  page: Page;
  pageIndex: number;
  room: ReturnType<typeof useRoomDevices>;
  onAdd: (widget: Widget) => void;
  onEdit: (next: Edited) => void;
  onPage: (updater: (page: Page) => Page) => void;
}) {
  const assetList = useQuery({ queryKey: ["assets"], queryFn: assets.list });
  const queryClient = useQueryClient();
  const fileRef = useRef<HTMLInputElement>(null);

  const upload = useMutation({
    mutationFn: (file: File) => assets.upload(file),
    onSuccess: (asset) => {
      void queryClient.invalidateQueries({ queryKey: ["assets"] });
      onAdd({ id: newId(), kind: "image", assetId: asset.id, fit: "contain", x: 0, y: 0, w: 240, h: 180 });
    },
  });

  const background = page.background;
  const serverList = room.data?.servers ?? [];
  // Primero, los que todavía no están.
  const devices = [...(room.data?.devices ?? [])].sort((a, b) => Number(isPresent(layout, a)) - Number(isPresent(layout, b)));

  return (
    <div className="add-palette">
      <h3>Equipos</h3>
      {room.isLoading && <p className="muted small">Buscando los equipos…</p>}
      {(room.error || room.data?.failed) && <p className="warning small">El control de los equipos no responde: pueden faltar algunos.</p>}
      {room.data && !room.data.failed && devices.length === 0 && <p className="muted small">Todavía no hay equipos. Se añaden en la pestaña Equipos.</p>}
      {devices.map((entry) => (
        <DeviceEntry
          key={deviceKey(entry)}
          layout={layout}
          pageIndex={pageIndex}
          entry={entry}
          serverName={serverList.length > 1 ? (serverList.find((s) => s.id === entry.serverId)?.name ?? "") : ""}
          onEdit={onEdit}
          onCarry={onCarry}
        />
      ))}
      {!hasPowerMacros(layout) && powerMacros(layout, devices).length > 0 && (
        <button onClick={() => onEdit(addPowerMacros(layout, devices))}>+ Encender todo y Apagar todo</button>
      )}

      <h3>Adornos</h3>
      <button onClick={() => onAdd({ id: newId(), kind: "label", text: "Etiqueta", x: 0, y: 0, w: 200, h: 60 })}>+ Etiqueta</button>

      {page.widgets.some((w) => autoIcon(w) !== undefined) && (
        <button onClick={() => onPage((p) => ({ ...p, widgets: p.widgets.map((w) => ({ ...w, ...autoIcon(w) })) }))}>Poner iconos a los botones</button>
      )}

      <details>
        <summary>Iconos</summary>
        <IconPicker onPick={(iconId) => onAdd({ id: newId(), kind: "icon", iconId, x: 0, y: 0, w: 96, h: 96 })} />
      </details>

      <details>
        <summary>Imágenes</summary>
        <input
          ref={fileRef}
          type="file"
          accept="image/*"
          style={{ display: "none" }}
          onChange={(e) => {
            const file = e.target.files?.[0];
            if (file) upload.mutate(file);
            e.target.value = "";
          }}
        />
        <button disabled={upload.isPending} onClick={() => fileRef.current?.click()}>
          {upload.isPending ? "Subiendo…" : "Subir imagen"}
        </button>
        {upload.error && <p className="error small">{String(upload.error)}</p>}
        <div className="asset-grid">
          {(assetList.data ?? []).map((a) => (
            <button
              key={a.id}
              title={a.name}
              className="asset-btn"
              onClick={() => onAdd({ id: newId(), kind: "image", assetId: a.id, fit: "contain", x: 0, y: 0, w: 240, h: 180 })}
            >
              <img src={assetUrl(a.id)} alt={a.name} />
            </button>
          ))}
        </div>
      </details>

      <h3>Colocar</h3>
      <button disabled={straighten(page.widgets) === page.widgets} onClick={() => onEdit({ layout: { ...layout, pages: layout.pages.map((p) => (p.id === page.id ? { ...p, widgets: straighten(p.widgets) } : p)) }, pageIndex })}>
        Enderezar la página
      </button>
      <p className="muted small">Pone en línea lo que está casi alineado e iguala tamaños y huecos. Al arrastrar, las cosas se pegan solas; con Alt, no. Las flechas del teclado mueven poco a poco.</p>

      <h3>En la tablet</h3>
      <label className="check">
        <input
          type="checkbox"
          checked={!page.fixed}
          onChange={(e) => onPage((p) => ({ ...p, fixed: e.target.checked ? undefined : true }))}
        />
        Ajustar los botones a cada pantalla
      </label>
      <p className="muted small">
        {page.fixed
          ? "Se verá tal como lo dibujas, más grande o más pequeño."
          : isDrawnAsIs(page)
            ? "Hay cosas unas encima de otras: mientras sea así, se verá tal como lo dibujas."
            : "Se mantiene el orden, y lo que está junto sigue junto."}
      </p>

      <h3>Página</h3>
      <label>
        Nombre
        <input value={page.title} onChange={(e) => onPage((p) => ({ ...p, title: e.target.value }))} />
      </label>
      {layout.pages.length > 1 && (
        <button onClick={() => onEdit({ layout: { ...layout, pages: layout.pages.filter((p) => p.id !== page.id) }, pageIndex: Math.max(0, pageIndex - 1) })}>
          Borrar esta página
        </button>
      )}

      <h3>Fondo de página</h3>
      <div className="grid2">
        <label>
          Color
          <input
            type="color"
            value={background?.kind === "color" ? background.color : "#14161a"}
            onChange={(e) => onPage((p) => ({ ...p, background: { kind: "color", color: e.target.value } }))}
          />
        </label>
        <button className="link" onClick={() => onPage((p) => ({ ...p, background: undefined }))}>quitar</button>
      </div>
      <label className="stack">
        Gradiente (CSS)
        <input
          placeholder="linear-gradient(...)"
          defaultValue={background?.kind === "gradient" ? background.css : ""}
          onBlur={(e) => e.target.value && onPage((p) => ({ ...p, background: { kind: "gradient", css: e.target.value } }))}
        />
      </label>
      {(assetList.data ?? []).length > 0 && (
        <div className="asset-grid">
          {(assetList.data ?? []).map((a) => (
            <button
              key={a.id}
              title={`fondo: ${a.name}`}
              className={background?.kind === "image" && background.assetId === a.id ? "asset-btn active" : "asset-btn"}
              onClick={() => onPage((p) => ({ ...p, background: { kind: "image", assetId: a.id, fit: "cover" } }))}
            >
              <img src={assetUrl(a.id)} alt={a.name} />
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

/** El icono que le tocaría a un elemento que no lo tiene. */
function autoIcon(w: Widget): { icon: string } | undefined {
  if (!hasIcon(w) || w.icon) return undefined;
  const icon = w.kind === "button" ? buttonIcon(w.label, w.command) : titleIcon(w.kind === "label" ? w.text : w.label);
  return icon ? { icon } : undefined;
}

/**
 * Un equipo de la sala: si está en el mando, qué le falta, y ponerlo o quitarlo. Los controles nacen de
 * lo que publica el equipo, nunca de un nombre tecleado a mano.
 */
function DeviceEntry({
  layout,
  pageIndex,
  entry,
  serverName,
  onEdit,
  onCarry,
}: {
  onCarry: Carry;
  layout: Layout;
  pageIndex: number;
  entry: RoomDevice;
  serverName: string;
  onEdit: (next: Edited) => void;
}) {
  const { device } = entry;
  const present = isPresent(layout, entry);
  const all = controlsOf(device);
  const missing = missingControls(layout, entry);
  const placed = all.filter((c) => !missing.includes(c));
  const renamed = renamedWidgets(layout, entry).size;
  // La matriz cuenta como una sola cosa, no como sus doscientos cruces.
  const inside = new Set(matrixControls(all));
  const crosses = missing.filter((c) => inside.has(c));
  const lacking = missing.length - crosses.length + (crosses.length > 0 ? 1 : 0);
  if (all.length === 0) return null;
  // Lo que se toca va a la página que se está viendo, aunque el equipo esté en otra.
  const pick = (c: DeviceControl) => onEdit(addControls(layout, pageIndex, entry, [c], true));
  const carry = (c: DeviceControl, e: React.PointerEvent) => onCarry(entry, c, e);
  const add = (controls: DeviceControl[]) => onEdit(addControls(layout, pageIndex, entry, controls));

  return (
    <div className="device">
      <div className="device-head">
        <span>
          <strong>{deviceTitle(device.id)}</strong>
          <span className="muted small"> {serverName || describeAddress(device)}</span>
        </span>
        <span className="spacer" />
        {present ? (
          <button className="link" onClick={() => onEdit({ layout: removeDevice(layout, { serverId: entry.serverId, deviceId: device.id }), pageIndex })}>quitar</button>
        ) : (
          <button className="primary" onClick={() => onEdit(addDevice(layout, pageIndex, entry))}>Añadir</button>
        )}
      </div>
      {!present && (
        <details>
          <summary className="small">Elegir solo algunas opciones</summary>
          <Chips controls={all} onPick={pick} onCarry={carry} />
        </details>
      )}
      {present && missing.length > 0 && (
        <>
          <p className="small">
            {crosses.length > 0 && lacking === 1 ? "Falta la matriz, o parte de ella:" : lacking === 1 ? "Falta una opción:" : `Faltan ${lacking} opciones:`}{" "}
            {missing.length > 1 && <button className="link" onClick={() => add(missing)}>añadir todas</button>}
          </p>
          <Chips controls={missing} onPick={pick} onCarry={carry} />
        </>
      )}
      {present && missing.length === 0 && !hasLooseCrosses(layout, entry) && <p className="small ok">✓ Está entero</p>}
      {hasLooseCrosses(layout, entry) && (
        <p className="small">
          {hasLooseCovers(layout, entry) ? "Tapar la imagen está en botones sueltos." : "Está con un botón por cada cruce."}{" "}
          <button className="link" onClick={() => onEdit(toMatrix(layout, entry))}>{hasLooseCovers(layout, entry) ? "Meterlos en la matriz" : "Ponerla como una matriz"}</button>
        </p>
      )}
      {renamed > 0 && (
        <p className="small">
          {renamed === 1 ? "Un botón se llama" : `${renamed} botones se llaman`} distinto que en el equipo.{" "}
          <button className="link" onClick={() => onEdit({ layout: applyNames(layout, entry), pageIndex })}>poner sus nombres</button>
        </p>
      )}
      {present && placed.length > 0 && (
        <details>
          <summary className="small">Poner otra vez una opción</summary>
          <Chips controls={placed} onPick={pick} onCarry={carry} />
        </details>
      )}
    </div>
  );
}

function Chips({ controls, onPick, onCarry }: { controls: DeviceControl[]; onPick: (control: DeviceControl) => void; onCarry: (control: DeviceControl, e: React.PointerEvent) => void }) {
  const chip = (control: DeviceControl) => (
    <button key={control.command} title={control.command} className={control.kind === "slider" ? "chip slider" : "chip"} onPointerDown={(e) => onCarry(control, e)} onClick={() => onPick(control)}>
      + {controlName(control)}
    </button>
  );
  const crosses = matrixControls(controls);
  return (
    <div className="chips">
      <p className="muted small">Arrástrala a su sitio, o tócala y se coloca sola en esta página.</p>
      {controls.filter((c) => !crosses.includes(c)).map(chip)}
      {crosses.length > 0 && (
        <details>
          <summary className="small">Un botón para un solo cruce</summary>
          <div className="chips">{crosses.map(chip)}</div>
        </details>
      )}
    </div>
  );
}

const deviceKey = (e: RoomDevice) => `${e.serverId} ${e.device.id}`;

/** Las cargas DALI no tienen red propia: hablan por su pasarela. No mostrar ":0". */
function describeAddress(device: DeviceView): string {
  if (device.id === MACROS) return "de la sala";
  if (device.host === "" || device.port === 0) return device.driver;
  return `${device.host}:${device.port}`;
}

// ---------- utilidades ----------

const servers2devices = (serverId: string) => servers.devices(serverId, true);

/** Mide su elemento con un `ResizeObserver`, para escalar el lienzo al espacio disponible. */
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
