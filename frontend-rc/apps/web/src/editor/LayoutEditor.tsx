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
import { drawnNotes, isStanding, noteStyle } from "../runtime/adapt.js";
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
  savesWith,
  toMatrix,
  toggleSave,
  turn,
  type Edited,
} from "./edit.js";
import { useRoomDevices } from "./room.js";
import { DEFAULT_CANVAS, convertPageToCanvas, newId } from "./canvas.js";
import { beforeToggle, tr } from "../idioma.js";

const KIND_NAMES: Record<Widget["kind"], string> = {
  button: tr("Botón", "Button"),
  slider: tr("Nivel", "Level"),
  status: tr("Estado", "Status"),
  macro: tr("Macro", "Macro"),
  text: tr("Texto", "Text"),
  spacer: tr("Hueco", "Gap"),
  label: tr("Etiqueta", "Label"),
  image: tr("Imagen", "Image"),
  icon: tr("Icono", "Icon"),
  matrix: tr("Matriz", "Matrix"),
};

type Geometry = Partial<Pick<Widget, "x" | "y" | "w" | "h" | "z">>;

/** Lo que está a medias sigue ahí al volver de dar de alta un equipo. */
const drafts = new Map<string, Layout>(keptDrafts());
export const forgetDraft = (id: string) => void drafts.delete(id);

/** Y al cambiar de idioma, que vuelve a cargar la página. */
beforeToggle(() => sessionStorage.setItem("borradores", JSON.stringify([...drafts])));
function keptDrafts(): [string, Layout][] {
  const kept = sessionStorage.getItem("borradores");
  sessionStorage.removeItem("borradores");
  return kept ? (JSON.parse(kept) as [string, Layout][]) : [];
}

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

  if (record.isLoading) return <p className="muted">{tr("Cargando…", "Loading…")}</p>;
  if (!record.data) return <p className="error">{tr("No se pudo cargar el mando.", "The panel could not be loaded.")}</p>;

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
        <input className="name" aria-label={tr("Nombre del mando", "Panel name")} value={layout.name} onChange={(e) => change(renameLayout(layout, e.target.value))} />
        <span className="spacer" />
        {draft && <span className="muted small">{tr("Sin guardar: las tablets siguen como estaban", "Not saved: the tablets stay as they were")}</span>}
        <button disabled={undo.current.stack.length === 0} onClick={goBack}>{tr("Deshacer", "Undo")}</button>
        <button className="primary" disabled={!draft || save.isPending} onClick={() => save.mutate(layout)}>
          {save.isPending ? tr("Guardando…", "Saving…") : tr("Guardar", "Save")}
        </button>
      </header>

      {save.error && <p className="error">{tr("No se pudo guardar: ", "Could not save: ")}{save.error.message}</p>}
      {broken.size > 0 && (
        <p className="warning small">
          {broken.size === 1 ? tr("Un botón usa", "One button uses") : tr(`${broken.size} botones usan`, `${broken.size} buttons use`)}{tr(" algo que ya no existe en los equipos. En rojo, los de esta página.", " something that no longer exists in the devices. In red, the ones on this page.")}{" "}
          <button className="link" onClick={() => edit({ layout: prune(layout, gone), pageIndex: current })}>{tr("Quitar lo que ya no existe", "Remove what no longer exists")}</button>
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
          aria-label={tr("Añadir una página", "Add a page")}
          onClick={() => {
            const p: Page = { id: newId(), title: tr(`Página ${layout.pages.length + 1}`, `Page ${layout.pages.length + 1}`), columns: 6, canvas: DEFAULT_CANVAS, widgets: [] };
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
            <p className="muted">{tr("Esta página usa la rejilla antigua.", "This page uses the old grid.")}</p>
            <button onClick={() => replacePage((p) => convertPageToCanvas(p))}>{tr("Convertir a lienzo", "Convert to canvas")}</button>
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
      {page.widgets.length === 0 && <p className="muted stage-hint">{tr("Añade elementos desde el panel de la derecha.", "Add elements from the panel on the right.")}</p>}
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
        {drawnNotes(page).map((n) => <p key={`nota ${n.id}`} className="preset-note" style={noteStyle(n)}>{n.text}</p>)}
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
          {widget.text || (widget.style?.background ? "" : tr("Etiqueta", "Label"))}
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
      return <span className="el-control muted">{tr("estado · ", "status · ")}{widget.ref.deviceId}</span>;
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
        <button className="link" onClick={onDeselect}>{tr("cerrar", "close")}</button>
        <button className="danger" onClick={onRemove}>{tr("Eliminar", "Delete")}</button>
      </div>

      {block.length > 0 && (
        <p className="small">{tr("Arrástralo y se mueve con todo lo que tiene debajo.", "Drag it and it moves with everything below it.")}{" "}
          <button className="link" onClick={() => onEdit((l, i) => ({ layout: { ...l, pages: l.pages.map((p, k) => (k === i ? { ...p, widgets: p.widgets.filter((w) => !moving.has(w.id)) } : p)) }, pageIndex: i }))}>{tr("Quitar el bloque entero", "Remove the whole block")}</button>
        </p>
      )}
      {pages.length > 1 && (
        <label>{tr("Página", "Page")}<select value={pageIndex} onChange={(e) => onEdit((l, i) => moveToPage(l, i, moving, Number(e.target.value)))}>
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
          {deviceTitle(widget.ref.deviceId)}: {widget.inputs.length}{tr(" entradas y ", " inputs and ")}{widget.outputs.length}{tr(" salidas. Se toca una entrada, sus salidas y Enter.", " outputs. Tap an input, its outputs and Enter.")}{widget.covers ? tr(" Tapar la imagen va aparte: pulsado, esa salida está tapada.", " Blanking the picture is separate: when pressed, that output is blanked.") : ""}{tr("Sus nombres, y cuáles salen, se eligen en Equipos.", "Their names, and which ones appear, are chosen in Devices.")}</p>
      )}
      {widget.kind === "label" && (
        <fieldset>
          <legend>{tr("Texto", "Text")}</legend>
          <input
            value={widget.text}
            onChange={(e) => onUpdate((w) => (w.kind === "label" ? { ...w, text: e.target.value } : w))}
          />
        </fieldset>
      )}

      {"label" in widget && (
        <fieldset>
          <legend>{tr("Etiqueta", "Label")}</legend>
          <input
            value={widget.label ?? ""}
            onChange={(e) => onUpdate((w) => ("label" in w ? { ...w, label: e.target.value } : w))}
          />
        </fieldset>
      )}

      {widget.kind === "slider" && (
        <fieldset>
          <legend>{tr("Posición del fader", "Fader orientation")}</legend>
          <div className="grid2">
            {(["vertical", "horizontal"] as const).map((to) => (
              <button key={to} className={(isStanding(widget) ? "vertical" : "horizontal") === to ? "chip active" : "chip"} aria-pressed={(isStanding(widget) ? "vertical" : "horizontal") === to}
                onClick={() => onUpdate((w) => turn(w, to, pages[pageIndex]!.canvas ?? DEFAULT_CANVAS))}>
                {to === "vertical" ? tr("Vertical", "Vertical") : tr("Horizontal", "Horizontal")}
              </button>
            ))}
          </div>
        </fieldset>
      )}
      <SaveField widget={widget} room={room} onUpdate={onUpdate} />
      {hasIcon(widget) && (
        <fieldset>
          <legend>{tr("Icono", "Icon")}</legend>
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
        <legend>{tr("Posición", "Position")}</legend>
        <div className="grid2">
          <label>X<input type="number" value={widget.x} onChange={(e) => onGeometry({ x: num(e.target.value) })} /></label>
          <label>Y<input type="number" value={widget.y} onChange={(e) => onGeometry({ y: num(e.target.value) })} /></label>
          <label>{tr("Ancho", "Width")}<input type="number" value={widget.w} onChange={(e) => onGeometry({ w: num(e.target.value) })} /></label>
          <label>{tr("Alto", "Height")}<input type="number" value={widget.h} onChange={(e) => onGeometry({ h: num(e.target.value) })} /></label>
          <label>{tr("Capa", "Layer")}<input type="number" value={widget.z ?? 0} onChange={(e) => onGeometry({ z: num(e.target.value) })} /></label>
        </div>
      </fieldset>
    </div>
  );
}

/** Grabar el preset al mantener pulsado: se activa botón a botón, salvo en las cámaras, donde viene puesto. */
function SaveField({ widget, room, onUpdate }: { widget: Widget; room: RoomDevice[]; onUpdate: (updater: (w: Widget) => Widget) => void }) {
  const control = controlOf(widget, room)?.control;
  const hold = "hold" in widget ? widget.hold : undefined;
  if (control === undefined || widget.kind !== "button" || savesWith(control) === undefined) {
    // El equipo no contesta, o es un botón hecho de otra manera: por lo menos, poder quitarlo.
    return hold ? (
      <p className="small">{tr("Mantener pulsado guarda el preset.", "Press and hold saves the preset.")}{" "}
        <button className="link" onClick={() => onUpdate((w) => ("hold" in w ? { ...w, hold: undefined } : w))}>{tr("quitar", "remove")}</button>
      </p>
    ) : null;
  }
  return (
    <fieldset>
      <legend>{tr("Grabar", "Save")}</legend>
      <label className="check">
        <input type="checkbox" checked={hold !== undefined} onChange={(e) => { const on = e.target.checked; onUpdate((w) => toggleSave(w, control, on)); }} />
        {tr("Mantener pulsado lo graba", "Press and hold saves it")}
      </label>
      <p className="muted small">
        {control.hold
          ? tr("Se mantiene 2 segundos.", "Hold for 2 seconds.")
          : tr("Se mantiene 4 segundos y pregunta antes. Cambia lo que hay guardado en el equipo por lo que esté puesto en ese momento.", "Hold for 4 seconds; it asks first. It replaces what is stored in the device with whatever is set at that moment.")}
      </p>
    </fieldset>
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
          <legend>{tr("Qué hace", "What it does")}</legend>
          <p>
            {isRoomMacro ? tr("Macro", "Macro") : deviceTitle(widget.ref.deviceId)}: <strong>{now ? controlName(now.control) : widget.command}</strong>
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
            {isRoomMacro ? tr("Sus pasos se cambian en Equipos, en Macros.", "Its steps are changed in Devices, under Macros.") : <>{tr("Orden ", "Command ")}<code>{widget.command}</code></>}
            {"release" in widget && widget.release && <>{tr("; al soltar, ", "; on release, ")}<code>{widget.release.command}</code></>}
            {"hold" in widget && widget.hold && <>{tr("; al mantener, ", "; on hold, ")}<code>{widget.hold.action.command}</code></>}
          </p>
        </fieldset>
      )}
      {!changing ? (
        <button onClick={() => setChanging(true)}>{widget.kind === "macro" ? tr("Usar una macro de la sala u otra orden", "Use a room macro or another command") : tr("Cambiar lo que hace", "Change what it does")}</button>
      ) : (
        <fieldset>
          <legend>{tr("Que haga esto", "Make it do this")}</legend>
          <select aria-label={tr("Equipo o macros", "Device or macros")} value={key} onChange={(e) => setKey(e.target.value)}>
            <option value="">{tr("elige el equipo o las macros", "choose the device or the macros")}</option>
            {[...room].sort((a, b) => Number(b.device.id === MACROS) - Number(a.device.id === MACROS)).map((e) => (
              <option key={deviceKey(e)} value={deviceKey(e)}>{e.device.id === MACROS ? tr("Macros de la sala", "Room macros") : deviceTitle(e.device.id)}</option>
            ))}
          </select>
          {!room.some((e) => e.device.id === MACROS) && <p className="muted small">{tr("Las macros se crean en Equipos, en Macros, y salen aquí.", "Macros are created in Devices, under Macros, and appear here.")}</p>}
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
          <button className="link" onClick={() => setChanging(false)}>{tr("dejarlo como está", "leave it as it is")}</button>
        </fieldset>
      )}
      {widget.kind !== "slider" && (
        <label>{tr("Preguntar antes (vacío: no pregunta)", "Ask first (blank: does not ask)")}<input
            value={widget.confirm ?? ""}
            placeholder={tr("¿Apagar la sala?", "Turn the room off?")}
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
      <legend>{tr("Qué hace", "What it does")}</legend>
      <ol className="steps-list small">
        {widget.steps.map((step, i) => (
          <li key={i}>
            {deviceTitle(step.ref.deviceId)}: <strong>{nameOf(step.ref, step.command)}</strong>{" "}
            {widget.steps.length > 1 && <button className="link" onClick={() => setSteps(widget.steps.filter((_, k) => k !== i))}>{tr("quitar", "remove")}</button>}
          </li>
        ))}
      </ol>
      <label>{tr("Añadir una orden de", "Add a command from")}<select value={key} onChange={(e) => setKey(e.target.value)}>
          <option value="">{tr("elige el equipo", "choose the device")}</option>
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
      <legend>{tr("Icono", "Icon")}</legend>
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
      <legend>{tr("Imagen", "Image")}</legend>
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
      <label>{tr("Ajuste", "Fit")}<select
          value={widget.fit}
          onChange={(e) => onUpdate((w) => (w.kind === "image" ? { ...w, fit: e.target.value as typeof w.fit } : w))}
        >
          <option value="contain">{tr("contener", "contain")}</option>
          <option value="cover">{tr("cubrir", "cover")}</option>
          <option value="fill">{tr("rellenar", "fill")}</option>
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
      <legend>{tr("Estilo", "Style")}</legend>
      <div className="grid2">
        <label>Color<input type="color" value={style.color ?? "#e6e8ec"} onChange={(e) => patch({ color: e.target.value })} /></label>
        <label>{tr("Fondo", "Background")}<input type="color" value={style.background ?? "#1d2026"} onChange={(e) => patch({ background: e.target.value })} /></label>
        <label>{tr("Tamaño", "Size")}<input type="number" value={style.fontSize ?? 0} onChange={(e) => patch({ fontSize: Number(e.target.value) || undefined })} /></label>
        <label>{tr("Peso", "Weight")}<select value={style.fontWeight ?? "normal"} onChange={(e) => patch({ fontWeight: e.target.value as "normal" | "bold" })}>
            <option value="normal">normal</option>
            <option value="bold">{tr("negrita", "bold")}</option>
          </select>
        </label>
        <label>{tr("Alineado", "Alignment")}<select value={style.align ?? "left"} onChange={(e) => patch({ align: e.target.value as "left" | "center" | "right" })}>
            <option value="left">{tr("izquierda", "left")}</option>
            <option value="center">{tr("centro", "center")}</option>
            <option value="right">{tr("derecha", "right")}</option>
          </select>
        </label>
        <label>{tr("Radio", "Radius")}<input type="number" value={style.radius ?? 0} onChange={(e) => patch({ radius: Number(e.target.value) || undefined })} /></label>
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
      <legend>{tr("Función asociada", "Linked function")}</legend>
      {action ? (
        <p className="small">
          {action.ref.deviceId} · <strong>{action.command}</strong>{" "}
          <button className="link" onClick={() => setAction(undefined)}>{tr("quitar", "remove")}</button>
        </p>
      ) : (
        <p className="muted small">{tr("Sin función: es decorativo.", "No function: it is decorative.")}</p>
      )}

      {servers.length > 1 && (
        <label>{tr("Servidor", "Server")}<select value={serverId} onChange={(e) => { setServerId(e.target.value); setDeviceId(""); }}>
            <option value="">—</option>
            {servers.map((s) => (
              <option key={s.id} value={s.id}>{s.name}</option>
            ))}
          </select>
        </label>
      )}

      {serverId && (
        <label>{tr("Equipo", "Device")}<select value={deviceId} onChange={(e) => setDeviceId(e.target.value)}>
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
        <label>{tr("Confirmación", "Confirmation")}<input
            value={action.confirm ?? ""}
            placeholder={tr("texto del diálogo (opcional)", "dialog text (optional)")}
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
      <h3>{tr("Equipos", "Devices")}</h3>
      {room.isLoading && <p className="muted small">{tr("Buscando los equipos…", "Looking for the devices…")}</p>}
      {(room.error || room.data?.failed) && <p className="warning small">{tr("El control de los equipos no responde: pueden faltar algunos.", "Device control is not responding: some may be missing.")}</p>}
      {room.data && !room.data.failed && devices.length === 0 && <p className="muted small">{tr("Todavía no hay equipos. Se añaden en la pestaña Equipos.", "No devices yet. Add them in the Devices tab.")}</p>}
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
        <button onClick={() => onEdit(addPowerMacros(layout, devices))}>{tr("+ Encender todo y Apagar todo", "+ All on and All off")}</button>
      )}

      <h3>{tr("Adornos", "Extras")}</h3>
      <button onClick={() => onAdd({ id: newId(), kind: "label", text: tr("Etiqueta", "Label"), x: 0, y: 0, w: 200, h: 60 })}>{tr("+ Etiqueta", "+ Label")}</button>

      {page.widgets.some((w) => autoIcon(w) !== undefined) && (
        <button onClick={() => onPage((p) => ({ ...p, widgets: p.widgets.map((w) => ({ ...w, ...autoIcon(w) })) }))}>{tr("Poner iconos a los botones", "Add icons to the buttons")}</button>
      )}

      <details>
        <summary>{tr("Iconos", "Icons")}</summary>
        <IconPicker onPick={(iconId) => onAdd({ id: newId(), kind: "icon", iconId, x: 0, y: 0, w: 96, h: 96 })} />
      </details>

      <details>
        <summary>{tr("Imágenes", "Images")}</summary>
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
          {upload.isPending ? tr("Subiendo…", "Uploading…") : tr("Subir imagen", "Upload image")}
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

      <h3>{tr("Colocar", "Arrange")}</h3>
      <button disabled={straighten(page.widgets) === page.widgets} onClick={() => onEdit({ layout: { ...layout, pages: layout.pages.map((p) => (p.id === page.id ? { ...p, widgets: straighten(p.widgets) } : p)) }, pageIndex })}>{tr("Enderezar la página", "Straighten the page")}</button>
      <p className="muted small">{tr("Pone en línea lo que está casi alineado e iguala tamaños y huecos. Al arrastrar, las cosas se pegan solas; con Alt, no. Las flechas del teclado mueven poco a poco.", "Lines up what is almost aligned and evens out sizes and gaps. When dragging, things snap by themselves; with Alt, they do not. The arrow keys move little by little.")}</p>

      <h3>{tr("En la tablet", "On the tablet")}</h3>
      <label className="check">
        <input
          type="checkbox"
          checked={!page.fixed}
          onChange={(e) => onPage((p) => ({ ...p, fixed: e.target.checked ? undefined : true }))}
        />{tr("Ajustar los botones a cada pantalla", "Fit the buttons to each screen")}</label>
      <p className="muted small">
        {page.fixed
          ? tr("Se verá tal como lo dibujas, más grande o más pequeño.", "It will look just as you draw it, larger or smaller.")
          : isDrawnAsIs(page)
            ? tr("Hay cosas unas encima de otras: mientras sea así, se verá tal como lo dibujas.", "Some things overlap: while they do, it will look just as you draw it.")
            : tr("Se mantiene el orden, y lo que está junto sigue junto.", "The order is kept, and what is together stays together.")}
      </p>

      <h3>{tr("Página", "Page")}</h3>
      <label>{tr("Nombre", "Name")}<input value={page.title} onChange={(e) => onPage((p) => ({ ...p, title: e.target.value }))} />
      </label>
      {layout.pages.length > 1 && (
        <button onClick={() => onEdit({ layout: { ...layout, pages: layout.pages.filter((p) => p.id !== page.id) }, pageIndex: Math.max(0, pageIndex - 1) })}>{tr("Borrar esta página", "Delete this page")}</button>
      )}

      <h3>{tr("Fondo de página", "Page background")}</h3>
      <div className="grid2">
        <label>
          Color
          <input
            type="color"
            value={background?.kind === "color" ? background.color : "#14161a"}
            onChange={(e) => onPage((p) => ({ ...p, background: { kind: "color", color: e.target.value } }))}
          />
        </label>
        <button className="link" onClick={() => onPage((p) => ({ ...p, background: undefined }))}>{tr("quitar", "remove")}</button>
      </div>
      <label className="stack">{tr("Gradiente (CSS)", "Gradient (CSS)")}<input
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
              title={tr(`fondo: ${a.name}`, `background: ${a.name}`)}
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
          <button className="link" onClick={() => onEdit({ layout: removeDevice(layout, { serverId: entry.serverId, deviceId: device.id }), pageIndex })}>{tr("quitar", "remove")}</button>
        ) : (
          <button className="primary" onClick={() => onEdit(addDevice(layout, pageIndex, entry))}>{tr("Añadir", "Add")}</button>
        )}
      </div>
      {!present && (
        <details>
          <summary className="small">{tr("Elegir solo algunas opciones", "Choose only some options")}</summary>
          <Chips controls={all} onPick={pick} onCarry={carry} />
        </details>
      )}
      {present && missing.length > 0 && (
        <>
          <p className="small">
            {crosses.length > 0 && lacking === 1 ? tr("Falta la matriz, o parte de ella:", "The matrix, or part of it, is missing:") : lacking === 1 ? tr("Falta una opción:", "One option is missing:") : tr(`Faltan ${lacking} opciones:`, `${lacking} options are missing:`)}{" "}
            {missing.length > 1 && <button className="link" onClick={() => add(missing)}>{tr("añadir todas", "add all")}</button>}
          </p>
          <Chips controls={missing} onPick={pick} onCarry={carry} />
        </>
      )}
      {present && missing.length === 0 && !hasLooseCrosses(layout, entry) && <p className="small ok">{tr("✓ Está entero", "✓ Complete")}</p>}
      {hasLooseCrosses(layout, entry) && (
        <p className="small">
          {hasLooseCovers(layout, entry) ? tr("Tapar la imagen está en botones sueltos.", "Blanking the picture is in separate buttons.") : tr("Está con un botón por cada cruce.", "It has one button for each crosspoint.")}{" "}
          <button className="link" onClick={() => onEdit(toMatrix(layout, entry))}>{hasLooseCovers(layout, entry) ? tr("Meterlos en la matriz", "Put them in the matrix") : tr("Ponerla como una matriz", "Turn it into a matrix")}</button>
        </p>
      )}
      {renamed > 0 && (
        <p className="small">
          {renamed === 1 ? tr("Un botón se llama", "One button has") : tr(`${renamed} botones se llaman`, `${renamed} buttons have`)}{tr(" distinto que en el equipo.", " a different name than on the device.")}{" "}
          <button className="link" onClick={() => onEdit({ layout: applyNames(layout, entry), pageIndex })}>{tr("poner sus nombres", "use the device's names")}</button>
        </p>
      )}
      {present && placed.length > 0 && (
        <details>
          <summary className="small">{tr("Poner otra vez una opción", "Add an option again")}</summary>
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
      <p className="muted small">{tr("Arrástrala a su sitio, o tócala y se coloca sola en esta página.", "Drag it into place, or tap it and it places itself on this page.")}</p>
      {controls.filter((c) => !crosses.includes(c)).map(chip)}
      {crosses.length > 0 && (
        <details>
          <summary className="small">{tr("Un botón para un solo cruce", "A button for a single crosspoint")}</summary>
          <div className="chips">{crosses.map(chip)}</div>
        </details>
      )}
    </div>
  );
}

const deviceKey = (e: RoomDevice) => `${e.serverId} ${e.device.id}`;

/** Las cargas DALI no tienen red propia: hablan por su pasarela. No mostrar ":0". */
function describeAddress(device: DeviceView): string {
  if (device.id === MACROS) return tr("de la sala", "of the room");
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
