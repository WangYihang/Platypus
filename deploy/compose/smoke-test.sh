#!/usr/bin/env bash
# Smoke test for deploy/compose/docker-compose.yml: brings the stack up
# under a throwaway project name, waits for the server's healthcheck,
# reaches /readyz through the published port and, with the
# observability profile, checks that Prometheus scrapes the server and
# that traces, logs and profiles arrive. Removes everything (volumes
# included) on exit.
#
#   deploy/compose/smoke-test.sh                       # server only
#   SMOKE_PROFILES=observability deploy/compose/smoke-test.sh
#   SMOKE_POSTGRES=1 deploy/compose/smoke-test.sh      # with postgres.yml
#
# The image is the one docker-compose.yml names; set PLATYPUS_IMAGE and
# PLATYPUS_VERSION to test a local build, e.g. after
# `scripts/task image -- server IMAGE_TAG=dev`:
#   PLATYPUS_IMAGE=ghcr.io/wangyihang/platypus-server PLATYPUS_VERSION=dev deploy/compose/smoke-test.sh
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
project=${SMOKE_PROJECT:-platypus-smoke}
port=${SMOKE_PORT:-29443}
profiles=${SMOKE_PROFILES:-}

tmp=$(mktemp -d)
compose() {
	docker compose -p "$project" -f "$here/docker-compose.yml" ${SMOKE_POSTGRES:+-f "$here/postgres.yml"} --env-file /dev/null "$@"
}
cleanup() {
	status=$?
	if [ "$status" -ne 0 ]; then
		compose logs --tail 50 || true
	fi
	compose down --volumes --remove-orphans >/dev/null 2>&1 || true
	rm -rf "$tmp"
	exit "$status"
}
trap cleanup EXIT

# A throwaway KEK the server (uid 65532) can read.
openssl rand -hex 32 >"$tmp/ca.kek"
chmod 0444 "$tmp/ca.kek"

echo "postgres://platypus:$(openssl rand -hex 32)@postgres:5432/platypus?sslmode=disable" >"$tmp/database-url"
chmod 0444 "$tmp/database-url"

export PLATYPUS_CA_KEK_SECRET="$tmp/ca.kek" PLATYPUS_DATABASE_URL_SECRET="$tmp/database-url"
export PLATYPUS_BIND=127.0.0.1 PLATYPUS_PORT="$port"
export PLATYPUS_EXTERNAL_ADDR="localhost:$port"
export GRAFANA_PORT=${SMOKE_GRAFANA_PORT:-33000}
export COMPOSE_PROFILES="$profiles"
case ",$profiles," in
*,observability,*) export PLATYPUS_OBSERVABILITY=1 ;;
esac

compose up --detach --wait --wait-timeout "${SMOKE_TIMEOUT:-180}"

echo "→ /readyz on 127.0.0.1:$port"
curl --silent --show-error --fail --insecure --noproxy '*' "https://127.0.0.1:$port/readyz"
echo

if [ -n "${SMOKE_POSTGRES:-}" ]; then
	hosts=$(compose exec -T postgres psql -U platypus -Atc 'SELECT COUNT(*) FROM hosts')
	echo "✓ the server uses PostgreSQL ($hosts hosts)"
fi

case ",$profiles," in
*,observability,*) ;;
*)
	echo "✓ compose smoke test passed"
	exit 0
	;;
esac

# A few API requests make spans and log lines (401s are fine).
for _ in 1 2 3 4 5; do
	curl --silent --insecure --noproxy '*' -o /dev/null "https://127.0.0.1:$port/api/v1/projects" || true
done

# wget runs inside the containers: nothing but Grafana is published.
in_grafana() { compose exec -T grafana wget -qO- "$@"; }
retry() {
	local what=$1 want=$2
	shift 2
	for _ in $(seq 1 30); do
		if out=$("$@" 2>/dev/null) && grep -q -- "$want" <<<"$out"; then
			echo "✓ $what"
			return 0
		fi
		sleep 2
	done
	echo "✗ $what: no '$want' in: ${out:-<nothing>}" >&2
	return 1
}

retry "Prometheus scrapes the server" '"health":"up"' \
	compose exec -T prometheus wget -qO- 'http://localhost:9090/api/v1/targets?scrapePool=platypus-server'
retry "Grafana datasources provisioned" '"uid":"pyroscope"' in_grafana "http://admin:admin@localhost:3000/api/datasources"
retry "Grafana dashboards provisioned" '"uid":"platypus-server"' in_grafana "http://admin:admin@localhost:3000/api/search?tag=platypus"
retry "traces in Tempo" '"rootServiceName":"platypus-server"' in_grafana "http://tempo:3200/api/search?limit=5"
retry "logs in Loki" 'platypus-server' in_grafana "http://loki:3100/loki/api/v1/label/service_name/values"
retry "profiles in Pyroscope" 'platypus-server' in_grafana --header "Content-Type: application/json" \
	--post-data '{"name":"service_name"}' "http://pyroscope:4040/querier.v1.QuerierService/LabelValues"
echo "✓ compose smoke test passed (observability)"
