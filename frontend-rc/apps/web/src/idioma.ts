/**
 * Español e inglés. Cada texto lleva los dos juntos, donde se usa: `tr("sí", "yes")`. Así no puede faltar
 * una traducción. El idioma se decide al cargar la página, y cambiarlo la vuelve a cargar: por eso `tr`
 * vale también en las constantes de un módulo.
 */
const KEY = "idioma";

/** El del navegador: en español para quien lo tiene en español o en otra lengua de España; para los demás, inglés. */
export function isEnglish(saved: string | null, browser: string): boolean {
  if (saved === "es" || saved === "en") return saved === "en";
  return !["es", "ca", "gl", "eu", "ast", "an"].includes(browser.toLowerCase().split("-")[0]!);
}

function saved(): string | null {
  try {
    return localStorage.getItem(KEY);
  } catch {
    return null;
  }
}

export const english = isEnglish(saved(), navigator.language || "es");

export const tr = (es: string, en: string): string => (english ? en : es);

/** Al arrancar: para el navegador, y para los mensajes y las páginas que hace el servidor. */
export function announce(): void {
  const code = english ? "en" : "es";
  document.documentElement.lang = code;
  document.cookie = `regidor_idioma=${code}; path=/; max-age=31536000; samesite=lax`;
  // El botón de la ventana de Regidor, que tiene sus propias pestañas.
  window.addEventListener("regidor-idioma", toggleLanguage);
}

const before = new Set<() => void>();

/** Lo que haya que guardar antes de que el cambio de idioma vuelva a cargar la página. */
export const beforeToggle = (fn: () => void) => void before.add(fn);

/** Pasa al otro idioma. Lo elegido se recuerda en este navegador. */
export function toggleLanguage(): void {
  try {
    before.forEach((fn) => fn());
    localStorage.setItem(KEY, english ? "es" : "en");
  } catch {
    return;
  }
  window.location.reload();
}
