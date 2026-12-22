# Third-party data

Data that ships inside Platypus, besides the libraries in `go.mod` and
the `package.json` files.

| Data | Where | Source and licence |
|---|---|---|
| Coordinates of the places on the host map | `internal/geoplace/places.tsv.gz` | [GeoNames](https://www.geonames.org/), [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/), downloaded 2026-12-22. Changed: only the places the ip2region databases name, rounded to a hundredth of a degree. |
| Land on the host map | `desktop/frontend/src/components/hostmap/land.json` | [Natural Earth](https://www.naturalearthdata.com/), 1:50m land, public domain. Changed: a mask of a quarter-degree grid. |
| Locations of IP addresses | `ip2region_v4.xdb`, `ip2region_v6.xdb`: downloaded, or in a full build | [ip2region](https://github.com/lionsoul2014/ip2region), Apache-2.0 or MIT |

`task data:places` rebuilds the first two.
