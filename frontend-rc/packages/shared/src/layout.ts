import { z } from "zod";

/**
 * Sube cuando un layout guardado deje de poder leerse tal cual.
 *
 * v2 (P6): fondo de página, lienzo de posicionamiento libre, capa `z`, elementos nuevos
 * (`label`/`image`/`icon`) y `action` opcional en cualquier elemento presentacional. Todos
 * los cambios son **aditivos**: un layout de rejilla v1 sigue siendo válido tal cual, solo
 * cambia la versión. Ver `upgradeLayout`.
 */
export const LAYOUT_SCHEMA_VERSION = 2;

/** Apunta a un equipo concreto de una instancia concreta de jaso-rc. */
export const deviceRefSchema = z.object({
  serverId: z.string().min(1),
  deviceId: z.string().min(1),
});

/**
 * Parámetros de un comando. jaso-rc los pasa al driver tal cual: en POST conservan
 * su tipo JSON, en GET llegarían como string. Siempre usamos POST.
 */
export const commandParamsSchema = z.record(z.union([z.string(), z.number(), z.boolean()]));

/**
 * El enlace de un elemento a una función de un equipo. Antes vivía soldado dentro de
 * `button`/`slider`/`macro`; a partir de v2 se extrae para poder colgarlo de **cualquier**
 * elemento presentacional (una etiqueta, una imagen, un icono). Un elemento sin `action` es
 * decorativo: no dispara nada ni cuenta para el modo readonly de panel.
 *
 * ⚠️ Todo lo que tenga `action` debe pasar por `refsOfWidget`/`commandRefsOf` (helper
 * `actionOf`), que es por donde la autorización ve qué equipos y comandos toca el layout.
 */
export const actionSchema = z.object({
  ref: deviceRefSchema,
  command: z.string().min(1),
  params: commandParamsSchema.optional(),
  /** Texto del diálogo de confirmación. Ausente = sin confirmación. */
  confirm: z.string().optional(),
});

/**
 * Gesto con que la tablet dispara un elemento. `press` es el toque de siempre (y lo que se
 * asume si la petición no dice nada); `hold` y `release` existen para los equipos que se
 * manejan como en un mando físico:
 *
 * - **Mantener** — los presets de una cámara se recuperan con un toque y se **graban**
 *   manteniendo pulsado. Por protocolo son dos comandos distintos (VISCA: `3F 02` recupera,
 *   `3F 01` graba); el gesto lo pone el panel, no la cámara.
 * - **Soltar** — el movimiento PTZ arranca al pulsar la flecha y se para al soltarla.
 * - `mute` y `unmute` son del botón de silencio de un fader (`slider.mute`).
 */
export const TRIGGERS = ["press", "hold", "release", "mute", "unmute"] as const;
export const triggerSchema = z.enum(TRIGGERS);

/** Lo que dura «mantener pulsado» si el editor no dice otra cosa: el gesto de los mandos. */
export const HOLD_MS_DEFAULT = 2000;
/** Lo que hay que mantener para grabar encima de algo que no es un preset de cámara. */
export const HOLD_MS_SAVE = 4000;
export const HOLD_MS_MIN = 300;
export const HOLD_MS_MAX = 10_000;
export const HOLD_MESSAGE_DEFAULT = "Guardado";

/** Acción al mantener pulsado `ms` milisegundos. Sustituye al toque: nunca se envían los dos. */
export const holdSchema = z.object({
  /** Ausente = `HOLD_MS_DEFAULT`. Ver `holdMsOf`. */
  ms: z.number().int().min(HOLD_MS_MIN).max(HOLD_MS_MAX).optional(),
  /**
   * Aviso que salta en la tablet al cumplirse el tiempo («Preset 1 guardado»): es lo que le
   * dice a quien mantiene el dedo que ya puede soltar. Ausente = `HOLD_MESSAGE_DEFAULT`.
   */
  message: z.string().max(120).optional(),
  /** Al cumplirse el tiempo, la tablet pregunta, y solo se envía si se contesta que sí. */
  ask: z.boolean().optional(),
  action: actionSchema,
});

/**
 * Gestos opcionales de los elementos que se pulsan (`button`, `label`, `image`, `icon`). Un
 * slider, una macro o un estado no los llevan: su interacción ya es otra.
 *
 * ⚠️ Son acciones como `action`: pasan por `gestureActionsOf`, y de ahí por la autorización.
 */
const gestures = {
  hold: holdSchema.optional(),
  release: actionSchema.optional(),
};

/** Estilo presentacional de un elemento. Todo opcional: el runtime aplica sus defaults. */
export const elementStyleSchema = z.object({
  /** Color del texto o del trazo del icono (CSS). */
  color: z.string().optional(),
  /** Relleno de la caja: color sólido o gradiente CSS. */
  background: z.string().optional(),
  fontSize: z.number().positive().optional(),
  fontWeight: z.enum(["normal", "bold"]).optional(),
  align: z.enum(["left", "center", "right"]).optional(),
  /** Radio de esquina en px. */
  radius: z.number().min(0).optional(),
  opacity: z.number().min(0).max(1).optional(),
});

/**
 * Fondo de una página. Un color sólido, un gradiente CSS ya montado por el editor, o una
 * imagen subida (referida por `assetId`, servida same-origin — el navegador nunca la pide
 * a jaso-rc).
 */
export const backgroundSchema = z.discriminatedUnion("kind", [
  z.object({ kind: z.literal("color"), color: z.string().min(1) }),
  z.object({ kind: z.literal("gradient"), css: z.string().min(1) }),
  z.object({
    kind: z.literal("image"),
    assetId: z.string().min(1),
    fit: z.enum(["cover", "contain", "fill", "tile"]).default("cover"),
  }),
]);

/**
 * Lienzo de diseño de una página en modo libre. Los elementos se posicionan en px sobre este
 * lienzo y el runtime lo escala uniforme al viewport real de la tablet. Ausente = la página
 * sigue en modo rejilla (`columns`), como en v1.
 */
export const canvasSchema = z.object({
  w: z.number().int().positive(),
  h: z.number().int().positive(),
});

const widgetBase = z.object({
  id: z.string().min(1),
  x: z.number().int().min(0),
  y: z.number().int().min(0),
  w: z.number().int().min(1),
  h: z.number().int().min(1),
  /**
   * Capa. Solo importa en modo lienzo (elementos superpuestos sobre el fondo). Mayor = encima.
   * En modo rejilla no hay solapamiento y se ignora. Opcional (ausente ≡ 0) para que un layout
   * v1 y cualquier fixture escrito a mano sigan siendo un `Widget` válido sin tocarlos.
   */
  z: z.number().int().optional(),
});

export const buttonWidgetSchema = widgetBase.extend({
  kind: z.literal("button"),
  label: z.string().min(1),
  icon: z.string().optional(),
  ref: deviceRefSchema,
  command: z.string().min(1),
  params: commandParamsSchema.optional(),
  /** Texto del diálogo de confirmación. Ausente = sin confirmación. */
  confirm: z.string().optional(),
  /** Clave de `status` que dice si es lo que está puesto (la entrada activa): el botón se ilumina. */
  statusKey: z.string().min(1).optional(),
  /** Carga algo guardado en el equipo: debajo, la tablet dice cómo se usa. */
  preset: z.boolean().optional(),
  ...gestures,
});

export const sliderWidgetSchema = widgetBase
  .extend({
    kind: z.literal("slider"),
    label: z.string().min(1),
    ref: deviceRefSchema,
    command: z.string().min(1),
    /** Nombre del parámetro que espera el driver. jaso-rc usa siempre `value`. */
    param: z.string().min(1).default("value"),
    min: z.number(),
    max: z.number(),
    step: z.number().positive(),
    /**
     * `percent` muestra 0–100% sobre el rango real; `raw` muestra el valor crudo; `db`, los
     * decibelios de un fader de mesa M32/X32, que va de 0 a 1.
     */
    display: z.enum(["percent", "raw", "db"]).default("raw"),
    /**
     * Clave de `status` donde el equipo publica el valor actual (`level` en una carga DALI).
     * Ausente = el slider no sabe dónde está y arranca en el mínimo.
     *
     * Se declara aquí porque la API no lo publica (§7.2) y adivinarlo sería peor: un slider
     * que se sincroniza con la clave equivocada miente sobre el estado de la sala.
     */
    statusKey: z.string().min(1).optional(),
    /** El botón de silencio de un fader: sus comandos, del mismo equipo, y dónde dice si está callado. Con `light`, apaga una luz. */
    mute: z.object({ on: z.string().min(1), off: z.string().min(1), statusKey: z.string().min(1).optional(), light: z.boolean().optional() }).optional(),
    /** De pie o tumbado, elegido a mano. Ausente = lo decide la pantalla, según los que haya y lo que quepa. */
    orientation: z.enum(["vertical", "horizontal"]).optional(),
  })
  .refine((w) => w.min < w.max, {
    message: "el mínimo del slider debe ser menor que el máximo",
    path: ["min"],
  });

export const statusWidgetSchema = widgetBase.extend({
  kind: z.literal("status"),
  label: z.string().optional(),
  ref: deviceRefSchema,
  /**
   * Claves de `status` a mostrar. Ausente = todas.
   * `reachable` se renderiza aparte y siempre: es la única clave que ponen todos
   * los drivers. El resto del mapa es abierto y depende del driver.
   */
  keys: z.array(z.string().min(1)).optional(),
});

export const macroStepSchema = z.object({
  ref: deviceRefSchema,
  command: z.string().min(1),
  params: commandParamsSchema.optional(),
  /** Espera *antes* de este paso. Los equipos AV son lentos. */
  delayMs: z.number().int().min(0).max(60_000).optional(),
});

export const macroWidgetSchema = widgetBase.extend({
  kind: z.literal("macro"),
  label: z.string().min(1),
  icon: z.string().optional(),
  confirm: z.string().optional(),
  steps: z.array(macroStepSchema).min(1),
});

export const textWidgetSchema = widgetBase.extend({
  kind: z.literal("text"),
  text: z.string(),
  size: z.enum(["title", "body"]).default("body"),
});

export const spacerWidgetSchema = widgetBase.extend({
  kind: z.literal("spacer"),
});

/**
 * Etiqueta editable. Como `text`, pero estilable y con `action` opcional: una etiqueta puede
 * disparar una función del equipo igual que un botón. Sin `action` es puro rótulo.
 */
export const labelWidgetSchema = widgetBase.extend({
  kind: z.literal("label"),
  text: z.string(),
  /** Un icono delante del texto. */
  icon: z.string().optional(),
  style: elementStyleSchema.optional(),
  action: actionSchema.optional(),
  ...gestures,
});

/** Imagen subida (`assetId`, servida same-origin). Con `action` opcional, es un botón con imagen. */
export const imageWidgetSchema = widgetBase.extend({
  kind: z.literal("image"),
  assetId: z.string().min(1),
  fit: z.enum(["cover", "contain", "fill"]).default("contain"),
  style: elementStyleSchema.optional(),
  action: actionSchema.optional(),
  ...gestures,
});

/** Icono de la biblioteca AV incrustada (`iconId`), resuelto sin red. Con `action` opcional. */
export const iconWidgetSchema = widgetBase.extend({
  kind: z.literal("icon"),
  iconId: z.string().min(1),
  style: elementStyleSchema.optional(),
  action: actionSchema.optional(),
  ...gestures,
});

/** Una entrada («in3») o una salida («out1») de una matriz. */
const matrixPointSchema = z.object({ key: z.string().min(1), label: z.string().min(1) });
export const MATRIX_MAX = 64;

/**
 * Una matriz entera: se elige una entrada, se tocan las salidas y se aplica. Cada cruce es un comando del
 * equipo (`crossCommand`), y su estado lleva el mismo nombre. Una salida solo tiene una entrada.
 */
export const matrixWidgetSchema = widgetBase.extend({
  kind: z.literal("matrix"),
  ref: deviceRefSchema,
  inputs: z.array(matrixPointSchema).min(1).max(MATRIX_MAX),
  outputs: z.array(matrixPointSchema).min(1).max(MATRIX_MAX),
  /** Las salidas que se pueden tapar: `blank1` se tapa con `blank1_on` y se enseña con `blank1_off`. */
  covers: z.array(matrixPointSchema).max(MATRIX_MAX).optional(),
});

export const widgetSchema = z.discriminatedUnion("kind", [
  matrixWidgetSchema,
  buttonWidgetSchema,
  statusWidgetSchema,
  macroWidgetSchema,
  textWidgetSchema,
  spacerWidgetSchema,
  labelWidgetSchema,
  imageWidgetSchema,
  iconWidgetSchema,
  // sliderWidgetSchema lleva .refine(), que produce un ZodEffects y no vale en un
  // discriminatedUnion. Se valida aparte, en `widgetSchemaWithSlider`.
]);

/** Unión completa. Más lenta que `widgetSchema` (prueba rama a rama) pero exacta. */
export const widgetSchemaWithSlider = z.union([widgetSchema, sliderWidgetSchema]);

export const pageSchema = z.object({
  id: z.string().min(1),
  title: z.string().min(1),
  columns: z.number().int().min(1).max(24).default(6),
  /**
   * Presente = página en **modo lienzo**: los `x/y/w/h` de sus elementos son px sobre este
   * lienzo y se posicionan en absoluto. Ausente = **modo rejilla** (`columns`), como en v1.
   */
  canvas: canvasSchema.optional(),
  /** Enseñar el lienzo tal como se dibujó. Ausente = la tablet lo recoloca para su pantalla. */
  fixed: z.boolean().optional(),
  /** Fondo de la página. Ausente = el fondo por defecto del tema. */
  background: backgroundSchema.optional(),
  widgets: z.array(widgetSchemaWithSlider),
});

export const layoutSchema = z.object({
  schemaVersion: z.literal(LAYOUT_SCHEMA_VERSION),
  name: z.string().min(1),
  pages: z.array(pageSchema).min(1),
});

export type DeviceRef = z.infer<typeof deviceRefSchema>;
export type CommandParams = z.infer<typeof commandParamsSchema>;
export type Action = z.infer<typeof actionSchema>;
export type Trigger = z.infer<typeof triggerSchema>;
export type Hold = z.infer<typeof holdSchema>;
export type ElementStyle = z.infer<typeof elementStyleSchema>;
export type Background = z.infer<typeof backgroundSchema>;
export type Canvas = z.infer<typeof canvasSchema>;
export type ButtonWidget = z.infer<typeof buttonWidgetSchema>;
export type SliderWidget = z.infer<typeof sliderWidgetSchema>;
export type StatusWidget = z.infer<typeof statusWidgetSchema>;
export type MacroStep = z.infer<typeof macroStepSchema>;
export type MacroWidget = z.infer<typeof macroWidgetSchema>;
export type TextWidget = z.infer<typeof textWidgetSchema>;
export type SpacerWidget = z.infer<typeof spacerWidgetSchema>;
export type LabelWidget = z.infer<typeof labelWidgetSchema>;
export type ImageWidget = z.infer<typeof imageWidgetSchema>;
export type IconWidget = z.infer<typeof iconWidgetSchema>;
export type MatrixWidget = z.infer<typeof matrixWidgetSchema>;
export type Widget = z.infer<typeof widgetSchemaWithSlider>;
export type Page = z.infer<typeof pageSchema>;
export type Layout = z.infer<typeof layoutSchema>;

export function refKey(ref: DeviceRef): string {
  return `${ref.serverId} ${ref.deviceId}`;
}

/** El comando que lleva una entrada a una salida. */
export const crossCommand = (output: string, input: string): string => `${output}_${input}`;

/** Todos los cruces de una matriz, y lo de tapar sus salidas, que va igual: «on» u «off» en lugar de la entrada. */
export const crossesOf = (widget: Pick<MatrixWidget, "inputs" | "outputs" | "covers">): { output: string; input: string; command: string }[] =>
  [
    ...widget.outputs.flatMap((o) => widget.inputs.map((i) => ({ output: o.key, input: i.key }))),
    ...(widget.covers ?? []).flatMap((c) => ["on", "off"].map((input) => ({ output: c.key, input }))),
  ].map((c) => ({ ...c, command: crossCommand(c.output, c.input) }));

/**
 * El `action` de un elemento, si lo tiene. Solo los elementos presentacionales de v2
 * (`label`/`image`/`icon`) lo llevan; `button`/`slider` guardan su enlace en campos planos
 * y no pasan por aquí (ya los cuentan los `switch` de abajo). Centralizarlo evita que un
 * elemento con binding se cuele sin que la autorización lo vea.
 */
export function actionOf(widget: Widget): Action | undefined {
  return "action" in widget ? widget.action : undefined;
}

/**
 * Las acciones de los gestos de un elemento (mantener, soltar), además de la del toque.
 * Mismo motivo que `actionOf`: un comando que se dispara al mantener pulsado tiene que pasar
 * por la autorización igual que el del toque, o grabar un preset sería la puerta trasera.
 */
export function gestureActionsOf(widget: Widget): Action[] {
  const actions: Action[] = [];
  if ("hold" in widget && widget.hold) actions.push(widget.hold.action);
  if ("release" in widget && widget.release) actions.push(widget.release);
  if (widget.kind === "slider" && widget.mute) {
    // El silencio de un fader pasa por la misma autorización.
    actions.push({ ref: widget.ref, command: widget.mute.on }, { ref: widget.ref, command: widget.mute.off });
  }
  // Y los cruces de una matriz.
  if (widget.kind === "matrix") for (const { command } of crossesOf(widget)) actions.push({ ref: widget.ref, command });
  return actions;
}

/** La acción de un gesto concreto que no es el toque, si el elemento la declara. */
export function gestureActionOf(widget: Widget, trigger: Exclude<Trigger, "press">): Action | undefined {
  if (trigger === "hold") return "hold" in widget ? widget.hold?.action : undefined;
  if (trigger === "release") return "release" in widget ? widget.release : undefined;
  if (widget.kind !== "slider" || !widget.mute) return undefined;
  return { ref: widget.ref, command: trigger === "mute" ? widget.mute.on : widget.mute.off };
}

/** Cuánto hay que mantener pulsado para que cuente como `hold`. */
export function holdMsOf(hold: Hold): number {
  return hold.ms ?? HOLD_MS_DEFAULT;
}

/**
 * Los equipos que un widget toca. Un botón o un slider, uno; una macro, uno por paso; un
 * texto o un espaciador, ninguno; cualquier elemento con `action`, el suyo. Copiar este
 * `switch` a mano en cada sitio que lo necesita es justo cómo un widget nuevo se cuela sin
 * que la autorización se entere de él.
 */
export function refsOfWidget(widget: Widget): DeviceRef[] {
  // Todos sus cruces son del mismo equipo.
  if (widget.kind === "matrix") return [widget.ref];
  const refs: DeviceRef[] = [];
  switch (widget.kind) {
    case "button":
    case "slider":
    case "status":
      refs.push(widget.ref);
      break;
    case "macro":
      for (const step of widget.steps) refs.push(step.ref);
      break;
  }
  const action = actionOf(widget);
  if (action) refs.push(action.ref);
  for (const gesture of gestureActionsOf(widget)) refs.push(gesture.ref);
  return refs;
}

/** El widget con ese id, mirado en todas las páginas. La tablet solo puede nombrar los suyos. */
export function findWidget(layout: Layout, widgetId: string): Widget | undefined {
  for (const page of layout.pages) {
    const widget = page.widgets.find((w) => w.id === widgetId);
    if (widget) return widget;
  }
  return undefined;
}

/** Todos los equipos que un layout necesita sondear. Alimenta el motor de estado. */
export function deviceRefsOf(layout: Layout): DeviceRef[] {
  const seen = new Map<string, DeviceRef>();
  for (const ref of eachRef(layout)) seen.set(refKey(ref), ref);
  return [...seen.values()];
}

/**
 * Todos los pares (equipo, comando) que un layout puede ejecutar.
 *
 * El servidor autoriza contra esto: un panel emparejado al Aula 3 no puede apagar
 * el proyector del auditorio aunque manipule la petición. Por eso vive aquí y no
 * en el editor: es una regla de seguridad, no de presentación.
 */
export function commandRefsOf(layout: Layout): { ref: DeviceRef; command: string }[] {
  const seen = new Map<string, { ref: DeviceRef; command: string }>();
  const add = (ref: DeviceRef, command: string) => {
    seen.set(`${refKey(ref)} ${command}`, { ref, command });
  };
  for (const page of layout.pages) {
    for (const w of page.widgets) {
      switch (w.kind) {
        case "button":
        case "slider":
          add(w.ref, w.command);
          break;
        case "macro":
          for (const step of w.steps) add(step.ref, step.command);
          break;
      }
      const action = actionOf(w);
      if (action) add(action.ref, action.command);
      for (const gesture of gestureActionsOf(w)) add(gesture.ref, gesture.command);
    }
  }
  return [...seen.values()];
}

function* eachRef(layout: Layout): Generator<DeviceRef> {
  for (const page of layout.pages) {
    for (const w of page.widgets) yield* refsOfWidget(w);
  }
}

/**
 * Todos los assets (imágenes subidas) que un layout referencia: fondos de página de tipo
 * imagen y elementos `image`. La recogida de huérfanos (P6.2) borra los que ya no aparezcan
 * aquí, así que un asset nuevo que no pase por esta función se borraría por error.
 */
export function assetIdsOf(layout: Layout): string[] {
  const ids = new Set<string>();
  for (const page of layout.pages) {
    if (page.background?.kind === "image") ids.add(page.background.assetId);
    for (const w of page.widgets) {
      if (w.kind === "image") ids.add(w.assetId);
    }
  }
  return [...ids];
}

/**
 * Sube un documento de layout guardado al esquema actual antes de validarlo. Los cambios de
 * v1→v2 son todos aditivos y opcionales (fondo, lienzo, `z`, elementos nuevos, `action`), así
 * que basta con re-sellar la versión: una página de rejilla v1 sigue siendo válida como página
 * de rejilla v2, con los mismos `columns` y las mismas coordenadas de celda.
 *
 * Se aplica al **leer** de la base de datos (ver `LayoutRepo`), no al escribir: los layouts en
 * las tablets colgadas de la pared se guardaron como v1 y deben poder leerse sin migración SQL.
 */
export function upgradeLayout(raw: unknown): unknown {
  if (raw && typeof raw === "object" && "schemaVersion" in raw) {
    const doc = raw as Record<string, unknown>;
    if (doc["schemaVersion"] === 1) return { ...doc, schemaVersion: LAYOUT_SCHEMA_VERSION };
  }
  return raw;
}
