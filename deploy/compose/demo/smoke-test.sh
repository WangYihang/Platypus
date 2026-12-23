#!/usr/bin/env bash
# Smoke test for the demo in this folder: starts it under a throwaway name,
# signs in with the password it made, waits until the three hosts are online,
# scans them for the invented mistakes, does all of it a second time to see that
# the hosts come back once each with the same mistakes, and removes everything.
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
# Runs both scans on a host and fails unless each finding given as "title: place"
# is among the results. Shortly after a host came online its scans fail (in
# v2.0.0-rc.1: are empty), because the plugins that do them are still being
# installed: hence the retries.
finds() {
	local host=$1 id found missing
	shift
	id=$(api projects/default/hosts -H "Authorization: Bearer $token" | jq -r --arg host "$host" '.hosts[] | select(.hostname == $host) | .id')
	for _ in $(seq 1 20); do
		found=$(for scan in security-scan config-audit; do
			api "projects/default/hosts/$id/$scan" -X POST -H "Authorization: Bearer $token" -H 'Content-Type: application/json' -d '{}' |
				jq -r '(.findings // .leaks // [])[] | "\(.title): \(.evidence // .location)"' || true
		done)
		missing=$(for wanted in "$@"; do grep -qF -- "$wanted" <<<"$found" || echo "$wanted"; done)
		if [ -z "$missing" ]; then
			echo "✓ $host: $# expected findings"
			return 0
		fi
		sleep 2
	done
	printf '✗ %s, not found:\n%s\nfound:\n%s\n' "$host" "$missing" "$found" >&2
	return 1
}
mistakes() {
	finds web-1 \
		'SSH server allows root login: ' \
		'SSH server allows password authentication: ' \
		'Generic API key assignment: /srv/shop/.env' \
		'URL with embedded basic-auth credentials: /srv/shop/.env' \
		'Web app config file is world-readable: /srv/shop/.env' \
		'Generic secret assignment: /srv/shop/settings.py' \
		'Credential file is world-readable: /root/.netrc' \
		'Unencrypted SSH private key on disk: /root/.ssh/deploy_key' \
		'SSH private key is world-readable: /root/.ssh/deploy_key' \
		'Inline MySQL password on command line: /root/.bash_history' \
		'Secret exported into shell environment: /root/.bash_history' \
		'Inline HTTP Basic auth in curl: /root/.bash_history'
	finds db-1 \
		'Unexpected setuid binary: /usr/local/bin/backup-now' \
		'PostgreSQL accepts trust authentication from a network client: ' \
		'URL with embedded basic-auth credentials: pid=' \
		'Secret exported into shell environment: /root/.bash_history'
	finds cache-1 \
		'World-writable directory on PATH: /usr/local/bin' \
		'SSH server allows empty passwords: ' \
		'SSH server allows root login: ' \
		'Redis accepts unauthenticated connections: ' \
		'Redis protected-mode is disabled: ' \
		'authorized_keys entry has no restrictions: /home/deploy/'
}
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
mistakes
compose down
check
mistakes
test "$(api projects/default/hosts -H "Authorization: Bearer $token" | jq '.hosts | length')" = 3
compose down --volumes
test -z "$(left)" || { echo "✗ something is left: $(left)" >&2; exit 1; }
echo "✓ demo smoke test passed, nothing is left"
