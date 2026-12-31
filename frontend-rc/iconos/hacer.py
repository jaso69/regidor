#!/usr/bin/env python3
"""Los iconos de los mandos: de iconos.json y dos fuentes libres hace una sola, con lo justo.

Cada dibujo va centrado en su cuadro y en un código privado: con el suyo, el navegador lo cambiaría por
su emoji de colores. Necesita fonttools y brotli; el resultado va en el repositorio.
"""
import json, os
from fontTools.fontBuilder import FontBuilder
from fontTools.misc.transform import Transform
from fontTools.pens.boundsPen import BoundsPen
from fontTools.pens.recordingPen import DecomposingRecordingPen
from fontTools.pens.transformPen import TransformPen
from fontTools.pens.ttGlyphPen import TTGlyphPen
from fontTools.ttLib import TTFont

os.chdir(os.path.dirname(os.path.abspath(__file__)))
SALIDA = "../apps/web/src/icons/"
fuentes = [TTFont(f) for f in ("NotoEmoji-Regular.ttf", "emoji-icon-font.ttf")]
temas, glifos, mapa, faltan = [], {".notdef": TTGlyphPen(None).glyph()}, {}, []
for tema, iconos in json.load(open("iconos.json", encoding="utf-8")):
    quedan = []
    for c in dict.fromkeys(iconos):
        f = next((f for f in fuentes if ord(c) in f.getBestCmap()), None)
        if f is None:
            faltan.append(c)
            continue
        conjunto = f.getGlyphSet()
        pluma = DecomposingRecordingPen(conjunto)
        conjunto[f.getBestCmap()[ord(c)]].draw(pluma)
        caja = BoundsPen(None)
        pluma.replay(caja)
        if caja.bounds is None:
            faltan.append(c)
            continue
        quedan.append(c)
        x0, y0, x1, y1 = caja.bounds
        e = 920 / max(x1 - x0, y1 - y0)
        dibujo = TTGlyphPen(None)
        pluma.replay(TransformPen(dibujo, Transform(e, 0, 0, e, 500 - e * (x0 + x1) / 2, 380 - e * (y0 + y1) / 2)))
        nombre = f"i{len(mapa)}"
        glifos[nombre] = dibujo.glyph()
        mapa[0xE000 + len(mapa)] = nombre
    temas.append([tema, quedan])
b = FontBuilder(1000, isTTF=True)
b.setupGlyphOrder(list(glifos))
b.setupCharacterMap(mapa)
b.setupGlyf(glifos)
b.setupHorizontalMetrics({n: (1000, getattr(g, "xMin", 0)) for n, g in glifos.items()})
b.setupHorizontalHeader(ascent=880, descent=-120)
b.setupNameTable({"familyName": "Regidor Iconos", "styleName": "Regular",
                  "copyright": "Noto Emoji, Copyright 2013 Google Inc. (OFL 1.1). Emoji Icon Font, Copyright 2014 John Slegers (MIT).",
                  "licenseDescription": "SIL Open Font License 1.1"})
b.setupOS2(sTypoAscender=880, sTypoDescender=-120, usWinAscent=880, usWinDescent=120)
b.setupPost()
b.font.flavor = "woff2"
b.save(SALIDA + "iconos.woff2")
with open(SALIDA + "iconos.ts", "w", encoding="utf-8") as s:
    s.write("// Lo hace iconos/hacer.py: no se edita a mano.\n/** Por temas. El orden es el de la fuente: el primero es U+E000. */\n")
    s.write("export const ICON_THEMES: readonly (readonly [theme: string, icons: readonly string[]])[] = [\n")
    s.writelines(f"  {json.dumps(t, ensure_ascii=False)},\n" for t in temas)
    s.write("];\n")
print(len(mapa), "iconos,", os.path.getsize(SALIDA + "iconos.woff2") // 1024, "KB; sin dibujo:", faltan)
