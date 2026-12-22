#!/usr/bin/env bash
# fetch-ip2region.sh — download the ip2region v4 (and optionally v6)
# xdb files into internal/ipinfo/data/. The Go binary stopped
# embedding these in #qNP05 to keep platypus-server slim; this script
# is what `task data` runs to pull them down for local dev / CI / the
# release pipeline.
#
# Usage:
#   scripts/fetch-ip2region.sh           # fetch v4 only (default)
#   scripts/fetch-ip2region.sh --v6      # also fetch the v6 dataset
#   scripts/fetch-ip2region.sh --force   # re-fetch even if the files are right
#
# The upstream is https://github.com/lionsoul2014/ip2region — they ship
# the xdb files directly in the master branch. We pin the commit and
# check the files' SHA-256, so an upstream rebuild with another layout
# cannot break geo lookups unseen. The Dockerfile, `task data` and the
# release pipeline all fetch through this script. To refresh the dataset,
# set UPSTREAM_REF to a newer commit and both checksums to its files',
# run `go test ./internal/ipinfo`, which looks real addresses up, and
# rebuild the coordinates of the places it names: `task data:places`.

set -euo pipefail

UPSTREAM_REF="cbedc5162f6f6731ce94ce9b11af3205f5ccbe0d" # 2026-12-17
V4_URL="https://github.com/lionsoul2014/ip2region/raw/${UPSTREAM_REF}/data/ip2region_v4.xdb"
V4_SHA256="b2a4513fb7f0a2fb4c7e17f47cb6628f5c7bf9a701678ebd49d09636ec861996"
V6_URL="https://github.com/lionsoul2014/ip2region/raw/${UPSTREAM_REF}/data/ip2region_v6.xdb"
V6_SHA256="ff19d609aed160428dc1070af2a9bcd1ddefbb2e74704086f6da701e4ef586f4"

want_v6=0
force=0
for arg in "$@"; do
  case "$arg" in
    --v6) want_v6=1 ;;
    --force) force=1 ;;
    -h|--help)
      sed -n '1,/^set -/p' "$0" | sed 's/^# \{0,1\}//'
      exit 0
      ;;
    *) echo "unknown arg: $arg" >&2; exit 2 ;;
  esac
done

repo_root=$(cd "$(dirname "$0")/.." && pwd)
data_dir="$repo_root/internal/ipinfo/data"
mkdir -p "$data_dir"

sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d' ' -f1
  else
    shasum -a 256 "$1" | cut -d' ' -f1
  fi
}

fetch() {
  local url="$1" out="$2" label="$3" want="$4" got
  if [ -s "$out" ] && [ "$force" = 0 ] && [ "$(sha256_of "$out")" = "$want" ]; then
    echo "$label: already present at $out (use --force to re-fetch)"
    return 0
  fi
  echo "$label: fetching $url"
  curl -fsSL --retry 3 --retry-delay 2 -o "$out.tmp" "$url"
  got=$(sha256_of "$out.tmp")
  if [ "$got" != "$want" ]; then
    rm -f "$out.tmp"
    echo "$label: checksum mismatch: got $got, want $want" >&2
    return 1
  fi
  mv "$out.tmp" "$out"
  echo "$label: wrote $(wc -c <"$out" | tr -d ' ') bytes to $out"
}

fetch "$V4_URL" "$data_dir/ip2region_v4.xdb" "v4" "$V4_SHA256"
if [ "$want_v6" = 1 ]; then
  fetch "$V6_URL" "$data_dir/ip2region_v6.xdb" "v6" "$V6_SHA256"
fi
