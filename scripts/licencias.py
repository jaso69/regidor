#!/usr/bin/env python3
"""Los avisos de licencia de las bibliotecas que van dentro de Regidor (los pide su licencia).

  licencias.py CARPETA_JASO_RC CARPETA_JASO_PANEL CARPETA_FRONTEND
  licencias.py CARPETA_FRONTEND     las de la aplicación de Android, que solo lleva la interfaz

Las de Go, las que se compilan de verdad; las de la interfaz, las dependencias de apps/web y las suyas.
Falla si alguna no trae su licencia: mejor aquí que en el paquete publicado.
"""
import json, os, pathlib, re, subprocess, sys

*go, front = map(pathlib.Path, sys.argv[1:])
textos, lista, faltan = {}, set(), []


def anadir(nombre, carpeta):
    if nombre in lista:
        return
    lista.add(nombre)
    hay = [f for f in sorted(carpeta.iterdir())
           if f.is_file() and f.name.upper().startswith(("LICENSE", "LICENCE", "COPYING", "NOTICE", "COPYRIGHT", "PATENTS"))]
    if not hay:
        faltan.append(nombre)
    for f in hay:
        textos.setdefault(f.read_text(errors="replace").strip(), []).append(nombre)


entorno = {**os.environ, "CGO_ENABLED": "0", "GOOS": "linux", "GOARCH": "amd64"}
for repo, orden in zip(go, ("./cmd/jaso-rc", "./cmd/jaso-panel")):
    salida = subprocess.check_output(["go", "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}\t{{.Dir}}{{end}}{{end}}", orden],
                                     cwd=repo, env=entorno, text=True)
    for linea in sorted(set(salida.split("\n")) - {""}):
        nombre, carpeta = linea.split("\t")
        if not nombre.startswith("regidor-idioma "):  # es nuestra: idioma/
            anadir(nombre, pathlib.Path(carpeta))
licencias = pathlib.Path(__file__).parent.parent / "empaquetado/licencias"
# htmx va copiado dentro de jaso-rc: su licencia se guarda aquí, con la versión en el nombre.
if go:
    htmx = re.search(r'version:"([0-9.]+)"', (go[0] / "internal/web/assets/htmx.min.js").read_text())[1]
    lista.add(f"htmx.org {htmx}")
    textos.setdefault((licencias / f"htmx.org-{htmx}.txt").read_text().strip(), []).append(f"htmx.org {htmx}")
# Las dos fuentes de donde sale la de los iconos de los mandos (frontend-rc/iconos).
for fuente, fichero in (("Noto Emoji", "NotoEmoji-OFL.txt"), ("Emoji Icon Font", "emoji-icon-font-MIT.txt")):
    lista.add(f"{fuente} (iconos)")
    textos.setdefault((licencias / fichero).read_text().strip(), []).append(fuente)
if go:
    goroot = subprocess.check_output(["go", "env", "GOROOT"], text=True).strip()
    version = subprocess.check_output(["go", "env", "GOVERSION"], text=True).split()[0]
    for c in (goroot, "/usr/share/licenses/golang", "/usr/share/doc/golang"):
        if pathlib.Path(c, "LICENSE").is_file():
            anadir(f"Go {version}", pathlib.Path(c))
            break
    else:
        faltan.append("Go")


def npm(nombre, desde):
    """Como Node: la carpeta node_modules más cercana hacia arriba."""
    for c in (desde, *desde.parents):
        d = c / "node_modules" / nombre
        if d.is_dir():
            break
    else:
        sys.exit(f"Falta {nombre}: npm ci en {front}")
    d = d.resolve()
    p = json.loads((d / "package.json").read_text())
    clave = f"{nombre} {p['version']}"
    if clave in lista:
        return
    if not nombre.startswith("@jaso-panel/"):
        anadir(clave, d)
    for n in sorted(p.get("dependencies", {})):
        npm(n, d)


web = front / "apps/web"
for n in sorted(json.loads((web / "package.json").read_text())["dependencies"]):
    npm(n, web)

if faltan:
    sys.exit("Sin fichero de licencia: " + ", ".join(faltan))
print("Bibliotecas que van dentro de Regidor:\n" + "\n".join(sorted(lista)))
for texto, usan in textos.items():
    print("\n" + "=" * 80 + "\n" + ", ".join(usan) + "\n" + "-" * 80 + "\n" + texto)
