#!/usr/bin/env bash
#
# Entrypoint of the `agent-publisher` service of docker-compose.dev.yml. It
# publishes signed agents with scripts/release-publish.sh into the server's
# data volume, once per `up`; the server waits for it. Without them every
# install link answers 404.
#
# The signing key is in the volume /keys, so that agents of earlier runs
# still accept an upgrade. The source is mounted read-only at /workspace, the
# Go caches at /cache.
set -euo pipefail

KEYS_DIR="/keys"
PRIVKEY="$KEYS_DIR/agent-signing.pem"
PUBKEY_B64="$KEYS_DIR/agent-signing.pub.b64"

mkdir -p "$KEYS_DIR"

if [[ ! -f "$PRIVKEY" || ! -f "$PUBKEY_B64" ]]; then
    echo "→ generating dev Ed25519 signing keypair at $KEYS_DIR/"
    openssl genpkey -algorithm ED25519 -out "$PRIVKEY"
    # Ed25519 SubjectPublicKeyInfo (DER) is a fixed 44-byte envelope; the
    # last 32 bytes are the raw public key — exactly what the agent's
    # SigningPublicKey ldflag expects (base64 of those 32 bytes).
    openssl pkey -in "$PRIVKEY" -pubout -outform DER \
        | tail -c 32 | base64 -w0 > "$PUBKEY_B64"
    chmod 0600 "$PRIVKEY"
fi

cd /workspace

export VERSION="${VERSION:-0.0.0-dev}"
export CHANNEL="${CHANNEL:-stable}"
export AGENT_SIGNING_PRIVKEY_PEM="$PRIVKEY"
export AGENT_SIGNING_PUBKEY_B64="$(cat "$PUBKEY_B64")"
# RELEASES_DIR points at the platypus-server's data volume mounted at
# /output. release-publish.sh writes the manifest + binaries straight
# under /output/releases/, exactly where the server's LocalStore reads
# from when serving /v1/manifest/<channel>.
export RELEASES_DIR="${RELEASES_DIR:-/output/releases}"

# PLATFORMS defaults to every platform of .goreleaser.yaml. Override via the
# PLATFORMS env var if you want a leaner / different set.

mkdir -p "$RELEASES_DIR"

bash scripts/release-publish.sh

# A marketplace for development: build the example plugins, sign them with a
# key of this volume and write an index, which docker-compose.dev.yml names
# in PLATYPUS_PLUGIN_INDEX. SKIP_PLUGIN_MARKETPLACE=1 leaves it out.
if [[ "${SKIP_PLUGIN_MARKETPLACE:-0}" == "1" ]]; then
    echo "→ skipping plugin marketplace bundle (SKIP_PLUGIN_MARKETPLACE=1)"
    exit 0
fi

PLUGIN_KEY_SECRET="$KEYS_DIR/plugin-publisher.platypus"
PLUGIN_KEY_PUBLIC="$KEYS_DIR/plugin-publisher.pub"
MARKETPLACE_OUT="/output/plugin-marketplace"

# Build the platypus-cli we need for keygen + sign. The agent publish
# step above already cached most of the Go build; this is a couple of
# seconds.
echo "→ building platypus-cli"
go build -trimpath -ldflags="-s -w" -o /tmp/platypus-cli ./cmd/platypus-cli

if [[ ! -f "$PLUGIN_KEY_SECRET" || ! -f "$PLUGIN_KEY_PUBLIC" ]]; then
    echo "→ generating dev plugin signing keypair at $KEYS_DIR/"
    /tmp/platypus-cli plugin keygen \
        --out-secret "$PLUGIN_KEY_SECRET" \
        --out-public "$PLUGIN_KEY_PUBLIC" \
        --force
fi

# /workspace is read-only, so cargo builds under /cache, with a folder per
# plugin. `task plugins` cannot be used, as it expects target/ beside the
# source.
echo "→ building + signing example plugins"
rm -rf "$MARKETPLACE_OUT"
mkdir -p "$MARKETPLACE_OUT/plugins"
mkdir -p /cache/cargo-target

# build_and_sign_plugin <plugin_dir> — common build/sign step shared
# between the marketplace + system loops below. Echoes the produced
# .wasm path on stdout (stderr-only for progress lines).
build_and_sign_plugin() {
    local plugin_dir="$1"
    local name=$(basename "$plugin_dir")
    local target_dir="/cache/cargo-target/$name"
    mkdir -p "$target_dir"
    echo "  → $name" >&2
    (cd "$plugin_dir" && \
        CARGO_TARGET_DIR="$target_dir" \
        cargo build --release --target wasm32-unknown-unknown) >&2 || return 1

    local wasm_count
    wasm_count=$(ls -1 "$target_dir"/wasm32-unknown-unknown/release/*.wasm 2>/dev/null | wc -l)
    if [ "$wasm_count" -ne 1 ]; then
        echo "expected 1 .wasm under $target_dir/wasm32-unknown-unknown/release/, got $wasm_count" >&2
        return 1
    fi
    local wasm
    wasm=$(ls -1 "$target_dir"/wasm32-unknown-unknown/release/*.wasm)
    # The signature covers plugin.yaml too: sign, and later ship, a copy
    # that names the dev key.
    cp "$plugin_dir/plugin.yaml" "$(dirname "$wasm")/plugin.yaml"
    /tmp/platypus-cli plugin sign --force --set-key-id \
        --key "$PLUGIN_KEY_SECRET" \
        --manifest "$(dirname "$wasm")/plugin.yaml" \
        --wasm "$wasm" >&2 || return 1
    echo "$wasm"
}

# Marketplace plugins: every examples/plugins/*/ and plugins/optional/*/ that has a Cargo.toml.
# The system plugins get their own pass below. Each
# bundle ships into MARKETPLACE_OUT/plugins/<id>/<version>/ for the
# operator to pick up via the marketplace UI.
for plugin_dir in examples/plugins/*/ plugins/optional/*/; do
    plugin_dir="${plugin_dir%/}"
    [ -f "$plugin_dir/Cargo.toml" ] || continue
    wasm=$(build_and_sign_plugin "$plugin_dir") || exit 1

    pid=$(awk '/^id:/ {print $2; exit}' "$plugin_dir/plugin.yaml")
    ver=$(awk '/^version:/ {print $2; exit}' "$plugin_dir/plugin.yaml")
    out="$MARKETPLACE_OUT/plugins/$pid/$ver"
    mkdir -p "$out"
    cp "$(dirname "$wasm")/plugin.yaml" "$out/"
    cp "$wasm" "$out/"
    cp "$wasm.minisig" "$out/"
done

echo "→ staged plugin bundle under $MARKETPLACE_OUT"

# The system plugins, laid out as the server expects them in
# <data-dir>/system-plugins/: publisher.pub, and <plugin_id>/<version>/ with
# the manifest, the wasm and its signature. For development they are signed
# with the key of the marketplace.
SYSTEM_OUT="/output/system-plugins"
echo "→ building + signing system plugins"
rm -rf "$SYSTEM_OUT"
mkdir -p "$SYSTEM_OUT"
cp "$PLUGIN_KEY_PUBLIC" "$SYSTEM_OUT/publisher.pub"

for plugin_dir in plugins/system/*/; do
    plugin_dir="${plugin_dir%/}"
    [ -f "$plugin_dir/Cargo.toml" ] || continue
    wasm=$(build_and_sign_plugin "$plugin_dir") || exit 1

    pid=$(awk '/^id:/ {print $2; exit}' "$plugin_dir/plugin.yaml")
    ver=$(awk '/^version:/ {print $2; exit}' "$plugin_dir/plugin.yaml")
    out="$SYSTEM_OUT/$pid/$ver"
    mkdir -p "$out"
    cp "$(dirname "$wasm")/plugin.yaml" "$out/"
    cp "$wasm" "$out/"
    cp "$wasm.minisig" "$out/"
done

echo "→ staged system bundle under $SYSTEM_OUT"

# Generate index.json. The server reads /app/data/plugin-marketplace/...
# (its <data-dir> is mapped to /app/data on the runtime side); the
# publisher writes /output/plugin-marketplace/... (its mount of the same
# volume). file:// URLs need to use the SERVER's path so we hard-code
# /app/data here; docker-compose.dev.yml sets PLATYPUS_PLUGIN_INDEX to the
# matching file:// URL.
echo "→ generating index.json"
SERVER_BUNDLE_PATH=/app/data/plugin-marketplace \
PUBKEY_FILE="$PLUGIN_KEY_PUBLIC" \
BUNDLE_ROOT="$MARKETPLACE_OUT" \
    python3 /workspace/scripts/dev-publish-marketplace-index.py \
    > "$MARKETPLACE_OUT/index.json"

# Drop the publisher .pub alongside so an admin curling the volume
# can spot-check + so a future "dev marketplace publisher" rotation
# tool has a known location.
cp "$PLUGIN_KEY_PUBLIC" "$MARKETPLACE_OUT/dev-publisher.pub"

echo "→ marketplace bundle ready ($(python3 -c 'import json,sys; print(len(json.load(open(sys.argv[1]))["plugins"]))' "$MARKETPLACE_OUT/index.json") plugins)"
