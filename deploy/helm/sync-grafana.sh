#!/usr/bin/env bash
# Copies the shared Grafana dashboards and datasource provisioning
# (deploy/grafana, also used by deploy/compose) into the Helm chart,
# which cannot read files outside its own directory.
#
#   deploy/helm/sync-grafana.sh           copy (task gen -- helm)
#   deploy/helm/sync-grafana.sh --check   fail if the chart's copies drifted
#                                         (task lint -- docs)
set -euo pipefail
cd "$(dirname "$0")/../.."

src=deploy/grafana
dst=deploy/helm/platypus/files/grafana
files=(provisioning/datasources/platypus.yaml)
for f in "$src"/dashboards/*.json; do
	files+=("dashboards/$(basename "$f")")
done

if [ "${1:-}" = "--check" ]; then
	status=0
	for f in "${files[@]}"; do
		if ! cmp -s "$src/$f" "$dst/$f"; then
			echo "$dst/$f differs from $src/$f: run scripts/task gen -- helm and commit the result" >&2
			status=1
		fi
	done
	# A dashboard removed from deploy/grafana must leave the chart too.
	for f in "$dst"/dashboards/*.json; do
		[ -e "$f" ] || continue
		if [ ! -e "$src/dashboards/$(basename "$f")" ]; then
			echo "$f has no source in $src/dashboards: run scripts/task gen -- helm" >&2
			status=1
		fi
	done
	[ "$status" = 0 ] && echo "✓ chart Grafana files match deploy/grafana"
	exit "$status"
fi

rm -rf "$dst"
for f in "${files[@]}"; do
	mkdir -p "$(dirname "$dst/$f")"
	cp "$src/$f" "$dst/$f"
done
echo "copied ${#files[@]} files into $dst"
