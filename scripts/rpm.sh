#!/usr/bin/env bash
# dist/regidor-VERSIÓN-1.x86_64.rpm. Para Fedora. Lleva lo mismo que el .deb, que se hace antes:
#
#   scripts/deb.sh && scripts/rpm.sh
#   sudo dnf install ./dist/regidor-VERSIÓN-1.x86_64.rpm
#
# Hacen falta rpmbuild y dpkg-deb.
set -euo pipefail
cd "$(dirname "$0")/.."
version=$(<VERSION)
deb=$PWD/dist/regidor_${version}_amd64.deb
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
dpkg-deb -x "$deb" "$work/raiz"
install -Dm644 LICENSE "$work/raiz/usr/share/licenses/regidor/LICENSE"
sed -i 's|/usr/share/common-licenses/GPL-3|/usr/share/licenses/regidor/LICENSE|' "$work/raiz/usr/share/doc/regidor/copyright"
cat > "$work/regidor.spec" <<EOF
%global debug_package %{nil}
%global __os_install_post %{nil}
%global _build_id_links none
Name: regidor
Version: $version
Release: 1
Summary: Room control from a tablet
Summary(es): Control de sala desde una tablet
License: GPL-3.0-or-later
URL: https://github.com/jaso69/regidor
Requires: systemd, python3, python3-gobject, gobject-introspection, gtk4 >= 4.12, webkitgtk6.0, polkit

%description
Regidor controls the projectors, displays, sound and lights of a room from a panel
drawn to suit it, which opens in the browser of a tablet.
It is installed turned off: it turns on when you open it for the first time.

%description -l es
Regidor maneja los proyectores, las pantallas, el sonido y las luces de una sala
desde un mando que se dibuja a medida y se abre en el navegador de una tablet.
Se instala apagado: se enciende al abrirlo por primera vez.

%install
cp -a $work/raiz/. %{buildroot}/

%post
if [ -d /run/systemd/system ]; then
    systemctl daemon-reload || :
    systemctl try-restart regidor-preparar.service regidor-control.service regidor-panel.service || :
    ! systemctl -q is-active regidor.target || systemctl restart regidor-despierto.service || :
fi

%preun
if [ \$1 -eq 0 ] && [ -d /run/systemd/system ]; then
    systemctl disable regidor.target || :
    systemctl stop regidor.target regidor-despierto.service regidor-control.service regidor-panel.service regidor-preparar.service || :
    /usr/libexec/regidor/ayudante retirar || :
fi

%files
/usr/bin/regidor
/usr/lib/systemd/system/regidor*
/usr/lib/sysusers.d/regidor.conf
/usr/libexec/regidor
/usr/share/applications/io.github.jaso69.regidor.desktop
/usr/share/icons/hicolor/scalable/apps/io.github.jaso69.regidor.svg
/usr/share/metainfo/io.github.jaso69.regidor.metainfo.xml
/usr/share/polkit-1/actions/io.github.jaso69.regidor.policy
/usr/share/regidor
%doc /usr/share/doc/regidor
%license /usr/share/licenses/regidor
EOF
rpmbuild -bb --quiet --define "_topdir $work/rpm" --define "_rpmdir $work/sale" "$work/regidor.spec"
mkdir -p dist
cp "$work"/sale/x86_64/*.rpm dist/
ls dist/*.rpm
