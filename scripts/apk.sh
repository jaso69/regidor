#!/usr/bin/env bash
# dist/regidor-VERSIÓN.apk, la aplicación para las tablets con Android 7 o posterior. Va dentro del .deb y del .rpm:
# Regidor se la da a las tablets. Con --tienda hace también dist/play/regidor-VERSIÓN.aab, el de Google Play
# (docs/google-play.md).
#
# Hacen falta un JDK (17 o posterior), el SDK de Android (ANDROID_HOME) con build-tools y una plataforma, y npm: lleva
# dentro la demostración de frontend-rc/apps/web/demo.
#
# La firma: Android solo actualiza una aplicación con otra firmada con la misma clave. Si se pierde, hay que
# desinstalarla de cada tablet. Está fuera del repositorio, en ~/.config/regidor (o REGIDOR_FIRMA). La primera vez se crea.
set -euo pipefail
cd "$(dirname "$0")/.."
version=$(<VERSION)
sdk=${ANDROID_HOME:-$HOME/Android/Sdk}
bt=$(ls -d "$sdk"/build-tools/* | sort -V | tail -1)
api=36
jar=$sdk/platforms/android-$api/android.jar
[ -f "$jar" ] || { echo "Falta la plataforma android-$api en $sdk" >&2; exit 1; }
firma=${REGIDOR_FIRMA:-$HOME/.config/regidor}
if [ ! -f "$firma/apk.p12" ]; then
    (umask 077
    mkdir -p "$firma"
    head -c 24 /dev/urandom | base64 | tr -d '\n' > "$firma/apk.clave"
    keytool -genkeypair -keystore "$firma/apk.p12" -storetype PKCS12 -storepass:file "$firma/apk.clave" -alias regidor \
        -keyalg RSA -keysize 4096 -validity 20000 -dname "CN=Regidor" 2>/dev/null)
    echo "Clave nueva para firmar la aplicación en $firma: guarda una copia" >&2
fi
IFS=. read -r a b c <<< "$version"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
(cd frontend-rc && npm run --silent build -w @jaso-panel/shared && cd apps/web && npx tsc -b --noEmit &&
    npx vite build -c vite.demo.config.ts --outDir "$work/assets/demo" --emptyOutDir --logLevel warn)
scripts/licencias.py frontend-rc > "$work/assets/licencias-de-terceros.txt"
"$bt/aapt2" compile --dir app-android/res -o "$work/res.zip"
enlazar() {
    "$bt/aapt2" link -I "$jar" --manifest app-android/AndroidManifest.xml -A "$work/assets" --min-sdk-version 24 \
        --target-sdk-version $api --version-code $((a * 10000 + b * 100 + c)) --version-name "$version" "$@" "$work/res.zip"
}
enlazar --java "$work/gen" -o "$work/base.apk"
mkdir "$work/clases"
find app-android/src "$work/gen" -name '*.java' -print0 |
    xargs -0 javac --release 11 -Xlint:-options -cp "$jar" -d "$work/clases"
find "$work/clases" -name '*.class' -print0 | xargs -0 "$bt/d8" --release --min-api 24 --lib "$jar" --output "$work"
(cd "$work" && python3 -Ic 'import zipfile; zipfile.ZipFile("base.apk", "a", zipfile.ZIP_DEFLATED).write("classes.dex")')
"$bt/zipalign" 4 "$work/base.apk" "$work/listo.apk"
mkdir -p dist
"$bt/apksigner" sign --ks "$firma/apk.p12" --ks-pass "file:$firma/apk.clave" --v4-signing-enabled false --out "dist/regidor-$version.apk" "$work/listo.apk"
echo "dist/regidor-$version.apk: $(du -h "dist/regidor-$version.apk" | cut -f1)"

[ "${1:-}" = --tienda ] || exit 0
# El mismo contenido, en el formato de Google Play.
bundletool=${BUNDLETOOL:-$HOME/.cache/regidor/bundletool-1.18.3.jar}
if [ ! -f "$bundletool" ]; then
    mkdir -p "$(dirname "$bundletool")"
    curl -sfL -o "$work/bundletool.jar" https://github.com/google/bundletool/releases/download/1.18.3/bundletool-all-1.18.3.jar
    echo "a099cfa1543f55593bc2ed16a70a7c67fe54b1747bb7301f37fdfd6d91028e29  $work/bundletool.jar" | sha256sum -c --quiet
    mv "$work/bundletool.jar" "$bundletool"
fi
enlazar --proto-format -o "$work/proto.apk"
python3 -I - "$work" <<'E'
import sys, zipfile
work = sys.argv[1]
with zipfile.ZipFile(f"{work}/proto.apk") as apk, zipfile.ZipFile(f"{work}/base.zip", "w", zipfile.ZIP_DEFLATED) as base:
    for name in apk.namelist():
        base.writestr("manifest/" + name if name == "AndroidManifest.xml" else name, apk.read(name))
    base.write(f"{work}/classes.dex", "dex/classes.dex")
E
aab=dist/play/regidor-$version.aab
mkdir -p dist/play
java -jar "$bundletool" build-bundle --modules="$work/base.zip" --output="$aab" --overwrite
jarsigner -keystore "$firma/apk.p12" -storepass:file "$firma/apk.clave" -sigalg SHA256withRSA -digestalg SHA-256 "$aab" regidor >/dev/null
java -jar "$bundletool" validate --bundle="$aab" >/dev/null
echo "$aab: $(du -h "$aab" | cut -f1)"
