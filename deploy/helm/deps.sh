#!/usr/bin/env bash
# Fetches the chart's dependencies (the observability stack) exactly as
# Chart.lock pins them into deploy/helm/platypus/charts/ (gitignored),
# unless they are there already. Helm 3 resolves dependency repositories
# only from its repository config, so a private one under build/helm is
# used and the user's `helm repo list` stays untouched.
set -euo pipefail
cd "$(dirname "$0")/../.."

HELM=${HELM:-helm}
chart=deploy/helm/platypus

missing=0
while read -r name version; do
	[ -f "$chart/charts/$name-$version.tgz" ] || missing=1
done < <(awk '/^- name:/{n=$3} /^  version:/{print n, $2}' "$chart/Chart.lock")
[ "$missing" = 0 ] && exit 0

mkdir -p build/helm
export HELM_REPOSITORY_CONFIG="$PWD/build/helm/repositories.yaml"
export HELM_REPOSITORY_CACHE="$PWD/build/helm/repository"
echo "→ helm dependency build $chart"
"$HELM" repo add prometheus-community https://prometheus-community.github.io/helm-charts --force-update >/dev/null
"$HELM" repo add grafana-community https://grafana-community.github.io/helm-charts --force-update >/dev/null
"$HELM" repo add grafana https://grafana.github.io/helm-charts --force-update >/dev/null
"$HELM" dependency build "$chart" >/dev/null
