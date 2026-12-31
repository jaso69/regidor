#!/usr/bin/env bash
#
# Banco de pruebas de paridad (fase 7): levanta el jaso-rc de mentira y los DOS
# servidores del panel —el TypeScript original y el Go portado— contra bases de datos
# separadas, lanza la misma secuencia contra ambos y compara las respuestas.
#
# El servidor TypeScript es la especificación: mientras siga dando las mismas respuestas,
# el puerto es fiel. Cuando se retire el TS, este script queda como red de seguridad
# contra el propio historial (y `tools/paridad.mjs` se puede apuntar a cualquier par de
# servidores).
#
# Uso:  tools/paridad.sh
#   FRONTEND_RC=../frontend-rc   (dónde vive el original)
#   JASO_PANEL_BIN=./bin/jaso-panel        (binario Go ya compilado; si no existe, se compila)
#
set -euo pipefail

RAIZ="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
FRONTEND_RC="${FRONTEND_RC:-$(cd "$(dirname "$0")/../../frontend-rc" && pwd)}"
BIN="${JASO_PANEL_BIN:-$RAIZ/bin/jaso-panel}"

PUERTO_MOCK="${PUERTO_MOCK:-9180}"
PUERTO_TS="${PUERTO_TS:-9190}"
PUERTO_GO="${PUERTO_GO:-9191}"

PASSWORD="${PASSWORD:-prueba-de-paridad}"
TRABAJO="$(mktemp -d "${TMPDIR:-/tmp}/paridad-jaso-panel.XXXXXX")"
export TMPDIR="$TRABAJO/tmp"
mkdir -p "$TMPDIR"

PIDS=()
limpiar() {
  for pid in "${PIDS[@]:-}"; do kill "$pid" 2>/dev/null || true; done
  wait 2>/dev/null || true
}
trap limpiar EXIT

if [ ! -d "$FRONTEND_RC/apps/server" ]; then
  echo "No encuentro el servidor TypeScript en $FRONTEND_RC" >&2
  exit 2
fi

if [ ! -x "$BIN" ]; then
  echo "== compilando el binario Go =="
  ( cd "$RAIZ" && go build -o "$BIN" ./cmd/jaso-panel )
fi

SECRETO="$(head -c 32 /dev/urandom | base64)"

# --- contraseñas de administrador (cada servidor en su base de datos) ---
echo "== fijando la contraseña del editor en los dos servidores =="
printf '%s' "$PASSWORD" | JASO_PANEL_SECRET="$SECRETO" JASO_PANEL_DATA_DIR="$TRABAJO/ts" \
  "$FRONTEND_RC/node_modules/.bin/tsx" "$FRONTEND_RC/apps/server/src/cli/set-password.ts" >/dev/null
JASO_PANEL_SECRET="$SECRETO" JASO_PANEL_DATA_DIR="$TRABAJO/go" JASO_PANEL_ADMIN_PASSWORD="$PASSWORD" \
  "$BIN" -gen-password

esperar() {
  local url="$1" nombre="$2"
  for _ in $(seq 1 80); do
    if curl -fsS "$url" >/dev/null 2>&1; then
      return 0
    fi
    sleep 0.25
  done
  echo "$nombre no respondió en $url" >&2
  return 1
}

# --- los tres procesos ---
echo "== levantando el jaso-rc de mentira en $PUERTO_MOCK =="
( cd "$FRONTEND_RC" && PORT="$PUERTO_MOCK" MOCK_TOKEN="token-de-prueba" \
    MOCK_READONLY_TOKEN="token-solo-lectura" exec ./node_modules/.bin/tsx tools/mock-jaso-rc/src/cli.ts ) \
  >"$TRABAJO/mock.log" 2>&1 &
PIDS+=($!)
esperar "http://127.0.0.1:$PUERTO_MOCK/health" "el mock"

echo "== levantando el servidor TypeScript en $PUERTO_TS =="
( cd "$FRONTEND_RC/apps/server" && JASO_PANEL_SECRET="$SECRETO" JASO_PANEL_DATA_DIR="$TRABAJO/ts" \
    JASO_PANEL_PORT="$PUERTO_TS" JASO_PANEL_HOST=127.0.0.1 \
    exec "$FRONTEND_RC/node_modules/.bin/tsx" src/main.ts ) >"$TRABAJO/ts.log" 2>&1 &
PIDS+=($!)
esperar "http://127.0.0.1:$PUERTO_TS/api/health" "el servidor TypeScript"

echo "== levantando el servidor Go en $PUERTO_GO =="
JASO_PANEL_SECRET="$SECRETO" JASO_PANEL_DATA_DIR="$TRABAJO/go" \
  JASO_PANEL_PORT="$PUERTO_GO" JASO_PANEL_HOST=127.0.0.1 "$BIN" >"$TRABAJO/go.log" 2>&1 &
PIDS+=($!)
esperar "http://127.0.0.1:$PUERTO_GO/api/health" "el servidor Go"

echo "== comparando =="
node "$RAIZ/tools/paridad.mjs" \
  "http://127.0.0.1:$PUERTO_TS" "http://127.0.0.1:$PUERTO_GO" "http://127.0.0.1:$PUERTO_MOCK"
