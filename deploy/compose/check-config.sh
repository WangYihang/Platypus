#!/usr/bin/env bash
# Validates the Compose files with `docker compose config`: the
# production file (deploy/compose) with each profile, the quick one, the
# demo, and the dev file at the repository root. Needs no Docker daemon. Skips, with a notice,
# when `docker compose` is not installed. Run by `task lint -- docs`.
set -euo pipefail
cd "$(dirname "$0")/../.."

if ! docker compose version >/dev/null 2>&1; then
	echo "compose config check skipped: docker compose is not installed"
	exit 0
fi

check() {
	echo "→ docker compose $*"
	# --env-file /dev/null: a local deploy/compose/.env must not change the result.
	docker compose --env-file /dev/null "$@" config --quiet
}

for f in deploy/compose/docker-compose.yml docker-compose.dev.yml; do
	check -f "$f"
	check -f "$f" --profile observability
done
check -f deploy/compose/docker-compose.yml --profile proxy
check -f deploy/compose/docker-compose.yml -f deploy/compose/postgres.yml
PLATYPUS_EXTERNAL_ADDR=localhost:9443 check -f deploy/compose/quick/compose.yaml
check -f deploy/compose/demo/compose.yaml
PLATYPUS_OBSERVABILITY=1 check -f deploy/compose/docker-compose.yml --profile observability --profile proxy
