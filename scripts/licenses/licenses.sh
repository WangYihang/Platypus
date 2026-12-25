#!/usr/bin/env bash
# licenses.sh — THIRD_PARTY_NOTICES.md as it is shipped: the file of the
# repository, then the licence texts of the Go, npm and Rust libraries inside
# the programs. One tool for each language finds them; both are installed into
# build/tools at the version named here.
#
#   scripts/licenses/licenses.sh build/release/THIRD_PARTY_NOTICES.md
set -euo pipefail

cd "$(dirname "$0")/../.."
out="$PWD/${1:?usage: $0 OUTPUT}"
here="$PWD/scripts/licenses"
tools="$PWD/build/tools"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

GOBIN="$tools/bin" go install github.com/google/go-licenses/v2@v2.0.1
cargo install --quiet --locked --root "$tools" --features cli cargo-about@0.9.3

# go_libraries DIR PACKAGE...: a line for each library, "file|name|version|address".
go_libraries() (
  cd "$1"
  shift
  "$tools/bin/go-licenses" report "$@" --ignore github.com/WangYihang/Platypus \
    --template "$here/go.tpl" 2>"$tmp/go.log" || { cat "$tmp/go.log" >&2; exit 1; }
)

echo "licenses: Go"
for os in linux darwin windows; do
  GOOS=$os CGO_ENABLED=0 go_libraries . ./cmd/platypus-server ./cmd/platypus-cli ./cmd/platypus-agent
  # The tags `wails build` sets. The libraries of Linux and macOS need cgo.
  GOOS=$os CGO_ENABLED=1 GOFLAGS=-tags=desktop,production go_libraries desktop .
done >"$tmp/go"
for os in freebsd openbsd netbsd android; do
  GOOS=$os GOARCH=arm64 CGO_ENABLED=0 go_libraries . ./cmd/platypus-agent
done >>"$tmp/go"

echo "licenses: npm"
(cd desktop/frontend && node --input-type=module - "$tmp/web" <<'JS'
import { build } from "vite";
const outDir = process.argv[2];
await build({ mode: "web", logLevel: "error", build: { outDir, license: { fileName: "licenses.md" } } });
JS
)

echo "licenses: Rust"
# Every plugin is a crate of its own; together they are listed once.
mkdir "$tmp/rust"
git archive HEAD plugins desktop/rdp-client | tar -x -C "$tmp/rust"
rdp="$tmp/rust/desktop/rdp-client/Cargo.toml"
"$tools/bin/cargo-about" generate --fail -m "$rdp" -c "$here/rust.toml" -o "$tmp/rdp.md" "$here/rust.hbs"
printf '[workspace]\nmembers = ["plugins/system/*"]\nresolver = "2"\n' >"$tmp/rust/Cargo.toml"
(cd "$tmp/rust" && "$tools/bin/cargo-about" generate --workspace --fail -c "$here/rust.toml" -o "$tmp/rust.md" "$here/rust.hbs")

mkdir -p "$(dirname "$out")"
{
  cat THIRD_PARTY_NOTICES.md
  printf '\n# Go libraries\n\n## The Go standard library\n\n'
  cat "$(go env GOROOT)/LICENSE"
  sort -t'|' -k1,1 -u "$tmp/go" | sort -t'|' -k2,2 | while IFS='|' read -r file name version address; do
    printf '\n## %s %s\n\n' "$name" "$version"
    if [ ! -f "$file" ]; then
      echo "note: $name has no licence file" >&2
      echo "No licence file; what its author says: https://$name"
      continue
    fi
    printf 'Source: %s\n\n' "$address"
    cat "$file"
    find "$(dirname "$file")" -maxdepth 1 -iname 'NOTICE*' -exec cat {} +
  done
  printf '\n# Libraries of the web interface\n'
  sed 1,3d "$tmp/web/licenses.md"
  # Styles only, which vite does not list.
  for name in tailwindcss tw-animate-css; do
    printf '\n## %s\n\n' "$name"
    cat "desktop/frontend/node_modules/$name/LICENSE"
  done
  printf '\n# Rust libraries of the system plugins\n'
  cat "$tmp/rust.md"
  printf '\n# Rust libraries of the RDP client in the web interface\n'
  cat "$tmp/rdp.md"
} >"$out"
echo "licenses: $(grep -c '^## ' "$out") parts in ${out#"$PWD"/}"
