#!/usr/bin/env bash
#
# Verificación de la interfaz con un navegador DE VERDAD (fases 6 y 7).
#
# Compila el binario, lo arranca con datos de usar y tirar, lanza Firefox headless con
# WebDriver BiDi y le pregunta qué quedó pintado en el DOM: el login, el runtime de la
# tablet, el editor con un servidor y un layout de verdad, y que un layout guardado se
# cargue en el editor (el campo `layout` del registro).
#
# No sustituye a los tests: comprueba lo que ningún test de Go puede comprobar —que el
# build de React que viaja dentro del binario funcione contra esta API—.
#
# Uso:  tools/ui.sh
#   PUERTO=8299            puerto del servidor de pruebas
#   PUERTO_CDP=9222        puerto de depuración de Firefox
#   JASO_PANEL_ADMIN_PASSWORD=...   contraseña del editor en la prueba
#
set -euo pipefail

RAIZ="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PUERTO="${PUERTO:-8299}"
PUERTO_CDP="${PUERTO_CDP:-9222}"
PASSWORD="${JASO_PANEL_ADMIN_PASSWORD:-prueba-de-paridad}"
BIN="$RAIZ/bin/jaso-panel"

if ! command -v firefox >/dev/null 2>&1; then
  echo "Hace falta Firefox para esta comprobación (no se ha ejecutado nada)." >&2
  exit 2
fi

TRABAJO="$(mktemp -d "${TMPDIR:-/tmp}/ui-jaso-panel.XXXXXX")"
export TMPDIR="$TRABAJO/tmp"
mkdir -p "$TMPDIR"

PIDS=()
limpiar() {
  for pid in "${PIDS[@]:-}"; do kill -9 "$pid" 2>/dev/null || true; done
  wait 2>/dev/null || true
}
trap limpiar EXIT

if [ ! -x "$BIN" ]; then
  echo "== compilando el binario =="
  ( cd "$RAIZ" && go build -o "$BIN" ./cmd/jaso-panel )
fi

# --- servidor con datos de usar y tirar ---
SECRETO="$(head -c 32 /dev/urandom | base64)"
JASO_PANEL_SECRET="$SECRETO" JASO_PANEL_DATA_DIR="$TRABAJO/datos" \
  JASO_PANEL_ADMIN_PASSWORD="$PASSWORD" "$BIN" -gen-password >/dev/null

echo "== arrancando el panel en el puerto $PUERTO =="
JASO_PANEL_SECRET="$SECRETO" JASO_PANEL_DATA_DIR="$TRABAJO/datos" \
  JASO_PANEL_HOST=127.0.0.1 JASO_PANEL_PORT="$PUERTO" "$BIN" >"$TRABAJO/panel.log" 2>&1 &
PIDS+=($!)
for _ in $(seq 1 80); do
  curl -fsS "http://127.0.0.1:$PUERTO/health" >/dev/null 2>&1 && break
  sleep 0.25
done
curl -fsS "http://127.0.0.1:$PUERTO/health" >/dev/null || { echo "el panel no arrancó" >&2; exit 1; }

# --- navegador con perfil limpio (sin cookies de pasadas anteriores) ---
PERFIL="$TRABAJO/perfil"
mkdir -p "$PERFIL"
printf 'user_pref("remote.active-protocols", 3);\nuser_pref("remote.enabled", true);\nuser_pref("intl.accept_languages", "es-ES, es");\n' >"$PERFIL/user.js"

echo "== arrancando Firefox headless (BiDi en $PUERTO_CDP) =="
firefox --headless --remote-debugging-port="$PUERTO_CDP" --profile "$PERFIL" about:blank \
  >"$TRABAJO/firefox.log" 2>&1 &
PIDS+=($!)
for _ in $(seq 1 60); do
  curl -s -o /dev/null "http://127.0.0.1:$PUERTO_CDP/" && break
  sleep 0.25
done

echo "== comprobando pantallas =="
JASO_PANEL_ADMIN_PASSWORD="$PASSWORD" node "$RAIZ/tools/ui.mjs" \
  "$PUERTO_CDP" "http://127.0.0.1:$PUERTO"
