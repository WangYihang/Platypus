#!/usr/bin/env bash
# Smoke test for the demo in this folder: starts it under a throwaway name,
# signs in with the password it made, waits until the three hosts are online,
# starts it again to see that they come back once each, and removes everything.
#
#   deploy/compose/demo/smoke-test.sh
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
project=${SMOKE_PROJECT:-platypus-demo-smoke}
port=${SMOKE_PORT:-29444}

tmp=$(mktemp -d)
printf 'services: { server: { ports: !override ["127.0.0.1:%s:9443"] } }\n' "$port" >"$tmp/port.yaml"
compose() { docker compose -p "$project" -f "$here/compose.yaml" -f "$tmp/port.yaml" "$@"; }
left() {
	docker ps -aq --filter "label=com.docker.compose.project=$project"
	docker volume ls -q --filter "label=com.docker.compose.project=$project"
	docker network ls -q --filter "label=com.docker.compose.project=$project"
}
cleanup() {
	status=$?
	if [ "$status" -ne 0 ]; then compose logs --tail 20 || true; fi
	compose down --volumes >/dev/null 2>&1 || true
	rm -rf "$tmp"
	exit "$status"
}
trap cleanup EXIT

api() { curl --silent --show-error --fail --insecure --noproxy '*' "https://127.0.0.1:$port/api/v1/$1" "${@:2}"; }
# Prints the names of the hosts that are online, sorted.
online() { api projects/default/hosts -H "Authorization: Bearer $token" | jq -r '[.hosts[] | select(.online) | .hostname] | sort | join(" ")'; }
check() {
	compose up --detach
	password=$(compose logs --no-log-prefix password | sed -n 's/^Password: //p' | tail -1)
	token=$(api auth/login -H 'Content-Type: application/json' -d "{\"username\":\"admin\",\"password\":\"$password\"}" | jq -r .session_token)
	for _ in $(seq 1 60); do
		if [ "$(online)" = "cache-1 db-1 web-1" ]; then
			echo "✓ web-1, db-1 and cache-1 are online"
			return 0
		fi
		sleep 1
	done
	echo "✗ online: $(online)" >&2
	return 1
}

check
compose down
check
test "$(api projects/default/hosts -H "Authorization: Bearer $token" | jq '.hosts | length')" = 3
compose down --volumes
test -z "$(left)" || { echo "✗ something is left: $(left)" >&2; exit 1; }
echo "✓ demo smoke test passed, nothing is left"
