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

## Maps and locations

| Data | Where | Source and licence |
|---|---|---|
| Coordinates of the places on the host map | `internal/geoplace/places.tsv.gz` | [GeoNames](https://www.geonames.org/), [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/), downloaded 2026-12-22. Changed: only the places the ip2region databases name, rounded to a hundredth of a degree. |
| Land on the host map | `desktop/frontend/src/components/hostmap/land.json` | [Natural Earth](https://www.naturalearthdata.com/), 1:50m land, public domain. Changed: a mask of a quarter-degree grid. |
| Locations of IP addresses | `ip2region_v4.xdb`, `ip2region_v6.xdb`: not here, but downloaded, or in a full build | [ip2region](https://github.com/lionsoul2014/ip2region), Apache-2.0 or MIT |

`task data:places` rebuilds the first two.
