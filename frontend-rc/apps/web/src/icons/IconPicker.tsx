import { useState } from "react";
import { AvIcon, avIconIds } from "./av.js";
import { ICON_THEMES } from "./iconos.js";
import { tr } from "../idioma.js";

/** Los temas de iconos.ts, que lo hace un programa. */
export const ENGLISH: Record<string, string> = {
  "Vídeo y equipos": "Video and equipment",
  "Lugares": "Places",
  "Personas": "People",
  "Seguridad": "Security",
  "Números y signos": "Numbers and signs",
  "Trabajo e industria": "Work and industry",
  "Tiempo y naturaleza": "Weather and nature",
  "Tráfico y transporte": "Traffic and transport",
  "Deporte y ocio": "Sport and leisure",
  "Horas": "Clock times",
};

const THEMES: readonly (readonly [string, readonly string[]])[] = [[tr("Audiovisual", "AV"), avIconIds()], ...ICON_THEMES.map(([name, icons]) => [tr(name, ENGLISH[name] ?? name), icons] as const)];

/** Los iconos, por temas. Con `onClear` se puede dejar sin ninguno. */
export function IconPicker({ value, onPick, onClear }: { value?: string | undefined; onPick: (id: string) => void; onClear?: () => void }) {
  const [theme, setTheme] = useState(() => Math.max(0, THEMES.findIndex(([, icons]) => value !== undefined && icons.includes(value))));
  return (
    <div className="icon-picker">
      <div className="icon-picker-head">
        <select aria-label={tr("Tema de los iconos", "Icon theme")} value={theme} onChange={(e) => setTheme(Number(e.target.value))}>
          {THEMES.map(([name], i) => <option key={name} value={i}>{name}</option>)}
        </select>
        {onClear && <button type="button" className="link" disabled={!value} onClick={onClear}>{tr("Sin icono", "No icon")}</button>}
      </div>
      <div className="icon-grid">
        {THEMES[theme]![1].map((id) => (
          <button key={id} type="button" aria-label={tr(`Icono ${id}`, `Icon ${id}`)} aria-pressed={id === value} className={id === value ? "icon-btn active" : "icon-btn"} onClick={() => onPick(id)}>
            <AvIcon id={id} />
          </button>
        ))}
      </div>
    </div>
  );
}
