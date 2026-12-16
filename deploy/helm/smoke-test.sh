#!/usr/bin/env bash
# Smoke test for the Helm chart: creates a throwaway kind cluster,
# installs deploy/helm/platypus, waits for the server to be ready,
# reaches /readyz and /metrics through its Services, upgrades into the
# Ingress layout (plain HTTP behind it) checking that the generated KEK
# survives and the agent link WebSocket upgrades, and deletes the
# cluster on exit.
#
#   deploy/helm/smoke-test.sh                        server only
#   SMOKE_OBSERVABILITY=1 deploy/helm/smoke-test.sh  with the in-cluster stack
#
# Environment:
#   SMOKE_IMAGE_TAG      load ghcr.io/wangyihang/platypus-server:<tag> from
#                        the local docker into the cluster and use it (e.g.
#                        after `scripts/task image -- server IMAGE_TAG=dev`);
#                        default: the chart's appVersion, pulled by the node
#   SMOKE_IMAGE_REPO     image repository (default ghcr.io/wangyihang/platypus-server)
#   SMOKE_PRELOAD=1      pull every other image the release uses with the
#                        local docker and load it into the node too, for
#                        nodes that cannot pull (proxies, rate limits)
#   SMOKE_NODE_IMAGE     kindest/node image (default: kind's)
#   SMOKE_CLUSTER        cluster name (default platypus-smoke)
#   SMOKE_KEEP=1         leave the cluster running
#   SMOKE_TIMEOUT        seconds to wait for readiness (default 300)
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
chart="$here/platypus"
cluster=${SMOKE_CLUSTER:-platypus-smoke}
ns=platypus
release=platypus
timeout=${SMOKE_TIMEOUT:-300}
repo=${SMOKE_IMAGE_REPO:-ghcr.io/wangyihang/platypus-server}
obs=${SMOKE_OBSERVABILITY:-}
ctx="kind-$cluster"
k() { kubectl --context "$ctx" -n "$ns" "$@"; }

tmp=$(mktemp -d)
pf_pids=()
cleanup() {
	status=$?
	for p in "${pf_pids[@]}"; do kill "$p" 2>/dev/null || true; done
	if [ "$status" -ne 0 ] && kubectl --context "$ctx" get ns "$ns" >/dev/null 2>&1; then
		echo "--- pods" >&2
		k get pods -o wide >&2 || true
		k describe pod "$release-0" 2>/dev/null | tail -30 >&2 || true
		k logs "$release-0" --tail 50 >&2 || true
	fi
	if [ -z "${SMOKE_KEEP:-}" ]; then
		kind delete cluster --name "$cluster" >/dev/null 2>&1 || true
	else
		echo "cluster $cluster kept (kind delete cluster --name $cluster)"
	fi
	rm -rf "$tmp"
	exit "$status"
}
trap cleanup EXIT

"$here/deps.sh"

# restrict_oom_score_adj lets kind run where the host forbids lowering
# oom_score_adj (nested containers, sandboxes); it changes nothing else.
cat >"$tmp/kind.yaml" <<'EOF'
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
containerdConfigPatches:
  - |-
    [plugins."io.containerd.cri.v1.runtime"]
      restrict_oom_score_adj = true
EOF
if ! kind get clusters 2>/dev/null | grep -qx "$cluster"; then
	kind create cluster --name "$cluster" --config "$tmp/kind.yaml" \
		${SMOKE_NODE_IMAGE:+--image "$SMOKE_NODE_IMAGE"} --wait 120s
fi

obs_enabled=false
[ -n "$obs" ] && obs_enabled=true
values=(
	--set "observability.enabled=$obs_enabled"
	# Nothing to download in a throwaway cluster.
	--set-string config.release-url=off
)
if [ -n "${SMOKE_IMAGE_TAG:-}" ]; then
	echo "→ loading $repo:$SMOKE_IMAGE_TAG into the cluster"
	kind load docker-image --name "$cluster" "$repo:$SMOKE_IMAGE_TAG"
	values+=(--set "image.repository=$repo" --set "image.tag=$SMOKE_IMAGE_TAG" --set image.pullPolicy=Never)
fi

if [ -n "${SMOKE_PRELOAD:-}" ]; then
	helm template "$release" "$chart" -n "$ns" "${values[@]}" 2>/dev/null |
		awk '$1 == "image:" || $1 == "-" && $2 == "image:" { print $NF }' | tr -d '"' | sort -u |
		grep -v -x "$repo:${SMOKE_IMAGE_TAG:-}" >"$tmp/images" || true
	platform="linux/$(docker version -f '{{.Server.Arch}}')"
	while read -r img; do
		echo "→ preloading $img"
		docker pull -q --platform "$platform" "$img" >/dev/null
		# Saved for one platform: `kind load docker-image` fails on
		# multi-platform images when only one platform is pulled.
		docker save --platform "$platform" -o "$tmp/image.tar" "$img"
		kind load image-archive --name "$cluster" "$tmp/image.tar" >/dev/null
		rm -f "$tmp/image.tar"
	done <"$tmp/images"
fi

echo "→ helm install $release (observability: ${obs:-off})"
kubectl --context "$ctx" create namespace "$ns" --dry-run=client -o yaml | kubectl --context "$ctx" apply -f - >/dev/null
helm --kube-context "$ctx" upgrade --install "$release" "$chart" -n "$ns" "${values[@]}" \
	--wait --timeout "${timeout}s"

k rollout status "statefulset/$release" --timeout "${timeout}s"
kek_before=$(k get secret "$release-kek" -o jsonpath='{.data.ca\.kek}')

# The image has no shell: probe from the host through port-forwards.
port_forward() {
	local target=$1 ports=$2
	# kubectl itself, not through k(), so that $! is its pid.
	kubectl --context "$ctx" -n "$ns" port-forward "$target" "$ports" >"$tmp/pf-${ports%%:*}.log" 2>&1 &
	pf_pids+=($!)
}
port_forward "svc/$release" 29443:9443
port_forward "pod/$release-0" 29464:9464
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
curl_() { curl --silent --show-error --fail --noproxy '*' "$@"; }
retry "/readyz on the Service (server TLS)" '"status":"ok"' curl_ --insecure https://127.0.0.1:29443/readyz
retry "/readyz on the ops port" '"database":{"status":"ok"}' curl_ http://127.0.0.1:29464/readyz
retry "/metrics on the ops port" 'platypus_build_info' curl_ http://127.0.0.1:29464/metrics

# Upgrade into the Ingress layout: one hostname, TLS on the Ingress, the
# server on plain HTTP (no controller is installed; the API server still
# validates the Ingress). The generated KEK must survive the upgrade.
echo "→ helm upgrade to the Ingress layout (the KEK must survive)"
helm --kube-context "$ctx" upgrade "$release" "$chart" -n "$ns" "${values[@]}" \
	--set hostname=platypus.example.test --set ingress.enabled=true \
	--wait --timeout "${timeout}s" >/dev/null
k rollout status "statefulset/$release" --timeout "${timeout}s"
kek_after=$(k get secret "$release-kek" -o jsonpath='{.data.ca\.kek}')
if [ -z "$kek_before" ] || [ "$kek_before" != "$kek_after" ]; then
	echo "✗ the KEK changed on upgrade" >&2
	exit 1
fi
echo "✓ KEK unchanged after upgrade"
k get ingress "$release" >/dev/null
for p in "${pf_pids[@]}"; do kill "$p" 2>/dev/null || true; done
pf_pids=()
port_forward "svc/$release" 29080:9443
retry "/readyz on the Service (plain HTTP behind the Ingress)" '"status":"ok"' curl_ http://127.0.0.1:29080/readyz
# The agent link is a WebSocket on the same port; the Noise handshake
# follows the upgrade.
# curl waits on the open WebSocket until --max-time; only the headers count.
ws_upgrade() {
	curl --silent --noproxy '*' --include --http1.1 --max-time 3 \
		-H 'Connection: Upgrade' -H 'Upgrade: websocket' -H 'Sec-WebSocket-Version: 13' \
		-H 'Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==' -H 'Sec-WebSocket-Protocol: ptps-link-v3' \
		-H 'Host: platypus.example.test' http://127.0.0.1:29080/api/v1/agent/link || true
}
retry "agent link WebSocket upgrade (ptps-link-v3)" 'Sec-Websocket-Protocol: ptps-link-v3' ws_upgrade

if [ -n "$obs" ]; then
	for c in prometheus-server grafana; do
		k rollout status "deployment/$release-$c" --timeout "${timeout}s"
	done
	port_forward "svc/$release-prometheus-server" 29090:80
	port_forward "svc/$release-grafana" 23000:80
	pw=$(k get secret "$release-grafana" -o jsonpath='{.data.admin-password}' | base64 -d)
	retry "Prometheus scrapes the server" '"health":"up"' \
		curl_ 'http://127.0.0.1:29090/api/v1/targets?scrapePool=platypus-server'
	retry "alert rules loaded" 'PlatypusServerDown' curl_ http://127.0.0.1:29090/api/v1/rules
	retry "Grafana datasources provisioned" '"uid":"pyroscope"' curl_ -u "admin:$pw" http://127.0.0.1:23000/api/datasources
	retry "Grafana dashboards provisioned" '"uid":"platypus-server"' curl_ -u "admin:$pw" 'http://127.0.0.1:23000/api/search?tag=platypus'
fi

echo "✓ helm smoke test passed${obs:+ (observability)}"
