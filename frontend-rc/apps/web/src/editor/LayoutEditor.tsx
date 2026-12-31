import {
  type Action,
  type Background,
  type Layout,
  type Page,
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
import { controlWidget, controlsOf, deviceBlock, deviceChunks, deviceTitle } from "./generate.js";
import { DEFAULT_CANVAS, centeredBox, convertPageToCanvas, elementSummary, newId } from "./canvas.js";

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
};

type Geometry = Partial<Pick<Widget, "x" | "y" | "w" | "h" | "z">>;

export function LayoutEditor() {
  const { id } = useParams<{ id: string }>();
  const queryClient = useQueryClient();

  const record = useQuery({ queryKey: ["layout", id], queryFn: () => layouts.get(id!), retry: false });
  const validation = useQuery({ queryKey: ["layout-validation", id], queryFn: () => layouts.validation(id!) });
  const serverList = useQuery({ queryKey: ["servers"], queryFn: servers.list });

  const [draft, setDraft] = useState<Layout | null>(null);
  const [pageIndex, setPageIndex] = useState(0);
  const [selectedId, setSelectedId] = useState<string | null>(null);

  const save = useMutation({
    mutationFn: (layout: Layout) => layouts.save(id!, layout),
    onSuccess: () => {
      setDraft(null);
      void queryClient.invalidateQueries({ queryKey: ["layout", id] });
      void queryClient.invalidateQueries({ queryKey: ["layout-validation", id] });
    },
  });

  if (record.isLoading || serverList.isLoading) return <p className="muted">Cargando…</p>;
  if (record.error) return <p className="error">No se pudo cargar el mando.</p>;

  const layout = draft ?? record.data!.layout;
  const page = layout.pages[pageIndex] ?? layout.pages[0]!;
  const problems = new Map((validation.data?.problems ?? []).map((p) => [p.widgetId, p.message]));
  const selected = page.widgets.find((w) => w.id === selectedId);

  const mutate = (fn: (layout: Layout) => Layout) => setDraft(fn(structuredClone(layout)));
  const replacePage = (updater: (page: Page) => Page) =>
    mutate((l) => {
      l.pages[pageIndex] = updater(l.pages[pageIndex]!);
      return l;
    });

  const canvas = page.canvas ?? DEFAULT_CANVAS;
  const place = (w: number, h: number) => centeredBox(canvas, w, h);

  const addElement = (...widgets: Widget[]) => {
    replacePage((p) => ({ ...p, widgets: [...p.widgets, ...widgets] }));
    // Un equipo entero se añade de golpe: no hay uno solo que enseñar en el inspector.
    setSelectedId(widgets.length === 1 ? widgets[0]!.id : null);
  };
  const updateElement = (elId: string, updater: (w: Widget) => Widget) =>
    replacePage((p) => ({ ...p, widgets: p.widgets.map((w) => (w.id === elId ? updater(w) : w)) }));
  const setGeometry = (elId: string, patch: Geometry) => updateElement(elId, (w) => ({ ...w, ...patch }));
  const removeElement = (elId: string) => {
    replacePage((p) => ({ ...p, widgets: p.widgets.filter((w) => w.id !== elId) }));
    setSelectedId(null);
  };

  return (
    <div className="editor">
      <header className="toolbar">
        <input className="name" value={layout.name} onChange={(e) => mutate((l) => ({ ...l, name: e.target.value }))} />
        <span className="spacer" />
        {draft && <span className="muted small">sin guardar</span>}
        <button disabled={!draft || save.isPending} onClick={() => save.mutate(layout)}>
          {save.isPending ? "Guardando…" : "Guardar"}
        </button>
      </header>

      {save.error && <p className="error">{String(save.error)}</p>}
      {validation.data && validation.data.unverifiedServers.length > 0 && (
        <p className="warning small">
          No se pudo comprobar {validation.data.unverifiedServers.length} servidor(es): los elementos que los usan no
          están marcados como rotos, pero tampoco verificados.
        </p>
      )}

      <nav className="tabs">
        {layout.pages.map((p, i) => (
          <button key={p.id} className={i === pageIndex ? "tab active" : "tab"} onClick={() => { setPageIndex(i); setSelectedId(null); }}>
            {p.title}
          </button>
        ))}
        <button
          className="tab"
          onClick={() => {
            const p: Page = { id: newId(), title: `Página ${layout.pages.length + 1}`, columns: 6, canvas: DEFAULT_CANVAS, widgets: [] };
            mutate((l) => ({ ...l, pages: [...l.pages, p] }));
            setPageIndex(layout.pages.length);
            setSelectedId(null);
          }}
        >
          +
        </button>
      </nav>

      <div className="editor-body">
        {page.canvas ? (
          <EditorCanvas
            page={page}
            selectedId={selectedId}
            problems={problems}
            onSelect={setSelectedId}
            onGeometry={setGeometry}
          />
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
              servers={serverList.data ?? []}
              onGeometry={(patch) => setGeometry(selected.id, patch)}
              onUpdate={(updater) => updateElement(selected.id, updater)}
              onRemove={() => removeElement(selected.id)}
              onDeselect={() => setSelectedId(null)}
            />
          ) : (
            <AddPalette
              page={page}
              servers={serverList.data ?? []}
              place={place}
              onAdd={addElement}
              onPage={replacePage}
            />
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
  problems,
  onSelect,
  onGeometry,
}: {
  page: Page;
  selectedId: string | null;
  problems: Map<string, string>;
  onSelect: (id: string | null) => void;
  onGeometry: (id: string, patch: Geometry) => void;
}) {
  const [ref, size] = useElementSize<HTMLDivElement>();
  const canvas = page.canvas!;
  const scale = size.width > 0 && size.height > 0 ? Math.min(size.width / canvas.w, size.height / canvas.h) : 1;

  return (
    <div className="canvas-stage editor-stage" ref={ref} onPointerDown={() => onSelect(null)}>
      {page.widgets.length === 0 && <p className="muted stage-hint">Añade elementos desde el panel de la derecha.</p>}
      <div
        className="canvas-surface"
        style={{ width: canvas.w, height: canvas.h, transform: `translate(-50%, -50%) scale(${scale})`, ...backgroundStyle(page.background) }}
      >
        {page.widgets.map((widget) => (
          <ElementBox
            key={widget.id}
            widget={widget}
            selected={widget.id === selectedId}
            broken={problems.has(widget.id)}
            scale={scale}
            onSelect={() => onSelect(widget.id)}
            onGeometry={(patch) => onGeometry(widget.id, patch)}
          />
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
}

function ElementBox({
  widget,
  selected,
  broken,
  scale,
  onSelect,
  onGeometry,
}: {
  widget: Widget;
  selected: boolean;
  broken: boolean;
  scale: number;
  onSelect: () => void;
  onGeometry: (patch: Geometry) => void;
}) {
  const drag = useRef<Drag | null>(null);

  const start = (mode: "move" | "resize") => (e: React.PointerEvent) => {
    e.stopPropagation();
    onSelect();
    drag.current = { mode, px: e.clientX, py: e.clientY, x: widget.x, y: widget.y, w: widget.w, h: widget.h };
    const target = e.currentTarget as Element;
    if (typeof target.setPointerCapture === "function") target.setPointerCapture(e.pointerId);
  };
  const move = (e: React.PointerEvent) => {
    const d = drag.current;
    if (!d) return;
    // El lienzo está escalado: un píxel de pantalla son 1/scale píxeles de diseño.
    const dx = Math.round((e.clientX - d.px) / scale);
    const dy = Math.round((e.clientY - d.py) / scale);
    if (d.mode === "move") onGeometry({ x: Math.max(0, d.x + dx), y: Math.max(0, d.y + dy) });
    else onGeometry({ w: Math.max(20, d.w + dx), h: Math.max(20, d.h + dy) });
  };
  const end = (e: React.PointerEvent) => {
    drag.current = null;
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
      return <span className="el-control">{widget.label}</span>;
    case "status":
      return <span className="el-control muted">estado · {widget.ref.deviceId}</span>;
    case "text":
      return <span className="el-label">{widget.text}</span>;
    case "spacer":
      return null;
  }
}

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
  onGeometry,
  onUpdate,
  onRemove,
  onDeselect,
}: {
  widget: Widget;
  servers: { id: string; name: string }[];
  onGeometry: (patch: Geometry) => void;
  onUpdate: (updater: (w: Widget) => Widget) => void;
  onRemove: () => void;
  onDeselect: () => void;
}) {
  const num = (v: string) => {
    const n = Number(v);
    return Number.isFinite(n) ? n : 0;
  };

  return (
    <div className="inspector">
      <div className="inspector-head">
        <strong>{KIND_NAMES[widget.kind]}</strong>
        <span className="spacer" />
        <button className="link" onClick={onDeselect}>cerrar</button>
        <button className="danger" onClick={onRemove}>Eliminar</button>
      </div>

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
    </div>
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
  page,
  servers: serverList,
  place,
  onAdd,
  onPage,
}: {
  page: Page;
  servers: { id: string; name: string }[];
  place: (w: number, h: number) => { x: number; y: number; w: number; h: number };
  onAdd: (...widgets: Widget[]) => void;
  onPage: (updater: (page: Page) => Page) => void;
}) {
  const assetList = useQuery({ queryKey: ["assets"], queryFn: assets.list });
  const queryClient = useQueryClient();
  const fileRef = useRef<HTMLInputElement>(null);

  const upload = useMutation({
    mutationFn: (file: File) => assets.upload(file),
    onSuccess: (asset) => {
      void queryClient.invalidateQueries({ queryKey: ["assets"] });
      onAdd({ id: newId(), kind: "image", assetId: asset.id, fit: "contain", ...place(240, 180) });
    },
  });

  const background = page.background;

  return (
    <div className="add-palette">
      <h3>Equipos</h3>
      {serverList.length === 0 && <p className="muted small">Añade primero los equipos de la sala, en la pestaña Equipos.</p>}
      {serverList.map((server) => (
        <DevicePalette key={server.id} serverId={server.id} serverName={serverList.length > 1 ? server.name : ""} place={place} onAdd={onAdd} />
      ))}

      <h3>Adornos</h3>
      <button onClick={() => onAdd({ id: newId(), kind: "label", text: "Etiqueta", ...place(200, 60) })}>+ Etiqueta</button>

      {page.widgets.some((w) => autoIcon(w) !== undefined) && (
        <button onClick={() => onPage((p) => ({ ...p, widgets: p.widgets.map((w) => ({ ...w, ...autoIcon(w) })) }))}>Poner iconos a los botones</button>
      )}

      <details>
        <summary>Iconos</summary>
        <IconPicker onPick={(iconId) => onAdd({ id: newId(), kind: "icon", iconId, ...place(96, 96) })} />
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
              onClick={() => onAdd({ id: newId(), kind: "image", assetId: a.id, fit: "contain", ...place(240, 180) })}
            >
              <img src={assetUrl(a.id)} alt={a.name} />
            </button>
          ))}
        </div>
      </details>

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
        {page.fixed ? "Se verá tal como lo dibujas, más grande o más pequeño." : "Se mantiene el orden, y lo que está junto sigue junto."}
      </p>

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
 * Los controles nacen de lo que publica el equipo, nunca de un nombre tecleado a mano: `on` en un
 * equipo puede ser `power_on` en otro. Las consultas y los restablecer no salen (ver `controlsOf`).
 */
function DevicePalette({
  serverId,
  serverName,
  place,
  onAdd,
}: {
  serverId: string;
  serverName: string;
  place: (w: number, h: number) => { x: number; y: number; w: number; h: number };
  onAdd: (...widgets: Widget[]) => void;
}) {
  const devices = useQuery({ queryKey: ["devices", serverId], queryFn: () => servers2devices(serverId) });

  if (devices.isLoading) return <p className="muted small">{serverName || "Equipos"}: cargando…</p>;
  if (devices.error) return <p className="error small">{serverName || "El control de los equipos"}: no responde</p>;
  if (devices.data!.length === 0) return <p className="muted small">{serverName && `${serverName}: `}Todavía no hay equipos. Se añaden en la pestaña Equipos.</p>;

  return (
    <div className="server-block">
      {serverName && <h4>{serverName}</h4>}
      {devices.data!.map((device) => (
        <div key={device.id} className="device">
          <strong>{deviceTitle(device.id)}</strong>
          <span className="muted small"> {describeAddress(device)}</span>
          <div className="chips">
            {controlsOf(device).length > 1 && (
              <button
                className="chip all"
                onClick={() => {
                  // Una mesa son varios bloques: uno al lado de otro.
                  const parts = deviceChunks(device).map(({ controls, title }) => deviceBlock({ serverId, device }, BLOCK_W, controls, title));
                  const total = parts.length * (BLOCK_W + 32) - 32;
                  const { x, y } = place(total, Math.max(...parts.map((p) => p.height)));
                  onAdd(...parts.flatMap((p, i) => p.widgets.map((w) => ({ ...w, x: w.x + Math.max(0, x) + i * (BLOCK_W + 32), y: w.y + Math.max(0, y) }))));
                }}
              >
                Todo
              </button>
            )}
            {controlsOf(device).map((control) => (
              <button
                key={control.command}
                title={control.command}
                className={control.kind === "slider" ? "chip slider" : "chip"}
                onClick={() =>
                  onAdd(controlWidget({ serverId, device }, control, control.kind === "slider" ? place(280, 104) : place(180, 72)))
                }
              >
                {control.label}
              </button>
            ))}
          </div>
        </div>
      ))}
    </div>
  );
}

/** Las cargas DALI no tienen red propia: hablan por su pasarela. No mostrar ":0". */
function describeAddress(device: DeviceView): string {
  if (device.host === "" || device.port === 0) return device.driver;
  return `${device.host}:${device.port}`;
}

// ---------- utilidades ----------

/** Lo que ocupa de ancho un equipo entero añadido desde la paleta: lo mismo que en un mando de tres columnas. */
const BLOCK_W = 378;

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
