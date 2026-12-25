#!/usr/bin/env bash
#
# set-release.sh — names a new release everywhere the repository names the
# newest one: Compose files, chart, kustomize base, install commands, changelog
# and website. The last step before the tag; docs/releasing.md has the others.
# Old versions in running text ("agents of v2.0.0-rc.1") stay. Needs helm, and
# `pnpm install` in website/.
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
before='platypus-server:|PLATYPUS_VERSION(:-|=|` \| `)|--branch |--version |targetRevision: |[vV]ersion: |(?:RELEASE|VERSION) = "|install |gives you |装到的(?:都)?是 '
mapfile -t files < <(git grep -lF "${old#v}" -- deploy website/site.config.ts scripts/install.sh desktop/frontend/demo/api/about.ts \
  'docs/*install.md' 'docs/*quickstart.md' 'docs/*deploy-*.md' ':!deploy/kustomize/base' ':!deploy/compose/demo/smoke-test.sh')
BEFORE="$before" OLD="${old#v}" NEW="${new#v}" \
  perl -pi -e 's/(?:$ENV{BEFORE})v?\K\Q$ENV{OLD}\E(?![\w-]|\.\w)/$ENV{NEW}/g' "${files[@]}"

sed -i "s/^## Unreleased\$/## $new ($(date +%F))/" CHANGELOG.md
sed -i -e "s/^  - heading: Unreleased\$/  - heading: $new/" -e "s/^    slug: next\$/    slug: $new/" website/data/changelog.yaml
sed -i "s/^What the next release has/What $new has/" docs/whats-new.md
sed -i "s/^这里列出下一个版本有、/这里列出 $new 有、/" docs/zh/whats-new.md
# Only the newest minor version gets fixes.
minor=${new%-*} && minor=${minor%.*} && minor=${minor#v}
sed -i -E -e "s/^\| [0-9]+\.[0-9]+\.x  /| $minor.x  /" -e "s/^\| < [0-9]+\.[0-9]+ /| < $minor /" SECURITY.md
# The web UI of a release links to the docs of its minor version on the website.
minor=${new%-*} && minor=${minor%.*}
sed -i -e "/^  - { id: $minor, /d" \
  -e "/^  - { id: main, /a\\  - { id: $minor, path: docs/$minor, tag: $new, label: ${new#v} }" website/data/docs.yaml
# -f: go-task compares only the inputs, and would keep an output that was reverted.
scripts/task -f gen -- helm

chinese --done >/dev/null
guides=()
for f in "${files[@]}" docs/zh/whats-new.md; do
  case "$f" in docs/zh/install.md | docs/zh/quickstart.md) continue ;; docs/zh/*) ;; *) continue ;; esac
  grep -qF "  $f is older" <<<"$zh" || guides+=("$f")
done
chinese --done "${guides[@]}"

echo "$old is $new now. Still named $old in the same files:"
grep -nF "${old#v}" "${files[@]}" || true
