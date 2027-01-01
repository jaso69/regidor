#!/usr/bin/env bash
# dist/regidor_VERSIÓN_amd64.deb. Para Ubuntu 24.04 y posteriores.
#
#   scripts/deb.sh
#   sudo apt install ./dist/regidor_VERSIÓN_amd64.deb
#
# Antes, una vez: (cd frontend-rc && npm ci)
# Los programas de Go van sin bibliotecas del sistema: no hace falta un contenedor.
# Hacen falta go, npm, dpkg-deb y lo de scripts/apk.sh. La interfaz va dentro de jaso-panel, y aquí se comprueba que es la
# que sale del código de frontend-rc: el código que se publica tiene que ser el del programa.
set -euo pipefail
cd "$(dirname "$0")/.."
rc=$PWD/jaso-rc panel=$PWD/jaso-panel-go front=$PWD/frontend-rc
version=$(<VERSION)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
root=$work/regidor
cp -r empaquetado/raiz "$root"
sed -i "s/@VERSION@/$version/" "$root/usr/bin/regidor"

(cd "$front" && npm run --silent build -w @jaso-panel/shared && cd apps/web && npx tsc -b --noEmit && npx vite build --outDir "$work/dist" --emptyOutDir --logLevel warn) &
interfaz=$!
export CGO_ENABLED=0 GOOS=linux GOARCH=amd64
go build -C "$rc" -trimpath -ldflags "-s -w" -o "$root/usr/libexec/regidor/jaso-rc" ./cmd/jaso-rc
go build -C "$panel" -trimpath -ldflags "-s -w -X jaso-panel/internal/server.Version=$version" \
    -o "$root/usr/libexec/regidor/jaso-panel" ./cmd/jaso-panel
wait $interfaz
diff -r "$work/dist" "$panel/internal/web/dist" >/dev/null ||
    { echo "La interfaz de jaso-panel-go no es la de frontend-rc: hay que regenerarla (README de jaso-panel-go)" >&2; exit 1; }

scripts/apk.sh
install -Dm644 "dist/regidor-$version.apk" "$root/usr/share/regidor/regidor.apk"

doc=$root/usr/share/doc/regidor
install -Dm644 "$rc/configs/catalog.yaml" "$root/usr/share/regidor/catalog.yaml"
install -Dm644 README.md "$doc/README.md"
scripts/licencias.py "$rc" "$panel" "$front" > "$doc/licencias-de-terceros.txt"
cat > "$doc/copyright" <<EOF
Format: https://www.debian.org/doc/packaging-manuals/copyright-format/1.0/
Upstream-Name: Regidor
Source: https://github.com/jaso69/regidor

Files: *
Copyright: 2026 jaso69
License: GPL-3.0+
 El texto completo está en /usr/share/common-licenses/GPL-3.
 Las bibliotecas incluidas, en licencias-de-terceros.txt.
EOF

mkdir "$root/DEBIAN"
cp empaquetado/{postinst,prerm,postrm} "$root/DEBIAN/"
cat > "$root/DEBIAN/control" <<EOF
Package: regidor
Version: $version
Architecture: amd64
Maintainer: jaso69 <47602096+jaso69@users.noreply.github.com>
Installed-Size: $(du -sk "$root/usr" | cut -f1)
Depends: systemd, python3, python3-gi, gir1.2-gtk-4.0 (>= 4.12), gir1.2-webkit-6.0, pkexec
Section: misc
Priority: optional
Homepage: https://github.com/jaso69/regidor
Description: room control from a tablet
 Regidor controls the projectors, displays, sound and lights of a room from a panel
 drawn to suit it, which opens in the browser of a tablet.
 It is installed turned off: it turns on when you open it for the first time.
 .
 Regidor maneja los proyectores, las pantallas, el sonido y las luces de una sala
 desde un mando que se dibuja a medida y se abre en el navegador de una tablet.
 Se instala apagado: se enciende al abrirlo por primera vez.
EOF
(cd "$root" && find usr -type f -print0 | sort -z | xargs -0 md5sum) > "$root/DEBIAN/md5sums"
chmod -R u=rwX,go=rX "$root"
chmod 755 "$root"/usr/bin/* "$root"/usr/libexec/regidor/* "$root"/DEBIAN/{postinst,prerm,postrm}
mkdir -p dist
out=dist/regidor_${version}_amd64.deb
dpkg-deb --root-owner-group --build "$root" "$out" >/dev/null
echo "$out: $(du -h "$out" | cut -f1)"
