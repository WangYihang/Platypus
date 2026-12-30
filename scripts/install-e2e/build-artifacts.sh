#!/bin/sh
# Build the pieces the install end-to-end needs, into $OUTDIR (default
# ./build/install-e2e): the server for this host, and a SIGNED release tree
# holding the agent for this host's os/arch, so the real install command can
# download and verify it. Self-contained: it mints a throwaway signing key.
#
# Needs: go, and goreleaser (go install github.com/goreleaser/goreleaser/v2@latest).
# Fast: it builds only this host's agent (--single-target).
set -eu

REPO=$(cd "$(dirname "$0")/../.." && pwd)
OUTDIR=${OUTDIR:-"$REPO/build/install-e2e"}
VERSION=${RELEASES_VERSION:-0.0.0-dev}
CHANNEL=${RELEASES_CHANNEL:-stable}
KEY="$OUTDIR/.agent-signing.pem"
PUB="$OUTDIR/.agent-signing.pub.b64"
COMMIT=$(cd "$REPO" && git rev-parse --short HEAD)

mkdir -p "$OUTDIR"
cd "$REPO"

# 1) A throwaway Ed25519 signing key (once per OUTDIR).
if [ ! -f "$KEY" ]; then
  openssl genpkey -algorithm ED25519 -out "$KEY"
  openssl pkey -in "$KEY" -pubout -outform DER | tail -c 32 | base64 | tr -d '\n' > "$PUB"
  chmod 0600 "$KEY"
fi
PUBKEY=$(cat "$PUB")

# 2) The server for this host, with the same dev pubkey baked in.
LD="-s -w -X github.com/WangYihang/Platypus/pkg/version.Version=v${VERSION}+${COMMIT} -X github.com/WangYihang/Platypus/internal/releases.PublicKey=${PUBKEY}"
SRVEXT=""; [ "$(go env GOOS)" = windows ] && SRVEXT=".exe"
CGO_ENABLED=0 go build -ldflags="$LD" -o "$OUTDIR/platypus-server$SRVEXT" ./cmd/platypus-server

# 3) This host's agent (single target) + a signed release tree it serves from.
GORELEASER_CURRENT_TAG="v${VERSION}" PLATYPUS_VERSION="v${VERSION}+${COMMIT}" RELEASE_PUBKEY_B64="$PUBKEY" \
  goreleaser build --id platypus-agent --skip before --snapshot --clean --single-target
go run ./scripts/stage_releases --dist dist --releases-dir "$OUTDIR/data/releases" \
  --version "$VERSION" --channel "$CHANNEL" --privkey "$KEY"
rm -rf "$REPO/dist"

echo "install-e2e artifacts ready in: $OUTDIR"
echo "  server: $OUTDIR/platypus-server$SRVEXT"
echo "  tree:   $OUTDIR/data/releases/manifest/$CHANNEL.json"
