#!/bin/sh
# Install platypus-server from the official GitHub Release.
#
#   curl -fsSL https://raw.githubusercontent.com/WangYihang/Platypus/main/scripts/install.sh | sh
#   curl -fsSL …/install.sh | PLATYPUS_VERSION=v2.0.0-rc.1 sh       # a given release
#   curl -fsSL …/install.sh | sh -s -- --service                     # then run it under systemd
#
# It downloads platypus-server_<os>_<arch> and checksums.txt, checks the
# binary's sha256, and installs it to $PLATYPUS_INSTALL_DIR
# (/usr/local/bin). When OpenSSL 3 is available it also verifies the
# Ed25519 signature on checksums.txt; set PLATYPUS_RELEASE_PUBKEY to the
# key from scripts/release-signing.pub (docs/releasing.md) to pin it,
# which makes the signature check mandatory.
#
# Environment:
#   PLATYPUS_VERSION         release tag (default: the newest v2+ release, pre-releases included)
#   PLATYPUS_INSTALL_DIR     where the binary goes (default /usr/local/bin)
#   PLATYPUS_RELEASE_PUBKEY  base64 release public key to verify against
#   PLATYPUS_REPO            owner/name (default WangYihang/Platypus)
#   PLATYPUS_DOWNLOAD_BASE   mirror with GitHub's layout (default https://github.com)
#
# --service runs `platypus-server install` afterwards (Linux, systemd).

set -eu

REPO="${PLATYPUS_REPO:-WangYihang/Platypus}"
INSTALL_DIR="${PLATYPUS_INSTALL_DIR:-/usr/local/bin}"
SERVICE=0
for arg in "$@"; do
  case "$arg" in
    --service) SERVICE=1 ;;
    -h | --help) sed -n '2,24p' "$0"; exit 0 ;;
    *) echo "install.sh: unknown argument $arg" >&2; exit 2 ;;
  esac
done

say() { printf '%s\n' "$*" >&2; }
die() { say "install.sh: $*"; exit 1; }

fetch() { # url dest
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL --retry 3 -o "$2" "$1"
  elif command -v wget >/dev/null 2>&1; then
    wget -q -O "$2" "$1"
  else
    die "curl or wget is required"
  fi
}

detect_platform() {
  case "$(uname -s)" in
    Linux) OS=linux ;;
    Darwin) OS=darwin ;;
    *) die "unsupported OS $(uname -s); download a binary from https://github.com/$REPO/releases" ;;
  esac
  case "$(uname -m)" in
    x86_64 | amd64) ARCH=amd64 ;;
    aarch64 | arm64) ARCH=arm64 ;;
    *) die "unsupported CPU $(uname -m); release binaries exist for amd64 and arm64" ;;
  esac
}

resolve_version() {
  [ -n "${PLATYPUS_VERSION:-}" ] && { VERSION="$PLATYPUS_VERSION"; return; }
  fetch "https://api.github.com/repos/$REPO/releases?per_page=30" "$TMP/releases.json"
  VERSION="$(sed -n 's/.*"tag_name": *"\(v[2-9][0-9.]*[^"]*\)".*/\1/p' "$TMP/releases.json" | head -n 1)"
  [ -n "$VERSION" ] || die "could not find a v2 release; set PLATYPUS_VERSION"
}

sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d' ' -f1
  else
    shasum -a 256 "$1" | cut -d' ' -f1
  fi
}

# verify_signature checks checksums.txt.sig with OpenSSL 3. The release
# key is 32 raw bytes; prefixing the fixed DER header turns it into a
# SubjectPublicKeyInfo OpenSSL can read.
verify_signature() {
  pub="${PLATYPUS_RELEASE_PUBKEY:-}"
  if [ -z "$pub" ]; then
    fetch "$BASE/release-signing.pub" "$TMP/release-signing.pub" 2>/dev/null || true
    pub="$(cat "$TMP/release-signing.pub" 2>/dev/null || true)"
  fi
  if [ -n "$pub" ] && command -v openssl >/dev/null 2>&1 \
    && fetch "$BASE/checksums.txt.sig" "$TMP/checksums.txt.sig" \
    && { printf '\060\052\060\005\006\003\053\145\160\003\041\000'; printf '%s' "$pub" | openssl base64 -d -A; } >"$TMP/pub.der" \
    && openssl pkey -pubin -inform DER -in "$TMP/pub.der" -out "$TMP/pub.pem" 2>/dev/null; then
    if openssl pkeyutl -verify -pubin -inkey "$TMP/pub.pem" -rawin \
      -in "$TMP/checksums.txt" -sigfile "$TMP/checksums.txt.sig" >/dev/null 2>&1; then
      say "signature on checksums.txt verified"
      return
    fi
    die "checksums.txt signature does NOT verify; not installing"
  fi
  [ -z "${PLATYPUS_RELEASE_PUBKEY:-}" ] || die "could not verify the signature (needs OpenSSL 3)"
  say "note: signature not checked (needs OpenSSL 3); the sha256 over HTTPS was"
}

main() {
  detect_platform
  TMP="$(mktemp -d)"
  trap 'rm -rf "$TMP"' EXIT
  resolve_version
  BASE="${PLATYPUS_DOWNLOAD_BASE:-https://github.com}/$REPO/releases/download/$VERSION"
  ASSET="platypus-server_${OS}_${ARCH}"
  say "platypus-server $VERSION for $OS/$ARCH"
  fetch "$BASE/checksums.txt" "$TMP/checksums.txt"
  fetch "$BASE/$ASSET" "$TMP/$ASSET"
  verify_signature
  want="$(awk -v n="$ASSET" '$2 == n { print $1 }' "$TMP/checksums.txt")"
  [ -n "$want" ] || die "$ASSET is not listed in checksums.txt"
  got="$(sha256_of "$TMP/$ASSET")"
  [ "$want" = "$got" ] || die "sha256 mismatch for $ASSET: got $got, want $want"
  chmod 0755 "$TMP/$ASSET"
  SUDO=""
  if [ ! -w "$INSTALL_DIR" ] && [ "$(id -u)" != 0 ]; then SUDO="sudo"; fi
  $SUDO mkdir -p "$INSTALL_DIR"
  $SUDO mv "$TMP/$ASSET" "$INSTALL_DIR/platypus-server"
  say "installed $INSTALL_DIR/platypus-server ($("$INSTALL_DIR/platypus-server" --version))"
  if [ "$SERVICE" = 1 ]; then
    $SUDO "$INSTALL_DIR/platypus-server" install
  else
    say "next: run platypus-server (state goes to ./data), or sudo platypus-server install for a systemd service"
  fi
}

main
