/** El icono que le toca a algo por cómo se llama, o por lo que hace. `undefined`: ninguno claro. */

const BY_NAME: [RegExp, string][] = [
  [/port[aá]til|laptop|notebook/i, "laptop"],
  [/\bpc\b|ordenador|equipo de sala|computer/i, "🖥"],
  [/c[aá]mara|\bcameras?\b|ptz/i, "camera"],
  [/proyector|projector|ca[ñn][oó]n/i, "projector"],
  [/\btela\b|pantalla motorizada|(projection|motori[sz]ed) screen/i, "screen"],
  [/monitor|televis|\btv\b|display|pantalla|\bscreen\b|video ?wall|\bled\b/i, "monitor"],
  [/micr[oó]|\bmics?\b|solapa|lavalier|\bmano\b|handheld|diadema|headset/i, "microphone"],
  [/graba|record/i, "⏺"],
  [/streaming|emisi[oó]n|directo|broadcast|\blive\b/i, "📡"],
  [/m[uú]sica?\b/i, "🎵"],
  [/luz|luces|foco|ilumina|l[aá]mpara|\blights?\b|lighting|\blamps?\b|casambi|dali/i, "light"],
  [/matriz|matrix|conmutador|switcher/i, "matrix"],
  [/sonido|\bsound\b|audio|altavo|speaker|volumen|volume|mesa|mixer|console/i, "speaker"],
  [/v[ií]deo|blu-?ray|\bdvd\b|pel[ií]cula|cine|\b(movie|film)\b/i, "🎬"],
  [/reproductor|\bplayer\b/i, "play"],
  [/navegador|browser|internet|\bweb\b/i, "🌐"],
  [/video ?conferenc|teams|zoom|llamada|\bcalls?\b/i, "📞"],
  [/reuni[oó]n|meeting/i, "👥"],
  [/presentaci[oó]n|presentation|ponencia|\btalk\b/i, "📊"],
  [/noche|night/i, "🌙"],
];

const BY_COMMAND: [RegExp, string][] = [
  [/^ptz_up$/, "up"],
  [/^ptz_down$/, "down"],
  [/^ptz_left$/, "left"],
  [/^ptz_right$/, "right"],
  [/^ptz_home$/, "center"],
  [/^zoom_in$/, "zoomin"],
  [/^zoom_out$/, "zoomout"],
  [/^focus_/, "focus"],
  [/^tracking_/, "👤"],
  [/^(power_)?(on|off)$|^(encender|apagar)\b/i, "power"],
  [/mute.*_off$/, "volume"],
  [/mute.*_on$/, "mute"],
  [/^(blackout|blank\d*)_off$|^backlight_on$/, "👁"],
  [/^(blackout|blank\d*)_on$|^backlight_off$/, "blackout"],
  [/^freeze_on$/, "pause"],
  [/^freeze_off$/, "play"],
  [/^input_|^out\d+_in/, "source"],
];

const BY_DRIVER: Record<string, string> = {
  pjlink: "projector", "philips-sicp": "monitor", "samsung-mdc": "monitor", "lg-signage": "monitor", "novastar-vx": "monitor",
  "extron-sis": "matrix", "kramer-matriz": "matrix", "midas-x32": "speaker", "biamp-tesira": "speaker", "qsys-core": "speaker",
  macros: "▶", "canon-xc": "camera", "aver-visca": "camera", "casambi-lithernet": "light", "dali-lunatone": "light", "dali-load": "light",
};

const find = (list: [RegExp, string][], text: string) => list.find(([re]) => re.test(text))?.[1];

/** Un botón: primero su nombre, que se lo ha puesto alguien; luego lo que hace. */
export function buttonIcon(label: string, command: string): string | undefined {
  const does = find(BY_COMMAND, command);
  return does === undefined || does === "source" ? (find(BY_NAME, label) ?? does) : does;
}

/** El título de un equipo o de una salida. */
export function titleIcon(title: string, driver = ""): string | undefined {
  return find(BY_NAME, title) ?? BY_DRIVER[driver];
}
