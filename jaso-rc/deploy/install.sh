#!/usr/bin/env bash
#
# Instala jaso-rc como servicio de systemd.
#
#   sudo ./deploy/install.sh 192.168.1.10,jaso-rc.local
#
# El argumento son los nombres e IPs por los que se accederá al servidor: van al
# certificado TLS. Si el certificado ya existe, se ignora.
#
# El script es idempotente y NO pisa nada que ya exista: se puede volver a lanzar
# para actualizar el binario y la unidad sin tocar la configuración ni los equipos
# dados de alta. Es, de hecho, la forma de actualizar.

set -euo pipefail

USER_NAME=jaso-rc
BIN=/usr/local/bin/jaso-rc
ETC=/etc/jaso-rc
STATE=/var/lib/jaso-rc
UNIT=/etc/systemd/system/jaso-rc.service
DOC=/usr/local/share/doc/jaso-rc

# El directorio del repositorio, se lance el script desde donde se lance.
REPO=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)

die() { echo "error: $*" >&2; exit 1; }
info() { echo "  $*"; }

[[ $EUID -eq 0 ]] || die "hay que ejecutarlo como root (sudo $0 ...)"

HOSTS=${1:-}

# --- 1. Binario -------------------------------------------------------------
# Se compila aquí para no depender de que haya un binario suelto por ahí.
echo "==> Compilando"
command -v go >/dev/null || die "hace falta Go para compilar (o copia tú el binario a $BIN)"
( cd "$REPO" && go build -o /tmp/jaso-rc.build ./cmd/jaso-rc ) || die "la compilación falló"

# --- 2. Usuario de sistema --------------------------------------------------
# Usuario fijo, no DynamicUser: la clave TLS es 0600 y tiene dueño. Con un UID
# distinto en cada arranque, dejaría de ser legible al siguiente reinicio.
echo "==> Usuario de sistema"
if id "$USER_NAME" &>/dev/null; then
  info "$USER_NAME ya existe"
else
  useradd --system --no-create-home --shell /usr/sbin/nologin "$USER_NAME"
  info "creado $USER_NAME"
fi

# El driver serie necesita el grupo del puerto. En Debian/Ubuntu y Fedora es
# 'dialout'; si no existe, se avisa en vez de fallar (puede no haber RS-232).
if getent group dialout >/dev/null; then
  usermod -aG dialout "$USER_NAME"
  info "$USER_NAME añadido al grupo dialout (puertos serie)"
else
  echo "  aviso: no existe el grupo 'dialout'; los equipos por RS-232 no funcionarán" >&2
fi

# --- 3. Directorios ---------------------------------------------------------
echo "==> Directorios"
# /etc: lo lee el servicio, lo escribe solo root.
install -d -o root -g "$USER_NAME" -m 0750 "$ETC"
# /var/lib lo crea systemd (StateDirectory), pero lo necesitamos ya para copiar
# la configuración inicial.
install -d -o "$USER_NAME" -g "$USER_NAME" -m 0750 "$STATE"
install -d -o root -g root -m 0755 "$DOC"

# --- 4. Instalación de ficheros --------------------------------------------
echo "==> Binario y unidad"
install -o root -g root -m 0755 /tmp/jaso-rc.build "$BIN"
rm -f /tmp/jaso-rc.build
info "$BIN"
install -o root -g root -m 0644 "$REPO/deploy/jaso-rc.service" "$UNIT"
info "$UNIT"
install -o root -g root -m 0644 "$REPO/README.md" "$DOC/README.md"

# copy_once instala un fichero solo si no existe: actualizar no debe pisar la
# configuración ni los equipos dados de alta.
copy_once() {
  local src=$1 dst=$2 owner=$3 mode=$4
  if [[ -e $dst ]]; then
    info "$dst ya existe, se conserva"
  else
    install -o "$owner" -g "$USER_NAME" -m "$mode" "$src" "$dst"
    info "$dst"
  fi
}

echo "==> Configuración de la máquina ($ETC)"
copy_once "$REPO/deploy/system.yaml.example" "$ETC/system.yaml" root 0640

# seed_once crea un fichero con el contenido dado solo si no existe.
seed_once() {
  local dst=$1 content=$2
  if [[ -e $dst ]]; then
    info "$dst ya existe, se conserva"
    return
  fi
  printf '%s' "$content" > "$dst"
  chown "$USER_NAME:$USER_NAME" "$dst"
  chmod 0640 "$dst"
  info "$dst"
}

echo "==> Configuración de la instalación ($STATE)"
# Equipos y pasarelas arrancan VACÍOS: los del repositorio son de demostración
# (equipo-demo, test, epson...) y no tienen nada que hacer en una instalación real.
# Se dan de alta desde la UI.
seed_once "$STATE/devices.yaml" \
  '# Equipos a controlar. Gestionado por jaso-rc (UI de administración).
devices: []
'
seed_once "$STATE/gateways.yaml" \
  '# Pasarelas compartidas (p. ej. TCP<->DALI). Gestionado por jaso-rc.
gateways: []
'
seed_once "$STATE/macros.yaml" \
  '# Macros: secuencias de comandos sobre varios equipos. Gestionado por jaso-rc.
macros: []
'
# El catálogo sí se copia: es la base de datos de productos (marcas y modelos), no
# la instalación. Sirve para el alta guiada desde el primer día.
copy_once "$REPO/configs/catalog.yaml" "$STATE/catalog.yaml" "$USER_NAME" 0640

# --- 5. Certificado TLS -----------------------------------------------------
echo "==> Certificado TLS"
if [[ -e $ETC/tls-cert.pem ]]; then
  info "ya existe, se conserva (bórralo a mano para regenerarlo)"
elif [[ -z $HOSTS ]]; then
  echo "  aviso: sin certificado. Genéralo con:" >&2
  echo "    sudo $BIN -gen-cert 'IP,nombre' -cert-out $ETC/tls-cert.pem -key-out $ETC/tls-key.pem" >&2
  echo "    sudo chown $USER_NAME $ETC/tls-key.pem" >&2
else
  "$BIN" -gen-cert "$HOSTS" -cert-out "$ETC/tls-cert.pem" -key-out "$ETC/tls-key.pem"
  # La clave la lee el servicio, no root: 0600 y suya.
  chown "$USER_NAME:$USER_NAME" "$ETC/tls-key.pem"
  chmod 0600 "$ETC/tls-key.pem"
  chmod 0644 "$ETC/tls-cert.pem"
fi

# --- 6. Reloj ---------------------------------------------------------------
# El certificado tiene NotBefore y las sesiones caducan por reloj: una máquina con
# la hora mal rechazaría su propio certificado.
if ! timedatectl show -p NTPSynchronized --value 2>/dev/null | grep -q yes; then
  echo "  aviso: el reloj no está sincronizado. Activa systemd-timesyncd o chrony," >&2
  echo "         o el certificado TLS podría parecer emitido en el futuro." >&2
fi

# --- 7. systemd -------------------------------------------------------------
echo "==> systemd"
systemctl daemon-reload
info "unidad recargada"

cat <<EOF

Instalado. Antes de arrancar, deja la seguridad configurada:

  1. Contraseña de la UI:
       sudo $BIN -gen-password
     Pega el hash en $ETC/system.yaml (system.ui.password_hash).

  2. Un token por cada panel:
       sudo $BIN -gen-token "panel-sala-1"
     Pega el bloque en $ETC/system.yaml (system.api.tokens).

  3. Restringe las redes que pueden llegar, en $ETC/system.yaml:
       system.http.allow_cidrs: ["192.168.1.0/24"]

Y arranca:

  sudo systemctl enable --now jaso-rc
  systemctl status jaso-rc
  journalctl -u jaso-rc -f

Si arrancas sin hacer 1-3, el servicio avisa en el log: la API rechazará todo
(sin tokens) y la UI no pedirá contraseña.
EOF
