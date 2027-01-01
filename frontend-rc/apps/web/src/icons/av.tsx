import type { ReactElement } from "react";
import { ICON_THEMES } from "./iconos.js";
import { tr } from "../idioma.js";

/**
 * Biblioteca de iconos audiovisuales incrustada. No son assets subidos: viven en el bundle y
 * se resuelven por `iconId` sin ninguna petición de red, así una tablet los pinta aunque el
 * servidor de assets no conteste. Un elemento `icon` del layout (P6.1) guarda solo su `iconId`.
 *
 * Todos comparten el mismo lienzo (24×24, trazo `currentColor`): heredan el color del
 * `style.color` del elemento y escalan sin pixelarse. Añadir uno nuevo es una entrada más aquí.
 */

/** El cuerpo (paths) de cada icono. El `<svg>` envolvente lo pone `AvIcon`. */
export const AV_ICONS: Record<string, { label: string; body: ReactElement }> = {
  projector: {
    label: tr("Proyector", "Projector"),
    body: (
      <>
        <rect x="2" y="7" width="16" height="10" rx="2" />
        <circle cx="9" cy="12" r="3" />
        <path d="M18 10l4-1v6l-4-1" />
      </>
    ),
  },
  screen: {
    label: tr("Pantalla", "Screen"),
    body: (
      <>
        <path d="M3 4h18" />
        <rect x="6" y="4" width="12" height="10" rx="1" />
      </>
    ),
  },
  monitor: {
    label: tr("Monitor", "Monitor"),
    body: (
      <>
        <rect x="3" y="4" width="18" height="12" rx="2" />
        <path d="M8 20h8M12 16v4" />
      </>
    ),
  },
  laptop: {
    label: tr("Portátil", "Laptop"),
    body: (
      <>
        <rect x="5" y="5" width="14" height="9" rx="1" />
        <path d="M3 18h18l-1.5-2.5H4.5z" />
      </>
    ),
  },
  speaker: {
    label: tr("Altavoz", "Speaker"),
    body: (
      <>
        <rect x="6" y="3" width="12" height="18" rx="2" />
        <circle cx="12" cy="14" r="3" />
        <circle cx="12" cy="7" r="1" />
      </>
    ),
  },
  volume: {
    label: tr("Volumen", "Volume"),
    body: (
      <>
        <path d="M11 5 6 9H3v6h3l5 4z" />
        <path d="M16 9a4 4 0 0 1 0 6" />
        <path d="M19 6a8 8 0 0 1 0 12" />
      </>
    ),
  },
  mute: {
    label: tr("Silencio", "Mute"),
    body: (
      <>
        <path d="M11 5 6 9H3v6h3l5 4z" />
        <path d="M17 9l5 6M22 9l-5 6" />
      </>
    ),
  },
  microphone: {
    label: tr("Micrófono", "Microphone"),
    body: (
      <>
        <rect x="9" y="3" width="6" height="11" rx="3" />
        <path d="M6 11a6 6 0 0 0 12 0" />
        <path d="M12 17v4M9 21h6" />
      </>
    ),
  },
  camera: {
    label: tr("Cámara", "Camera"),
    body: (
      <>
        <rect x="3" y="6" width="12" height="12" rx="2" />
        <path d="M15 10l6-3v10l-6-3z" />
      </>
    ),
  },
  hdmi: {
    label: "HDMI",
    body: (
      <>
        <path d="M5 8h14v3l-2 2H7l-2-2z" />
        <path d="M9 13v3h6v-3" />
      </>
    ),
  },
  source: {
    label: tr("Fuente", "Source"),
    body: (
      <>
        <path d="M4 8h13l-3-3" />
        <path d="M20 16H7l3 3" />
      </>
    ),
  },
  matrix: {
    label: tr("Matriz", "Matrix"),
    body: (
      <>
        <rect x="3" y="3" width="18" height="18" rx="2" />
        <path d="M9 3v18M15 3v18M3 9h18M3 15h18" />
      </>
    ),
  },
  light: {
    label: tr("Luz", "Light"),
    body: (
      <>
        <path d="M12 3a6 6 0 0 0-4 10c1 1 1 2 1 3h6c0-1 0-2 1-3a6 6 0 0 0-4-10z" />
        <path d="M9 18h6M10 21h4" />
      </>
    ),
  },
  brightness: {
    label: tr("Brillo", "Brightness"),
    body: (
      <>
        <circle cx="12" cy="12" r="4" />
        <path d="M12 2v3M12 19v3M2 12h3M19 12h3M5 5l2 2M17 17l2 2M19 5l-2 2M7 17l-2 2" />
      </>
    ),
  },
  blackout: {
    label: tr("Oscurecer", "Dim"),
    body: (
      <>
        <path d="M3 3h18" />
        <path d="M6 3c0 6-1 11-3 15M12 3v18M18 3c0 6 1 11 3 15" />
      </>
    ),
  },
  power: {
    label: tr("Encendido", "Power"),
    body: (
      <>
        <path d="M12 3v9" />
        <path d="M6.5 7a8 8 0 1 0 11 0" />
      </>
    ),
  },
  play: {
    label: tr("Reproducir", "Play"),
    body: <path d="M8 5v14l11-7z" />,
  },
  pause: {
    label: tr("Pausa", "Pause"),
    body: <path d="M9 5v14M15 5v14" />,
  },
  stop: {
    label: tr("Parar", "Stop"),
    body: <rect x="6" y="6" width="12" height="12" rx="1" />,
  },
  up: {
    label: tr("Arriba", "Up"),
    body: <path d="M5 15l7-7 7 7" />,
  },
  down: {
    label: tr("Abajo", "Down"),
    body: <path d="M5 9l7 7 7-7" />,
  },
  left: {
    label: tr("Izquierda", "Left"),
    body: <path d="M15 5l-7 7 7 7" />,
  },
  right: {
    label: tr("Derecha", "Right"),
    body: <path d="M9 5l7 7-7 7" />,
  },
  center: {
    label: tr("Centro", "Center"),
    body: <><circle cx="12" cy="12" r="6" /><path d="M12 2v4M12 18v4M2 12h4M18 12h4" /></>,
  },
  zoomin: {
    label: tr("Acercar", "Zoom in"),
    body: <><circle cx="10" cy="10" r="6.5" /><path d="M15 15l6 6M7 10h6M10 7v6" /></>,
  },
  zoomout: {
    label: tr("Alejar", "Zoom out"),
    body: <><circle cx="10" cy="10" r="6.5" /><path d="M15 15l6 6M7 10h6" /></>,
  },
  focus: {
    label: tr("Enfocar", "Focus"),
    body: <><path d="M4 8V4h4M16 4h4v4M20 16v4h-4M8 20H4v-4" /><circle cx="12" cy="12" r="3" /></>,
  },
};

/** Los demás son dibujos de la fuente «Regidor Iconos», y su id es el propio símbolo: «🎬». */
const GLYPHS = new Map(ICON_THEMES.flatMap(([, icons]) => icons).map((icon, i) => [icon, String.fromCodePoint(0xe000 + i)]));

/** Los `iconId` audiovisuales, para la paleta del editor. */
export function avIconIds(): string[] {
  return Object.keys(AV_ICONS);
}

export function hasAvIcon(id: string): boolean {
  return id in AV_ICONS || GLYPHS.has(id);
}

interface AvIconProps {
  id: string;
  /** Lado del cuadrado en px. Por defecto ocupa el alto disponible (`1em`). */
  size?: number | string;
  className?: string;
  /** Texto accesible. Ausente = decorativo (`aria-hidden`). */
  title?: string;
}

/**
 * Pinta un icono AV por su id. Si el id no existe (un layout que quedó apuntando a un icono
 * retirado), pinta un marcador neutro en vez de nada: el hueco del elemento se sigue viendo.
 */
export function AvIcon({ id, size = "1em", className, title }: AvIconProps): ReactElement {
  const glyph = GLYPHS.get(id);
  if (glyph) {
    return (
      <svg className={className} width={size} height={size} viewBox="0 0 24 24" fill="currentColor" role={title ? "img" : undefined} aria-hidden={title ? undefined : true}>
        {title && <title>{title}</title>}
        <text x="12" y="21.12" textAnchor="middle" style={{ font: '24px "Regidor Iconos"' }}>{glyph}</text>
      </svg>
    );
  }
  const icon = AV_ICONS[id];
  return (
    <svg
      className={className}
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={2}
      strokeLinecap="round"
      strokeLinejoin="round"
      role={title ? "img" : undefined}
      aria-hidden={title ? undefined : true}
    >
      {title && <title>{title}</title>}
      {icon ? icon.body : <path d="M4 4h16v16H4z M8 12h8" />}
    </svg>
  );
}
