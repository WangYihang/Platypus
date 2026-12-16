#!/usr/bin/env bash
# pre-commit hook: run the complexity ratchet for the languages that
# have staged files (passed as arguments). Like the oxlint hook, a
# language whose toolchain is not installed is skipped rather than
# failed, so a Go-only contributor need not install Node or Rust:
#   go    always runs when a .go file is staged
#   ts    needs desktop/frontend/node_modules (pnpm install)
#   rust  needs cargo and the wasm32-unknown-unknown target; ~10s warm,
#         longer on the first run while it fills build/complexity-target
# A staged complexity-baseline.json runs every language available.
set -euo pipefail

FILES=$(printf '%s\n' "$@")
staged() { grep -Eq "$1|^complexity-baseline\.json$" <<<"$FILES"; }

langs=()
if staged '\.go$'; then
  langs+=(go)
fi
if staged '^desktop/frontend/src/.*\.tsx?$'; then
  if [ -x desktop/frontend/node_modules/.bin/oxlint ]; then
    langs+=(ts)
  else
    echo "complexity: oxlint not installed (cd desktop/frontend && pnpm install) - skipping ts"
  fi
fi
if staged '^examples/plugins/.*\.rs$'; then
  if command -v cargo >/dev/null && rustup target list --installed 2>/dev/null | grep -qx wasm32-unknown-unknown; then
    langs+=(rust)
  else
    echo "complexity: cargo or its wasm32-unknown-unknown target missing - skipping rust"
  fi
fi

[ ${#langs[@]} -gt 0 ] || exit 0
exec make -s check-complexity COMPLEXITY_LANGS="$(IFS=,; echo "${langs[*]}")"
