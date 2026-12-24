# Fonts of the PDF

`sans.ttf.gz` and `mono.ttf.gz` are the two faces of WenQuanYi Micro Hei
0.2.0-beta, from the Debian package `fonts-wqy-microhei` 0.2.0-beta-3.1. Its
licence is Apache-2.0 or GPL-3+ with font exception; here it is Apache-2.0. The
copyright is in [THIRD_PARTY_NOTICES.md](../../../THIRD_PARTY_NOTICES.md).

Changed: without hinting, layout tables and vertical metrics, which the PDF
does not use, and `mono` only with Latin letters, signs and lines, since both
have the same Chinese. Made with fontTools 4.69.1:

```python
import gzip
from fontTools import subset
from fontTools.ttLib import TTCollection

for i, name in enumerate(["sans", "mono"]):
    font = TTCollection("wqy-microhei.ttc").fonts[i]
    options = subset.Options(hinting=False, layout_features=[], name_IDs=["*"], notdef_outline=True, glyph_names=False)
    options.drop_tables += ["GSUB", "GPOS", "GDEF", "vhea", "vmtx", "kern", "BASE", "DSIG", "gasp"]
    subsetter = subset.Subsetter(options)
    subsetter.populate(unicodes=[c for c in font.getBestCmap() if name == "sans" or c < 0x500 or 0x2010 <= c < 0x2600])
    subsetter.subset(font)
    font.save(f"{name}.ttf")
    with open(f"{name}.ttf", "rb") as f, open(f"{name}.ttf.gz", "wb") as out:
        out.write(gzip.compress(f.read(), 9, mtime=0))
```

`serif.ttf.gz` is Noto Serif CJK SC Regular 2.002, from the Debian package
`fonts-noto-cjk` 1:20230817+repack1-3, under the [SIL Open Font License 1.1](OFL.txt).
Changed: only the characters of GB 2312 and Latin letters, without hinting and
layout tables, and with TrueType outlines, the only ones that the PDF library
reads. Other characters come from `sans`. Made with fontTools 4.69.1:

```python
import gzip
from fontTools import subset
from fontTools.pens.cu2quPen import Cu2QuPen
from fontTools.pens.ttGlyphPen import TTGlyphPen
from fontTools.ttLib import TTCollection, newTable

font = next(f for f in TTCollection("NotoSerifCJK-Regular.ttc").fonts if f["name"].getDebugName(1) == "Noto Serif CJK SC")
common = {ord(c) for row in range(0xA1, 0xF8) for c in bytes(b for i in range(0xA1, 0xFF) for b in (row, i)).decode("gb2312", "ignore")}
options = subset.Options(hinting=False, layout_features=[], name_IDs=["*"], notdef_outline=True, glyph_names=False)
options.drop_tables += ["GSUB", "GPOS", "GDEF", "vhea", "vmtx", "VORG", "BASE", "DSIG"]
subsetter = subset.Subsetter(options)
subsetter.populate(unicodes=common | set(range(0x20, 0x250)) | set(range(0x2010, 0x2040)))
subsetter.subset(font)

# The PDF library reads TrueType outlines only.
glyphs, order = font.getGlyphSet(), font.getGlyphOrder()
outlines = {}
for name in order:
    pen = TTGlyphPen(None)
    glyphs[name].draw(Cu2QuPen(pen, 1.0, reverse_direction=True))
    outlines[name] = pen.glyph()
font["loca"], font["glyf"] = newTable("loca"), newTable("glyf")
font["glyf"].glyphOrder, font["glyf"].glyphs = order, outlines
del font["CFF "]
font["maxp"].tableVersion, font["maxp"].maxZones = 0x10000, 1
for field in ["TwilightPoints", "Storage", "FunctionDefs", "InstructionDefs", "StackElements", "SizeOfInstructions", "ComponentElements"]:
    setattr(font["maxp"], "max" + field, 0)
font["post"].formatType, font.sfntVersion = 3.0, "\0\1\0\0"
font.save("serif.ttf")
with open("serif.ttf", "rb") as f, open("serif.ttf.gz", "wb") as out:
    out.write(gzip.compress(f.read(), 9, mtime=0))
```
