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
