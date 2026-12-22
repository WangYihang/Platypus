#!/usr/bin/env bash
# sbom.sh — the software bill of materials of a release (CycloneDX):
# every Go, npm and Rust package in the lockfiles of what is shipped.
# Written with osv-scanner at the Taskfile's version.
#
#   scripts/sbom.sh build/release/sbom.cdx.json
set -euo pipefail

cd "$(dirname "$0")/.."
out="${1:?usage: $0 OUTPUT}"
version=$(sed -n "s/.*OSV_SCANNER_VERSION: .*default \"\(v[0-9.]*\)\".*/\1/p" Taskfile.yml)
mkdir -p "$(dirname "$out")"
rm -f "$out"
# The scanner also exits non-zero when it is offline or knows an advisory;
# `task vulns` is the check for those. Here the file has to be there.
go run "github.com/google/osv-scanner/v2/cmd/osv-scanner@$version" scan source \
  -L go.mod -L desktop/frontend/pnpm-lock.yaml -r examples/plugins/system \
  --all-packages --format cyclonedx-1-6 --output-file "$out" --verbosity error || [ -s "$out" ]
# Paths as in the repository, not as on this machine.
root="${PWD#/}/"
sed "s|\"location\": \"$root|\"location\": \"|" "$out" >"$out.tmp"
mv "$out.tmp" "$out"
