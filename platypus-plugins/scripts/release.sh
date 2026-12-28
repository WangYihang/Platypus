#!/bin/sh
# After signing: puts the three files of a release into dist/<plugin>-v<version>,
# checks them, and prints the commands and the registry entry.
set -eu
cd "$(dirname "$0")/.."
plugin=${1:?usage: scripts/release.sh <plugin>}
cli=${PLATYPUS_CLI:-platypus-cli}
key=platypus-plugin.pub
stop() { echo "$*" >&2; exit 1; }
field() { sed -n "s/^ *$1: *//p" "$plugin/plugin.yaml" | head -n 1; }
sha() { if command -v sha256sum >/dev/null; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d ' ' -f 1; }

[ -f "$plugin/plugin.yaml" ] || stop "there is no plugin $plugin"
wasm=$(field entry)
tag=$plugin-v$(field version)
[ -f "$key" ] || stop "$key is missing: see 'The key' in README.md"
[ -f "dist/$plugin/$wasm.minisig" ] || stop "dist/$plugin/$wasm is not signed"
[ -z "$(git status --porcelain -- "$plugin" "$key")" ] || stop "commit $plugin and $key first: the tag has to show what was signed"
"$cli" plugin verify --pub "$key" --manifest "$plugin/plugin.yaml" --wasm "dist/$plugin/$wasm" >&2

out=dist/$tag
rm -rf "$out"
mkdir -p "$out"
cp "$plugin/plugin.yaml" "dist/$plugin/$wasm" "dist/$plugin/$wasm.minisig" "$out/"

url=https://github.com/WangYihang/platypus-plugins
cat <<X
# 1. Publish, once this commit is pushed:
#    gh release create $tag $out/* --repo WangYihang/platypus-plugins --target $(git rev-parse HEAD) --title "$plugin $(field version)" --notes "See $plugin/README.md"
# 2. In Platypus: website/registry/$(field id).yaml. For a later version, add only the item under "versions".
id: $(field id)
category: look
repository: $url
public_key: $(sed -n 2p "$key")
versions:
  - version: $(field version)
    manifest:
      url: $url/releases/download/$tag/plugin.yaml
      sha256: $(sha "$out/plugin.yaml")
    wasm:
      url: $url/releases/download/$tag/$wasm
      sha256: $(sha "$out/$wasm")
    signature:
      url: $url/releases/download/$tag/$wasm.minisig
      sha256: $(sha "$out/$wasm.minisig")
X
