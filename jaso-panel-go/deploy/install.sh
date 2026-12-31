#!/usr/bin/env bash
#
# Instalador del aparato (fase 7). Deja jaso-panel funcionando como servicio systemd,
# con su usuario de sistema, su estado en /var/lib/jaso-panel y su configuración —con el
# secreto ya generado— en /etc/jaso-panel/env.
#
# Es IDEMPOTENTE: volver a ejecutarlo actualiza el binario y la unidad, y NO toca el
# secreto ni los datos. Ese es el camino de actualización del aparato.
#
# Uso:
#   sudo deploy/install.sh                      # instala y arranca
#   sudo deploy/install.sh --password 'secreta' # además fija la contraseña del editor
#   sudo deploy/install.sh --uninstall          # quita servicio y binario (conserva datos)
#   sudo deploy/install.sh --uninstall --purge  # y además borra configuración y datos
#
# Variables de entorno:
#   JASO_PANEL_ADMIN_PASSWORD   contraseña del editor (equivale a --password)
#   PREFIJO                     raíz alternativa para empaquetar o probar sin root
#                               (p. ej. PREFIJO=/tmp/prueba deploy/install.sh)
#   JASO_PANEL_PUERTO           puerto de escucha (por defecto 8090)
#   JASO_PANEL_ESCUCHA          dirección de escucha (por defecto 0.0.0.0: la red local)
#
set -euo pipefail

RAIZ="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PREFIJO="${PREFIJO:-}"

SERVICIO="jaso-panel"
USUARIO="jaso-panel"
BIN_DIR="$PREFIJO/usr/local/bin"
UNIDAD_DIR="$PREFIJO/etc/systemd/system"
CONF_DIR="$PREFIJO/etc/jaso-panel"
DOC_DIR="$PREFIJO/usr/local/share/doc/$SERVICIO"
DATOS_DIR="$PREFIJO/var/lib/$SERVICIO"

BIN="$BIN_DIR/$SERVICIO"
ENV_FILE="$CONF_DIR/env"
UNIDAD="$UNIDAD_DIR/$SERVICIO.service"

PUERTO="${JASO_PANEL_PUERTO:-8090}"
ESCUCHA="${JASO_PANEL_ESCUCHA:-0.0.0.0}"

PASSWORD="${JASO_PANEL_ADMIN_PASSWORD:-}"
DESINSTALAR=0
PURGAR=0
NO_ARRANCAR=0

while [ $# -gt 0 ]; do
  case "$1" in
    --password) PASSWORD="${2:-}"; shift 2 ;;
    --password=*) PASSWORD="${1#*=}"; shift ;;
    --uninstall) DESINSTALAR=1; shift ;;
    --purge) PURGAR=1; shift ;;
    --no-start) NO_ARRANCAR=1; shift ;;
    -h|--help) sed -n '2,25p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "opción desconocida: $1" >&2; exit 2 ;;
  esac
done

# En modo empaquetado (PREFIJO) no hace falta ser root ni tocar el sistema: solo se
# colocan los ficheros en su sitio, que es lo que necesita un .rpm o una imagen.
EMPAQUETADO=0
[ -n "$PREFIJO" ] && EMPAQUETADO=1

log() { printf '== %s\n' "$*"; }

if [ "$EMPAQUETADO" -eq 0 ] && [ "$(id -u)" -ne 0 ]; then
  echo "Hace falta root (o PREFIJO=... para empaquetar sin instalarlo)." >&2
  exit 1
fi

# --- desinstalación ---
if [ "$DESINSTALAR" -eq 1 ]; then
  log "parando y quitando el servicio"
  if [ "$EMPAQUETADO" -eq 0 ]; then
    systemctl disable --now "$SERVICIO" 2>/dev/null || true
  fi
  rm -f "$UNIDAD" "$BIN"
  rm -rf "$DOC_DIR"
  if [ "$EMPAQUETADO" -eq 0 ]; then
    systemctl daemon-reload 2>/dev/null || true
  fi

  if [ "$PURGAR" -eq 1 ]; then
    log "borrando configuración y datos (--purge)"
    rm -rf "$CONF_DIR" "$DATOS_DIR"
    if [ "$EMPAQUETADO" -eq 0 ]; then
      userdel "$USUARIO" 2>/dev/null || true
    fi
  else
    log "se conservan $CONF_DIR (con el secreto) y $DATOS_DIR"
  fi
  log "desinstalado"
  exit 0
fi

# --- binario ---
if [ ! -x "$RAIZ/bin/$SERVICIO" ]; then
  log "compilando el binario"
  ( cd "$RAIZ" && go build -ldflags "-X jaso-panel/internal/server.Version=$(date +%Y.%m.%d)" \
      -o "$RAIZ/bin/$SERVICIO" ./cmd/jaso-panel )
fi

log "instalando el binario en $BIN"
install -d -m 0755 "$BIN_DIR"
install -m 0755 "$RAIZ/bin/$SERVICIO" "$BIN"

# --- usuario de sistema ---
if [ "$EMPAQUETADO" -eq 0 ] && ! id "$USUARIO" >/dev/null 2>&1; then
  log "creando el usuario de sistema $USUARIO"
  useradd --system --no-create-home --home-dir "$DATOS_DIR" \
    --shell /usr/sbin/nologin --comment "jaso-panel (paneles AV)" "$USUARIO"
fi

# --- configuración ---
install -d -m 0700 "$CONF_DIR"

if [ ! -f "$ENV_FILE" ]; then
  log "generando la configuración y el secreto en $ENV_FILE"
  SECRETO="$("$BIN" -gen-secret 2>/dev/null)"
  cat >"$ENV_FILE" <<EOF
# Configuración de jaso-panel. Este fichero es de root y 0600: contiene el secreto.
#
# El SECRETO cifra los tokens de jaso-rc en reposo. NO lo cambies una vez el aparato
# esté en marcha: los tokens ya guardados dejarían de descifrarse y habría que volver a
# introducirlos desde el editor.

JASO_PANEL_HOST=$ESCUCHA
JASO_PANEL_PORT=$PUERTO
JASO_PANEL_DATA_DIR=$DATOS_DIR
JASO_PANEL_SECRET=$SECRETO
JASO_PANEL_LOG_LEVEL=info

# Sirve solo el runtime de las tablets, sin editor ni rutas de administración. Es lo que
# se entrega en casa del cliente, DESPUÉS de haberlo provisionado con el editor abierto.
#JASO_PANEL_EDITOR=false

# Márcalo cuando haya TLS delante (el propio binario o un proxy): sin HTTPS, la cookie
# de sesión del editor viaja en claro por la red local.
#JASO_PANEL_SECURE_COOKIES=true
EOF
  chmod 0600 "$ENV_FILE"
else
  log "$ENV_FILE ya existe: se respeta (tu secreto y tus ajustes no se tocan)"
fi

# --- documentación ---
install -d -m 0755 "$DOC_DIR"
install -m 0644 "$RAIZ/README.md" "$DOC_DIR/README.md"

# --- unidad systemd ---
log "instalando la unidad en $UNIDAD"
install -d -m 0755 "$UNIDAD_DIR"
install -m 0644 "$RAIZ/deploy/$SERVICIO.service" "$UNIDAD"

if [ "$EMPAQUETADO" -eq 1 ]; then
  log "modo empaquetado (PREFIJO=$PREFIJO): no se toca systemd ni se arranca nada"
  log "listo"
  exit 0
fi

# --- estado (lo crea systemd, pero adelantarlo evita sorpresas en systemd viejo) ---
install -d -m 0750 -o "$USUARIO" -g "$USUARIO" "$PREFIJO/var/lib/$SERVICIO" 2>/dev/null \
  || install -d -m 0750 "$PREFIJO/var/lib/$SERVICIO"

log "recargando systemd"
systemctl daemon-reload
systemctl enable "$SERVICIO" >/dev/null

if [ "$NO_ARRANCAR" -eq 0 ]; then
  log "arrancando $SERVICIO"
  systemctl restart "$SERVICIO"
fi

# --- contraseña del editor ---
if [ -n "$PASSWORD" ]; then
  log "fijando la contraseña del editor"
  # Se ejecuta como el usuario del servicio para que la base de datos y sus ficheros
  # nazcan con el dueño correcto. La contraseña va por la entrada estándar: no aparece
  # ni en la lista de procesos ni en el historial.
  set -a
  # shellcheck disable=SC1090
  . "$ENV_FILE"
  set +a
  printf '%s' "$PASSWORD" | runuser -u "$USUARIO" -- env \
    JASO_PANEL_SECRET="$JASO_PANEL_SECRET" JASO_PANEL_DATA_DIR="$DATOS_DIR" \
    "$BIN" -gen-password >/dev/null
fi

# --- comprobación ---
log "comprobando el servicio"
ESTADO="$(systemctl is-active "$SERVICIO" || true)"
if [ "$ESTADO" != "active" ]; then
  echo "El servicio no está activo ($ESTADO). Mira: journalctl -u $SERVICIO -n 40" >&2
  exit 1
fi

if command -v curl >/dev/null 2>&1; then
  for _ in $(seq 1 20); do
    if curl -fsS "http://127.0.0.1:$PUERTO/health" >/dev/null 2>&1; then
      break
    fi
    sleep 0.25
  done
  if ! curl -fsS "http://127.0.0.1:$PUERTO/health" >/dev/null 2>&1; then
    echo "El servicio está activo pero /health no responde en el puerto $PUERTO." >&2
    exit 1
  fi
fi

cat <<EOF

jaso-panel instalado y en marcha.

  Editor:  http://<ip-del-aparato>:$PUERTO/editor   (si el editor está encendido)
  Tablets: http://<ip-del-aparato>:$PUERTO/p
  Estado:  systemctl status $SERVICIO
  Logs:    journalctl -u $SERVICIO -f
  Ajustes: $ENV_FILE   (0600, de root; tras editarlo: systemctl restart $SERVICIO)

AVISO: ahora mismo se sirve por HTTP. Sin TLS, la cookie de sesión del editor viaja en
claro por la red local. Decide cómo terminar TLS (el propio binario, un proxy delante o
una red de confianza) y activa JASO_PANEL_SECURE_COOKIES cuando lo tengas.
EOF
