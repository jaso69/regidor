import type { Background, ElementStyle } from "@jaso-panel/shared";
import type { CSSProperties } from "react";

/** Los assets se sirven same-origin y en abierto (P6.2): un `<img>` no puede llevar credencial. */
export function assetUrl(id: string): string {
  return `/api/assets/${encodeURIComponent(id)}`;
}

/** El fondo de una página como estilo CSS: color, gradiente ya montado, o imagen subida. */
export function backgroundStyle(bg: Background | undefined): CSSProperties {
  if (!bg) return {};
  if (bg.kind === "color") return { background: bg.color };
  if (bg.kind === "gradient") return { background: bg.css };
  const url = `url("${assetUrl(bg.assetId)}")`;
  if (bg.fit === "tile") return { backgroundImage: url, backgroundRepeat: "repeat" };
  return {
    backgroundImage: url,
    backgroundSize: bg.fit === "fill" ? "100% 100%" : bg.fit,
    backgroundRepeat: "no-repeat",
    backgroundPosition: "center",
  };
}

/** El estilo declarado de un elemento, traducido a CSS. Todo opcional; lo ausente usa el default. */
export function elementStyleToCss(s: ElementStyle | undefined): CSSProperties {
  if (!s) return {};
  const css: CSSProperties = {};
  if (s.color) css.color = s.color;
  if (s.background) css.background = s.background;
  if (s.fontSize) css.fontSize = s.fontSize;
  if (s.fontWeight) css.fontWeight = s.fontWeight;
  if (s.align) css.textAlign = s.align;
  if (s.radius !== undefined) css.borderRadius = s.radius;
  if (s.opacity !== undefined) css.opacity = s.opacity;
  return css;
}
