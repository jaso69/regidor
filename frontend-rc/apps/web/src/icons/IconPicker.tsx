import { useState } from "react";
import { AvIcon, avIconIds } from "./av.js";
import { ICON_THEMES } from "./iconos.js";

const THEMES: readonly (readonly [string, readonly string[]])[] = [["Audiovisual", avIconIds()], ...ICON_THEMES];

/** Los iconos, por temas. Con `onClear` se puede dejar sin ninguno. */
export function IconPicker({ value, onPick, onClear }: { value?: string | undefined; onPick: (id: string) => void; onClear?: () => void }) {
  const [theme, setTheme] = useState(() => Math.max(0, THEMES.findIndex(([, icons]) => value !== undefined && icons.includes(value))));
  return (
    <div className="icon-picker">
      <div className="icon-picker-head">
        <select aria-label="Tema de los iconos" value={theme} onChange={(e) => setTheme(Number(e.target.value))}>
          {THEMES.map(([name], i) => <option key={name} value={i}>{name}</option>)}
        </select>
        {onClear && <button type="button" className="link" disabled={!value} onClick={onClear}>Sin icono</button>}
      </div>
      <div className="icon-grid">
        {THEMES[theme]![1].map((id) => (
          <button key={id} type="button" aria-label={`Icono ${id}`} aria-pressed={id === value} className={id === value ? "icon-btn active" : "icon-btn"} onClick={() => onPick(id)}>
            <AvIcon id={id} />
          </button>
        ))}
      </div>
    </div>
  );
}
