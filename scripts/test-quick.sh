#!/usr/bin/env bash
# The tests for a change that is being worked on: `task test:quick`.
# With `-- <commit>`, what changed since that commit counts, not since dev.
# Without that branch it is main.
set -euo pipefail
root=$(git rev-parse --show-toplevel)
cd "$root"

base=${1:-$(git merge-base HEAD origin/dev 2>/dev/null || git merge-base HEAD origin/main 2>/dev/null || git merge-base HEAD main)}
base=$(git rev-parse --verify --quiet "$base^{commit}") || { echo "no such commit: $1" >&2; exit 2; }
changed=$(git diff --name-only "$base"; git ls-files --others --exclude-standard)
touched() { grep -qE "$1" <<<"$changed"; }

not_run=(
	"the race detector, and PostgreSQL, S3 and the largest Go tests: task test -- go"
	"the browser: task e2e:run"
	"linters: task lint"
)
report() {
	local rc=$?
	if [ "$rc" = 0 ]; then echo; echo "Passed in ${SECONDS} s."; else echo; echo "FAILED after ${SECONDS} s. What comes after the failure was not run either."; fi
	echo "Not run:"
	printf '  - %s\n' "${not_run[@]}"
}
trap report EXIT

plugins=0
if touched '^(examples/)?plugins/'; then
	if command -v cargo >/dev/null; then
		scripts/task build -- rust
		scripts/task test -- rust
	else
		not_run+=("the plugins' own tests, cargo is missing: task test -- rust")
	fi
fi
# It reads this computer, so its results are never cached: over a minute.
if touched '^((examples/)?plugins|internal/(agent|pluginbundle|plugincompat|link)|pkg/(proto|ssh))/|^go\.(mod|sum)$'; then
	plugins=1
else
	not_run+=("internal/agent/plugin, as neither the agent nor a plugin changed: go test ./internal/agent/plugin")
fi

# Go keeps the results of packages that the change does not reach.
list=$(go list ./...)
[ "$plugins" = 1 ] || list=$(grep -v '/internal/agent/plugin$' <<<"$list")
# shellcheck disable=SC2086
PLATYPUS_SKIP_POSTGRES=1 PLATYPUS_SKIP_S3=1 go test -short $list | sed -e '/(cached)$/d' -e '/\[no test files\]$/d'

if touched '^pkg/ssh/'; then (cd pkg/ssh && go vet ./... && GOOS=windows go vet ./... && go test ./...); fi
if touched '^(sdk/|docs/swagger)'; then (cd sdk/go && go vet ./... && go test ./...); (cd sdk/typescript && npm test --silent); fi

if touched '^desktop/([^f]|f[^r])'; then
	scripts/task test -- desktop
else
	not_run+=("the Go tests of the desktop app, which did not change: task test -- desktop")
fi
if touched '^desktop/frontend/'; then
	# Every test file loads every text, so for Vitest a text reaches them all.
	texts='^desktop/frontend/src/i18n/locales/'
	if touched "$texts"; then
		(cd desktop/frontend && pnpm exec vitest run src/i18n)
		not_run+=("web tests that look for a text that changed: task test -- ts")
	fi
	if code=$(grep -vE "$texts" <<<"$changed"); then
		# shellcheck disable=SC2086,SC2001
		(cd desktop/frontend && pnpm exec vitest related --run --passWithNoTests $(sed "s|^|$root/|" <<<"$code"))
	fi
	not_run+=("web tests that the change does not reach: task test -- ts")
else
	not_run+=("the web tests, as the web UI did not change: task test -- ts")
fi
if touched '^(website|docs)/'; then not_run+=("the website and the guides: task lint -- docs"); fi
if touched '^sdk/|^docs/swagger'; then not_run+=("the Python client, and the Go and TypeScript clients with a server: task test -- python"); fi
