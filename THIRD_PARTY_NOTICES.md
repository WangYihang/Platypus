# Third-party notices

Artwork and data copied into this repository. The file of this name in a
release and in its images and packages also has the licence texts of the
libraries (`scripts/licenses`).

## Operating system icons

The paths in `desktop/frontend/src/lib/os.ts` are from
[Simple Icons](https://simpleicons.org), which is published under
[CC0 1.0](https://github.com/simple-icons/simple-icons/blob/develop/LICENSE.md):
version 16.41.0.

Simple Icons lists terms of their own for these; the paths are its
redrawings, unchanged here and coloured by the page:

| Icon | Terms | Source |
|---|---|---|
| Android | [CC BY 3.0](https://creativecommons.org/licenses/by/3.0/), by Google | <https://partnermarketinghub.withgoogle.com/brands/android/visual-identity/visual-identity/logo-lock-ups> |
| Debian | [LGPL-3.0-or-later](https://www.gnu.org/licenses/lgpl-3.0.html) (or CC BY-SA 3.0), Copyright (c) 1999 Software in the Public Interest, Inc. | <https://www.debian.org/logos> |
| Fedora | [Fedora brand guidelines](https://docs.fedoraproject.org/en-US/project/brand/) | the same page |
| Rocky Linux | [CC BY-SA 4.0](https://creativecommons.org/licenses/by-sa/4.0/), by the Rocky Enterprise Software Foundation | <https://github.com/rocky-linux/branding> |

The logos are trademarks of their owners. They only say which operating
system a host runs and imply no endorsement.

## Fonts

`internal/pdfbook/fonts` has WenQuanYi Micro Hei 0.2.0-beta, for the PDF of
a host report: Copyright 2008-2009 The WenQuanYi Project Board of Trustees,
Qianqian Fang and mozbug, based on the Droid fonts, Copyright 2006-2008 Google
Corporation and Steve Matteson, Ascender Corp., with punctuation from Ume-Font,
Copyright 2003-2004 Electronic Font Open Laboratory and 1990-2003 Wada
Laboratory, the University of Tokyo. Used under the
[Apache License 2.0](https://www.apache.org/licenses/LICENSE-2.0). Changed: see
[its README](internal/pdfbook/fonts/README.md).

The same directory has Noto Serif CJK SC 2.002, Copyright 2017-2023 Adobe, under
the [SIL Open Font License 1.1](internal/pdfbook/fonts/OFL.txt). Changed: see
the README.

## Maps and locations

| Data | Where | Source and licence |
|---|---|---|
| Coordinates of the places on the host map | `internal/geoplace/places.tsv.gz` | [GeoNames](https://www.geonames.org/), [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/), downloaded 2026-12-22. Changed: only the places the ip2region databases name, rounded to a hundredth of a degree. |
| Land on the host map | `desktop/frontend/src/components/hostmap/land.json` | [Natural Earth](https://www.naturalearthdata.com/), 1:50m land, public domain. Changed: a mask of a quarter-degree grid. |
| Locations of IP addresses | `ip2region_v4.xdb`, `ip2region_v6.xdb`: not here, but downloaded, or in a full build | [ip2region](https://github.com/lionsoul2014/ip2region), Apache-2.0 or MIT |

`task data:places` rebuilds the first two.

## Common passwords

`internal/user/common-passwords.txt.gz` has the passwords that nobody may choose. It is made from three lists of
[SecLists](https://github.com/danielmiessler/SecLists) 2026.2, [MIT](https://github.com/danielmiessler/SecLists/blob/2026.2/LICENSE),
copyright (c) 2018 Daniel Miessler: `100k-most-used-passwords-NCSC.txt`, `Pwdb_top-1000000.txt` and
`xato-net-10-million-passwords-1000000.txt`. Changed: in small letters, sorted, without the short ones. `task data:passwords` rebuilds it.
