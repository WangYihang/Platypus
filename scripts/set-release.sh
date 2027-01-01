#!/usr/bin/env bash
#
# set-release.sh — names a new release everywhere the repository names the
# newest one: Compose files, chart, kustomize base, install commands, changelog
# and website. The last step before the tag; docs/releasing.md has the others.
# Old versions in running text ("agents of v2.0.0-rc.1") stay. Needs helm, and
# `pnpm install` in website/. Runs on Linux and macOS: no bash after 3.2, and perl
# for every change, as `sed -i` is another command there.
#
#   scripts/set-release.sh v2.0.0-rc.3
set -euo pipefail
cd "$(dirname "$0")/.."

new="${1:-}"
[[ "$new" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]] || { echo "usage: $0 vX.Y.Z[-rc.N]" >&2; exit 2; }
command -v helm >/dev/null || { echo "helm is missing: https://helm.sh/docs/intro/install/" >&2; exit 1; }
old=$(sed -n 's/^export const RELEASE = "\(.*\)";$/\1/p' website/site.config.ts)
[ "$old" != "$new" ] || { echo "$new is set already" >&2; exit 1; }
grep -qx '## Unreleased' CHANGELOG.md || { echo "CHANGELOG.md has no \"## Unreleased\"" >&2; exit 1; }

# Translations that follow their English now still do when only the version
# changed; one that is behind already stays marked so.
chinese() { (cd website && node scripts/zh.ts "$@"); }
zh=$(chinese) || { echo "the Chinese pages have to pass \`node scripts/zh.ts\` in website/ first" >&2; exit 1; }

# What stands before the version where it is the one to install.
# shellcheck disable=SC2016 # no expansion
before='platypus-server:|PLATYPUS_VERSION(:-|=|` \| `)|--branch |--version |targetRevision: |[vV]ersion: |(?:RELEASE|VERSION) = "|install |gives you |安装的版本为 '
files=()
while IFS= read -r f; do files+=("$f"); done < <(git grep -lF "${old#v}" -- deploy website/site.config.ts scripts/install.sh desktop/frontend/demo/api/about.ts \
  'docs/*install.md' 'docs/*quickstart.md' 'docs/*deploy-*.md' ':!deploy/kustomize/base' ':!deploy/compose/demo/smoke-test.sh')
BEFORE="$before" OLD="${old#v}" NEW="${new#v}" \
  perl -pi -e 's/(?:$ENV{BEFORE})v?\K\Q$ENV{OLD}\E(?![\w-]|\.\w)/$ENV{NEW}/g' "${files[@]}"

export NEW="$new"
edit() { perl -pi -e "$1" "$2"; } # script, file
DAY="$(date +%F)" edit 's/^## Unreleased$/## $ENV{NEW} ($ENV{DAY})/' CHANGELOG.md
edit 's/^  - heading: Unreleased$/  - heading: $ENV{NEW}/; s/^    slug: next$/    slug: $ENV{NEW}/' website/data/changelog.yaml
edit 's/^What the next release has/What $ENV{NEW} has/' docs/whats-new.md
edit 's/^本页列出下一个版本/本页列出 $ENV{NEW} /' docs/zh/whats-new.md
# The minor version, v2.14. Only the newest one gets fixes.
MINOR=${new%%-*} && MINOR=${MINOR%.*} && export MINOR
edit 'BEGIN { $m = substr $ENV{MINOR}, 1 } s/^\| \d+\.\d+\.x  /| $m.x  /; s/^\| < \d+\.\d+ /| < $m /' SECURITY.md
# The web UI of a release links to the docs of its minor version on the website.
edit '$_ = "" if /^  - \{ id: \Q$ENV{MINOR}\E, /;
  $_ .= "  - { id: $ENV{MINOR}, path: docs/$ENV{MINOR}, tag: $ENV{NEW}, label: " . substr($ENV{NEW}, 1) . " }\n" if /^  - \{ id: main, /' website/data/docs.yaml
# -f: go-task compares only the inputs, and would keep an output that was reverted.
scripts/task -f gen -- helm

chinese --done >/dev/null
guides=()
for f in "${files[@]}" docs/zh/whats-new.md; do
  case "$f" in docs/zh/install.md | docs/zh/quickstart.md) continue ;; docs/zh/*) ;; *) continue ;; esac
  grep -qF "  $f is older" <<<"$zh" || guides+=("$f")
done
# Without guides it would mean all pages, and an empty list is an error in bash 3.2.
[ ${#guides[@]} -eq 0 ] || chinese --done "${guides[@]}"

echo "$old is $new now. Still named $old in the same files:"
grep -nF "${old#v}" "${files[@]}" || true
