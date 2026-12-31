#!/usr/bin/env bash
#
# Desinstala el servicio jaso-rc.
#
#   sudo ./deploy/uninstall.sh              # quita servicio y binario
#   sudo ./deploy/uninstall.sh --purge      # además borra config, equipos y clave TLS
#
# Sin --purge no se toca nada de /etc/jaso-rc ni /var/lib/jaso-rc: los equipos dados
# de alta y el certificado sobreviven a una reinstalación.

set -euo pipefail

USER_NAME=jaso-rc
BIN=/usr/local/bin/jaso-rc
ETC=/etc/jaso-rc
STATE=/var/lib/jaso-rc
UNIT=/etc/systemd/system/jaso-rc.service
DOC=/usr/local/share/doc/jaso-rc

die() { echo "error: $*" >&2; exit 1; }
info() { echo "  $*"; }

[[ $EUID -eq 0 ]] || die "hay que ejecutarlo como root (sudo $0 ...)"

PURGE=no
[[ ${1:-} == --purge ]] && PURGE=yes

echo "==> Parando el servicio"
systemctl disable --now jaso-rc 2>/dev/null || info "no estaba activo"

echo "==> Quitando binario y unidad"
rm -f "$UNIT" "$BIN"
rm -rf "$DOC"
systemctl daemon-reload

if [[ $PURGE == yes ]]; then
  echo "==> --purge: borrando configuración, equipos y clave TLS"
  # Confirmación explícita: esto se lleva por delante la instalación entera, y la
  # clave TLS obliga a re-aceptar el certificado en todos los paneles.
  read -r -p "  Se borrarán $ETC y $STATE. ¿Seguro? [escribe 'si'] " ok
  [[ $ok == si ]] || die "cancelado"
  rm -rf "$ETC" "$STATE"
  userdel "$USER_NAME" 2>/dev/null || true
  info "borrado todo"
else
  echo "==> Se conservan (usa --purge para borrarlos):"
  info "$ETC   (system.yaml, certificado y clave TLS)"
  info "$STATE (equipos, pasarelas, catálogo)"
  info "usuario del sistema: $USER_NAME"
fi
