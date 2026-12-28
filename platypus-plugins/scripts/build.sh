#!/bin/sh
# Builds all plugins, or those named, and prints the sha256 of each wasm.
# The same commit gives the same bytes in every directory.
set -eu
cd "$(dirname "$0")/.."
root=$PWD
[ $# -gt 0 ] || set -- */plugin.yaml
sep=$(printf '\037')
for plugin; do
    plugin=${plugin%/plugin.yaml}
    cd "$root/$plugin"
    # The paths of this machine would be in the wasm.
    CARGO_ENCODED_RUSTFLAGS="--remap-path-prefix=${CARGO_HOME:-$HOME/.cargo}=/cargo$sep--remap-path-prefix=$PWD=/src" \
        cargo build --quiet --locked --release --target wasm32-unknown-unknown --target-dir target
    mkdir -p "$root/dist/$plugin"
    cp target/wasm32-unknown-unknown/release/*.wasm "$root/dist/$plugin/"
done
cd "$root/dist"
if command -v sha256sum >/dev/null; then sha256sum */*.wasm; else shasum -a 256 */*.wasm; fi
