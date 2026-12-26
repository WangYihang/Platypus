#!/usr/bin/env bash
# Tier 3 of the tests: `task test:nightly`. Every step runs, also after one
# that failed; the end says how each went.
set -uo pipefail
cd "$(git rev-parse --show-toplevel)"
task=scripts/task
summary=() failed=0

step() {
	local name=$1 start=$SECONDS result=ok
	shift
	echo "== $name"
	"$@" || { result=FAILED; failed=1; }
	summary+=("$(printf '%-6s %5d s  %s' "$result" $((SECONDS - start)) "$name")")
}
# Playwright is no dependency of the website, but of e2e.
languages() { $task build -- docs && (cd website && NODE_PATH="$PWD/../e2e/node_modules/.pnpm/node_modules" pnpm run test:language); }
# Its results do not go into the file that the website shows.
platforms() { $task build -- ts go && (cd website && MATRIX_OUT="$PWD/../build/platforms.json" pnpm run test:platforms); }
step "Go tests with large data, or of this machine" $task test -- go-nightly
step "the languages of the website" languages
step "system plugins on real Linux systems" platforms
step "every platform of a release" $task build:targets
step "160 hosts at once, on PostgreSQL" $task test:many-hosts
step "fuzzing" $task fuzz
step "known vulnerabilities" $task vulns

echo
printf '%s\n' "${summary[@]}"
exit $failed
