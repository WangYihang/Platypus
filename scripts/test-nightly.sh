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
# It fails when a sign-in, the host list, a terminal, a command or a tag takes
# longer than 2 s. With 5 connections to the database the server has none to waste.
at_once() { $task perf -- -storms enrol,bulk,restart -connections 5 -longest 2s -spread 30s -patience 1m postgres 160; }

step "Go tests with large data, or of this machine" $task test -- go-nightly
step "the languages of the website" languages
step "system plugins on real Linux systems" platforms
step "every platform of a release" $task build:targets
step "160 hosts at once, on PostgreSQL" at_once
step "fuzzing" $task fuzz
step "known vulnerabilities" $task vulns

echo
printf '%s\n' "${summary[@]}"
exit $failed
