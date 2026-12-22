#!/bin/sh
# Builds the two example plugins and signs them with a key made for this run,
# so that the draft directory has something that can be installed. The key and
# the packages stay out of git (website/.packages); the real key is the owner's
# and is never used here.
set -eu
cd "$(dirname "$0")/../.."
cli=$PWD/build/platypus-cli
out=$PWD/website/.packages
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
rm -rf "$out"
mkdir -p "$out"
"$cli" plugin keygen --out-secret "$tmp/example.key" --out-public "$tmp/example.pub" > "$tmp/keygen.txt"
for name in echo echo-stream; do
    src=examples/plugins/$name
    lib=$(echo "$name" | tr - _)
    cargo build --quiet --release --locked --target wasm32-unknown-unknown --manifest-path "$src/Cargo.toml" --target-dir "$tmp/target"
    id=$(sed -n 's/^id: //p' "$src/plugin.yaml")
    version=$(sed -n 's/^version: //p' "$src/plugin.yaml")
    dir=$out/$id/$version
    mkdir -p "$dir"
    cp "$tmp/example.pub" "$out/$id.pub"
    cp "$src/plugin.yaml" "$dir/plugin.yaml"
    cp "$(ls "$tmp"/target/wasm32-unknown-unknown/release/*.wasm | grep "/$lib\(_plugin\)\?\.wasm$")" "$dir/$lib.wasm"
    "$cli" plugin sign --key "$tmp/example.key" --set-key-id --manifest "$dir/plugin.yaml" --wasm "$dir/$lib.wasm" > /dev/null
    "$cli" plugin verify --pub "$tmp/example.pub" --manifest "$dir/plugin.yaml" --wasm "$dir/$lib.wasm"
done
