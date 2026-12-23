#!/usr/bin/env bash
#
# set-release.sh — names a new release everywhere the repository names the
# newest one: Compose files, chart, kustomize base, install commands, changelog
# and website. The last step before the tag; docs/releasing.md has the others.
# Old versions in running text ("agents of v2.0.0-rc.1") stay.
#
#   scripts/set-release.sh v2.0.0-rc.2
set -euo pipefail
cd "$(dirname "$0")/.."

new="${1:-}"
[[ "$new" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]] || { echo "usage: $0 vX.Y.Z[-rc.N]" >&2; exit 2; }
old=$(sed -n 's/^export const RELEASE = "\(.*\)";$/\1/p' website/site.config.ts)
[ "$old" != "$new" ] || { echo "$new is set already" >&2; exit 1; }
grep -qx '## Unreleased' CHANGELOG.md || { echo "CHANGELOG.md has no \"## Unreleased\"" >&2; exit 1; }

# What stands before the version where it is the one to install.
# shellcheck disable=SC2016 # no expansion
before='platypus-server:|PLATYPUS_VERSION(:-|=|` \| `)|--branch |--version |targetRevision: |[vV]ersion: |RELEASE = "|install |gives you |装到的(?:都)?是 '
mapfile -t files < <(git grep -lF "${old#v}" -- deploy website/site.config.ts scripts/install.sh \
  'docs/*install.md' 'docs/*quickstart.md' 'docs/*deploy-*.md' ':!deploy/kustomize/base' ':!deploy/compose/demo/smoke-test.sh')
BEFORE="$before" OLD="${old#v}" NEW="${new#v}" \
  perl -pi -e 's/(?:$ENV{BEFORE})v?\K\Q$ENV{OLD}\E(?![\w-]|\.\w)/$ENV{NEW}/g' "${files[@]}"

sed -i "s/^## Unreleased\$/## $new ($(date +%F))/" CHANGELOG.md
sed -i -e "s/^  - heading: Unreleased\$/  - heading: $new/" -e "s/^    slug: next\$/    slug: $new/" website/data/changelog.yaml
sed -i "s/^What the next release has/What $new has/" docs/whats-new.md
sed -i "s/^这里列出下一个版本有、/这里列出 $new 有、/" docs/zh/whats-new.md
scripts/task gen -- helm

echo "$old is $new now. Still named $old in the same files:"
grep -nF "${old#v}" "${files[@]}" || true
