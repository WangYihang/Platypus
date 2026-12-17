#!/usr/bin/env bash
# Checks the Helm chart (deploy/helm/platypus), run by `task lint -- docs`:
#   1. the chart's copies of deploy/grafana are current (sync-grafana.sh --check)
#   2. dependencies from Chart.lock (`helm dependency build`, cached in
#      deploy/helm/platypus/charts/, which is gitignored)
#   3. `helm lint` and `helm template` (values.schema.json applies) with the
#      default values and every ci/*-values.yaml
#   4. deploy/kustomize/base/platypus.yaml matches `helm template`
# Skips 2-4, with a notice, when helm is not installed. Set HELM to use
# another binary.
set -euo pipefail
cd "$(dirname "$0")/../.."

chart=deploy/helm/platypus
deploy/helm/sync-grafana.sh --check

HELM=${HELM:-helm}
if ! command -v "$HELM" >/dev/null 2>&1; then
	echo "helm chart check skipped: helm is not installed (https://helm.sh/docs/intro/install/)"
	exit 0
fi

deploy/helm/deps.sh
work=build/helm
mkdir -p "$work"

# Dependency charts print coalescing notices about their own defaults.
quiet() { grep -v -e 'level=INFO' -e '^coalesce.go' || true; }

cases=("")
for f in "$chart"/ci/*-values.yaml; do
	cases+=("$f")
done
for f in "${cases[@]}"; do
	args=()
	[ -n "$f" ] && args=(-f "$f")
	echo "→ helm lint/template ${f:-(default values)}"
	if ! out=$("$HELM" lint --strict "$chart" "${args[@]}" 2>&1); then
		quiet <<<"$out" >&2
		exit 1
	fi
	"$HELM" template platypus "$chart" --namespace platypus "${args[@]}" 2> >(quiet >&2) >"$work/rendered.yaml"
done

# Things the schema and templates must refuse.
refuse() {
	local what=$1
	shift
	if "$HELM" template platypus "$chart" "$@" >/dev/null 2>&1; then
		echo "helm template accepted $what" >&2
		exit 1
	fi
}
refuse "replicaCount=2 on SQLite and local storage" --set replicaCount=2
refuse "replicaCount=2 on local storage" --set replicaCount=2 --set secrets.databaseUrl=postgres://u:p@db/platypus
refuse "replicaCount=2 on SQLite" --set replicaCount=2 --set objectStorage.backend=s3
refuse "replicaCount=0" --set replicaCount=0
refuse "an unknown value" --set observability.typo=1
refuse "an Ingress without hostname" --set ingress.enabled=true
refuse "a termination grace shorter than the drain" --set terminationGracePeriodSeconds=30

deploy/kustomize/render.sh --check
echo "✓ helm chart checks passed"
