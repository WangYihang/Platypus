#!/bin/sh
# Install platypus-server, or platypus-cli, from the official GitHub Release.
#
#   curl -fsSL https://raw.githubusercontent.com/WangYihang/Platypus/main/scripts/install.sh | sh
#   curl -fsSL …/install.sh | PLATYPUS_VERSION=v2.14.0 sh       # a given release
#   curl -fsSL …/install.sh | sh -s -- --service                     # then run it under systemd
#   curl -fsSL …/install.sh | sh -s -- --cli                         # platypus-cli, for your own computer
#
# It downloads <program>_<os>_<arch> and checksums.txt, checks the
# binary's sha256, and installs it to $PLATYPUS_INSTALL_DIR
# (/usr/local/bin). When OpenSSL 3 is available it also verifies the
# Ed25519 signature on checksums.txt with the project's release key,
# which is in this script (docs/releasing.md). PLATYPUS_REQUIRE_SIGNATURE=1
# refuses to install when the signature cannot be checked.
#
# Environment:
#   PLATYPUS_VERSION         release tag (default: the highest final v2+ release)
#   PLATYPUS_INSTALL_DIR     where the binary goes (default /usr/local/bin)
#   PLATYPUS_RELEASE_PUBKEY  another base64 release public key, for a fork;
#                            a signature is required then
#   PLATYPUS_REQUIRE_SIGNATURE=1  no installation without a checked signature
#   PLATYPUS_REPO            owner/name (default WangYihang/Platypus); a fork needs its key too
#   PLATYPUS_DOWNLOAD_BASE   mirror with GitHub's layout (default https://github.com)
#
# --service runs `platypus-server install` afterwards (Linux, systemd).

set -eu

REPO="${PLATYPUS_REPO:-WangYihang/Platypus}"
# scripts/release-signing.pub; a test keeps the two the same.
RELEASE_PUBKEY="9Q+Z2fb0BhtANOLoWp/c9r1E4MDpmrgqGxRTby08Ngw="
INSTALL_DIR="${PLATYPUS_INSTALL_DIR:-/usr/local/bin}"
UNSIGNED=""
SERVICE=0
PROGRAM=platypus-server
for arg in "$@"; do
  case "$arg" in
    --service) SERVICE=1 ;;
    --cli) PROGRAM=platypus-cli ;;
    -h | --help) sed -n '2,26p' "$0"; exit 0 ;;
    *) echo "install.sh: unknown argument $arg" >&2; exit 2 ;;
  esac
done

if [ "$SERVICE$PROGRAM" = 1platypus-cli ]; then
  echo "install.sh: --service is for the server, not for --cli" >&2
  exit 2
fi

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
  sed -n 's/.*"tag_name": *"\(v[2-9][0-9.]*[^"]*\)".*/\1/p' "$TMP/releases.json" >"$TMP/tags"
  # The highest final version, also when a repair of an older one came later.
  # A pre-release has a "-" in its tag. It is taken only while there is no final one.
  VERSION="$(grep -v -e - "$TMP/tags" | sort -t . -k 1.2,1nr -k 2,2nr -k 3,3nr | head -n 1)"
  [ -n "$VERSION" ] || VERSION="$(head -n 1 "$TMP/tags")"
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
  pub="${PLATYPUS_RELEASE_PUBKEY:-$RELEASE_PUBKEY}"
  { printf '\060\052\060\005\006\003\053\145\160\003\041\000'; printf '%s' "$pub" | openssl base64 -d -A; } >"$TMP/pub.der" 2>/dev/null || true
  # LibreSSL (macOS) and OpenSSL before 3 cannot check Ed25519 this way.
  if openssl version 2>/dev/null | grep -Eq '^OpenSSL ([3-9]|[1-9][0-9])\.' \
    && openssl pkey -pubin -inform DER -in "$TMP/pub.der" -out "$TMP/pub.pem" 2>/dev/null; then
    fetch "$BASE/checksums.txt.sig" "$TMP/checksums.txt.sig" || die "no signature for checksums.txt; not installing"
    openssl pkeyutl -verify -pubin -inkey "$TMP/pub.pem" -rawin \
      -in "$TMP/checksums.txt" -sigfile "$TMP/checksums.txt.sig" >/dev/null 2>&1 \
      || die "checksums.txt signature does NOT verify; not installing"
    say "signature on checksums.txt verified"
    return
  fi
  [ -z "${PLATYPUS_RELEASE_PUBKEY:-}${PLATYPUS_REQUIRE_SIGNATURE:-}" ] || die "could not verify the signature (needs OpenSSL 3)"
  UNSIGNED=1
  warn_unsigned
}

# warn_unsigned says so when the signature could not be checked. It is
# called again at the end, where it is the last thing on the screen.
warn_unsigned() {
  [ -z "$UNSIGNED" ] || say "WARNING: the release signature was NOT checked (needs OpenSSL 3), only the sha256 that came with the download"
}

main() {
  detect_platform
  TMP="$(mktemp -d)"
  trap 'rm -rf "$TMP"' EXIT
  resolve_version
  BASE="${PLATYPUS_DOWNLOAD_BASE:-https://github.com}/$REPO/releases/download/$VERSION"
  ASSET="${PROGRAM}_${OS}_${ARCH}"
  say "$PROGRAM $VERSION for $OS/$ARCH"
  fetch "$BASE/checksums.txt" "$TMP/checksums.txt"
  fetch "$BASE/$ASSET" "$TMP/$ASSET"
  verify_signature
  want="$(awk -v n="$ASSET" '$2 == n { print $1 }' "$TMP/checksums.txt")"
  [ -n "$want" ] || die "$ASSET is not listed in checksums.txt"
  got="$(sha256_of "$TMP/$ASSET")"
  [ "$want" = "$got" ] || die "sha256 mismatch for $ASSET: got $got, want $want"
  SUDO=""
  mkdir -p "$INSTALL_DIR" 2>/dev/null || true
  if [ ! -w "$INSTALL_DIR" ] && [ "$(id -u)" != 0 ]; then
    SUDO="sudo"
    if [ "$PROGRAM" = platypus-cli ] && ! sudo -n true 2>/dev/null; then
      say "$INSTALL_DIR needs root. To install without it, into a folder of your own (it has to be in your PATH):"
      say "  curl -fsSL …/install.sh | PLATYPUS_INSTALL_DIR=\"\$HOME/.local/bin\" sh -s -- --cli"
    fi
  fi
  $SUDO mkdir -p "$INSTALL_DIR"
  # install, not mv: the file must belong to whoever owns the install
  # (root under sudo), not to the user who downloaded it. The rename
  # then replaces a running binary in one step.
  $SUDO install -m 0755 "$TMP/$ASSET" "$INSTALL_DIR/.$PROGRAM.new"
  $SUDO mv -f "$INSTALL_DIR/.$PROGRAM.new" "$INSTALL_DIR/$PROGRAM"
  say "installed $INSTALL_DIR/$PROGRAM ($("$INSTALL_DIR/$PROGRAM" --version))"
  if [ "$SERVICE" = 1 ]; then
    $SUDO "$INSTALL_DIR/platypus-server" install
  elif [ "$PROGRAM" = platypus-cli ]; then
    say "next: platypus-cli login https://<your server>"
  else
    say "next: run platypus-server (state goes to ./data), or sudo platypus-server install for a systemd service"
  fi
  warn_unsigned
}

main
