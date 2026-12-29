# Deploying on Kubernetes

The Helm chart `deploy/helm/platypus` runs `platypus-server` as a
StatefulSet with its data on a PersistentVolumeClaim: one replica by
default, or [several](#several-replicas) with PostgreSQL and S3.
By default it also runs an in-cluster observability stack (Prometheus,
Grafana, Loki, Tempo, Pyroscope) wired to the server. Each release
publishes the chart to `oci://ghcr.io/wangyihang/charts/platypus`, with
the server's version minus the `v`.

| Object | Purpose |
|---|---|
| StatefulSet `<release>` (`replicaCount`, 1 by default) | the server; data dir on the PVC `data-<release>-<n>` |
| Service `<release>-replicas` (headless, with several replicas) | the replica-to-replica channel on 9444, cluster-internal only |
| Secret `<release>-replica` (with several replicas, unless `cluster.existingSecret`) | the shared replica secret |
| Service `<release>` | Web UI, API, install scripts and agent links (port 9443) |
| Service `<release>-ops` (headless) | `/metrics`, `/debug/pprof/`, `/livez`, `/readyz` on 9464, cluster-internal only |
| Ingress or HTTPRoute (optional) | the one public hostname, TLS terminated there |
| Secret `<release>-kek` (unless `kek.existingSecret`) | the CA key-encryption-key |
| ConfigMap `<release>-config` | the server's YAML config file (`config:` values) |
| NetworkPolicy, ServiceAccount (no API token), PDB (optional; always with several replicas) | |
| ServiceMonitor, PrometheusRule (optional) | for the Prometheus Operator |
| ConfigMaps `<release>-dashboard-*`, `<release>-grafana-datasources` | dashboards and datasources for a Grafana sidecar |
| `prometheus`, `grafana`, `loki`, `tempo`, `pyroscope` dependencies | the observability stack (`observability.enabled`) |

With the default SQLite database and local object storage the chart
runs exactly one server. `replicaCount > 1` needs PostgreSQL and S3;
the schema and templates refuse it otherwise.

* [Install](#install)
* [Values](#values)
* [Exposing the server](#exposing-the-server): Ingress, cert-manager, Gateway API, LoadBalancer
* [The KEK and other secrets](#the-kek-and-other-secrets)
* [Several replicas](#several-replicas)
* [Upgrading](#upgrading)
* [Backup and restore](#backup-and-restore)
* [Observability](#observability)
* [Argo CD](#argo-cd)
* [Without Helm: kustomize](#without-helm-kustomize)
* [Working on the chart](#working-on-the-chart)

## Install

You need:

* Kubernetes 1.27 or later;
* a default StorageClass (or set `persistence.storageClass`);
* Helm 3.8 or later (for OCI support);
* to reach the server from outside, an Ingress controller or a Gateway
  API implementation. cert-manager is optional.

1. The KEK. Create it yourself and keep a copy somewhere safe, away
   from the data volume backups. (The chart can also generate it: see
   [the KEK and other secrets](#the-kek-and-other-secrets).)

   ```bash
   kubectl create namespace platypus
   kubectl -n platypus create secret generic platypus-kek \
     --from-literal=ca.kek="$(openssl rand -hex 32)"
   ```

2. Values. The one setting that matters is the public hostname that
   agents and browsers use:

   ```yaml
   # platypus-values.yaml
   hostname: platypus.example.com
   ingress:
     enabled: true
     className: nginx          # or traefik, ...
     certManager:
       issuer: letsencrypt     # a ClusterIssuer you already have; omit to bring your own TLS Secret
   kek:
     existingSecret: platypus-kek
   ```

3. Install and wait until it is ready:

   ```bash
   helm install platypus oci://ghcr.io/wangyihang/charts/platypus \
     --version 2.12.0 -n platypus -f platypus-values.yaml
   kubectl -n platypus rollout status statefulset/platypus
   ```

   Without access to that registry, download the same chart from the release (from
   v2.1.0 on), `platypus-<version>.tgz`, and give its path in place of `oci://…`
   and `--version`; the images then have to come from a registry of yours.

4. Create the first admin. Open `https://<hostname>/` and paste the
   one-time secret. The image has no shell, so read the file through an
   ephemeral container that shares the server's process namespace:

   ```bash
   kubectl -n platypus debug -q -i platypus-0 --image=busybox:1.37 \
     --target=platypus --profile=restricted -- cat /proc/1/root/app/data/bootstrap.secret
   ```

   The file is removed once an admin exists.

`helm status platypus -n platypus` repeats these hints. Logs are JSON
on stdout: `kubectl -n platypus logs -f platypus-0`.

## Values

`values.yaml` documents every value. `values.schema.json` rejects
unknown keys and wrong types. The main values:

| Value | Default | Meaning |
|---|---|---|
| `hostname` | | Public hostname of the Web UI, API and agent links. The Ingress or HTTPRoute uses it. |
| `externalAddr` | `<hostname>:443` | `host:port` agents dial (`--external-addr`). It appears in every install command. Without `hostname`, it is the in-cluster Service name. |
| `agentHostnames` | `[]` | Other names agents may dial (`--agent-hostname`). |
| `image.repository`, `image.tag`, `image.digest` | `ghcr.io/wangyihang/platypus-server`, the chart's `appVersion` | |
| `server.listenPlain` | `auto` | Plain HTTP behind an Ingress or HTTPRoute, the server's own TLS otherwise. See [TLS termination](#tls-termination). |
| `server.trustedProxies` | `auto` | Proxies whose `X-Forwarded-For` names the client (`--trusted-proxy`). See [Client addresses](#client-addresses). |
| `config` | `{log-level: info}` | The server's [config file](configuration.md), e.g. `plugin-index`, `release-url`, `llm-base-url`. |
| `kek.existingSecret`, `kek.secretKey` | `""`, `ca.kek` | The KEK Secret. |
| `secrets.existingSecret`, `secrets.llmApiKey`, `secrets.pyroscopePassword` | | Other secret settings. |
| `objectStorage.backend`, `objectStorage.s3.*`, `objectStorage.presignTTL` | `local` | Keep recordings, agent binaries and plugin artefacts in an S3-compatible bucket; credentials from `objectStorage.s3.existingSecret` or the pod's AWS role. See [object storage](object-storage.md). |
| `persistence.size`, `.storageClass`, `.existingClaim` | `10Gi` | The data volume. Its claim is kept when the StatefulSet is deleted (`persistence.retentionPolicy`). |
| `service.type` | `ClusterIP` | `LoadBalancer` exposes the server directly. |
| `service.stun` | `false` | Open the port for UDP too, where agents learn their [public address](hosts.md#the-public-address). For `NodePort`, and for `LoadBalancer` if yours takes TCP and UDP in one Service; set `service.externalTrafficPolicy: Local` with it, or the server may see a node instead of the host. An Ingress carries no UDP. |
| `ingress.*`, `httpRoute.*` | off | See [Exposing the server](#exposing-the-server). |
| `resources` | 100m CPU and 256Mi requested, 2Gi memory limit | Enough for 1,000 hosts. With 5,000 the server took up to 2.3 GB, so set `resources.limits.memory` higher, for example `4Gi`. See [performance](performance.md#5000-hosts). |
| `networkPolicy.enabled` | `true` | The main port is open to anyone, or to `networkPolicy.ingressFrom`. The ops port is open to this namespace and to `networkPolicy.metricsFrom`. Egress is open unless `networkPolicy.egress` is set. |
| `replicaCount`, `cluster.*` | `1` | See [Several replicas](#several-replicas). |
| `server.shutdownGraceSeconds`, `server.preStopDelaySeconds`, `terminationGracePeriodSeconds` | `20`, `5`, `45` | Graceful shutdown: the preStop sleep, then the drain grace (`--shutdown-grace`). The chart refuses a termination grace below preStop + grace + 15 s. See [upgrading](upgrading.md#kubernetes). |
| `rollout.partition` | `0` | StatefulSet `rollingUpdate.partition`: only pods with an ordinal at or above it are updated, for a canary. |
| `podDisruptionBudget.enabled` | `false` | With one replica, `minAvailable: 1` makes node drains wait until you delete the pod yourself. With several replicas a PDB with `maxUnavailable` (1) is always rendered. |
| `metrics.serviceMonitor.enabled`, `metrics.prometheusRule.enabled` | `false` | For the Prometheus Operator. |
| `observability.enabled` | `true` | The in-cluster stack. See [Observability](#observability). |
| `server.env`, `server.envFrom`, `server.extraArgs` | | Anything else. `server.env` entries win over the chart's. |

The pod runs as uid/gid 65532 with a read-only root filesystem. Only
`/app/data` and a 64 MiB `/tmp` are writable. It has no capabilities,
no privilege escalation, no service account token, and uses the
RuntimeDefault seccomp profile.

The probes use the ops port:

* `startupProbe` on `/livez` allows 30 minutes for migrations;
* `livenessProbe` on `/livez`;
* `readinessProbe` on `/readyz`, which checks the database, the
  migrations, the data dir and, with S3, the bucket (see
  [observability](observability.md#probe-contract)).

The chart sets some settings itself, as environment variables:
`PLATYPUS_LISTEN`, `PLATYPUS_LISTEN_PLAIN`, `PLATYPUS_METRICS_LISTEN`,
`PLATYPUS_DATA_DIR`, `PLATYPUS_EXTERNAL_ADDR`,
`PLATYPUS_AGENT_HOSTNAMES`, `PLATYPUS_CA_KEK_FILE` and the telemetry
endpoints. Environment variables win over the `config` file.

## Exposing the server

Agents and browsers use the same HTTPS hostname. The agent link is a
WebSocket on `/api/v1/agent/link` (subprotocol `ptps-link-v3`). Inside
it runs a Noise session, authenticated by the server key that agents
pin at install ([agent links](agent-link.md)). Any TLS-terminating
Ingress, Gateway or load balancer can sit in front, because it sees
only Noise ciphertext. One hostname, one ordinary Ingress and one
certificate are enough: no TLS passthrough and no second port.

Agents dial `externalAddr`, which defaults to `<hostname>:443`. The
server refuses link handshakes for any name it does not know; add
aliases to `agentHostnames` or in the settings of the server. If you
change the address later, see
[The server gets a new address](agent-link.md#the-server-gets-a-new-address).

### TLS termination

With `ingress.enabled` or `httpRoute.enabled`, the server runs with
`--listen-plain` (`server.listenPlain: auto`). The Ingress terminates
TLS and talks plain HTTP to the pod. This is the simplest setup and
works the same with every controller.

* Agent links and enrollment stay end-to-end encrypted.
* To limit who can reach the plain port inside the cluster, set
  `networkPolicy.ingressFrom` to your controller's namespace.

To keep the server's own TLS behind the Ingress instead (re-encrypt),
set `server.listenPlain: false`. Then tell the controller that the
backend speaks HTTPS and that it should not verify the certificate
(the server's own project CA issues it):

* ingress-nginx: `nginx.ingress.kubernetes.io/backend-protocol: HTTPS`.
* Traefik: picks HTTPS for a Service port named `https`, which is what
  the chart names it. It also needs a ServersTransport with
  `insecureSkipVerify`, or the CA.
* Gateway API: a BackendTLSPolicy.

### Client addresses

The server records the client's address in the audit log and keys its
login throttle on it. It reads `X-Forwarded-For` only from the proxies
`--trusted-proxy` names, and ignores it from anyone else. With
`server.trustedProxies: auto` the chart trusts the private address
ranges (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`,
`100.64.0.0/10`, `fc00::/7`) when the Ingress or HTTPRoute is enabled,
because the controller connects from a pod or node address, and no
proxy otherwise. Any pod in a trusted range can claim any client
address, so narrow the list to your controller's pod range where you
know it, and keep `networkPolicy.ingressFrom` to the controller's
namespace:

```yaml
server:
  trustedProxies: [10.42.0.0/16]
```

`[]` trusts no proxy: every request then appears to come from the
controller.

### Browser headers

The server sets its own `Content-Security-Policy` (scripts from the
server only, no framing), `X-Frame-Options: DENY`,
`X-Content-Type-Options: nosniff`, `Referrer-Policy: same-origin` and
`Cross-Origin-Opener-Policy: same-origin` on every response, and serves files read from hosts as downloads
(`Content-Disposition: attachment`). Let the proxy pass them through;
a second, stricter policy added by the proxy applies on top and can
break the web UI.

### ingress-nginx

```yaml
hostname: platypus.example.com
ingress:
  enabled: true
  className: nginx
  certManager: {issuer: letsencrypt}
```

ingress-nginx closes proxied connections that are idle for 60 s. The
chart's default `ingress.annotations` set `proxy-read-timeout` and
`proxy-send-timeout` to an hour, for file transfers that wait for a host.
They also allow request bodies of up to 256 MiB. Agent links, terminals,
forwarded ports and live updates send something at least once a minute, so
WebSockets need no longer timeout and no other setting.

### Traefik

```yaml
hostname: platypus.example.com
ingress:
  enabled: true
  className: traefik
  annotations: {}            # the nginx defaults are harmless but unused
  certManager: {issuer: letsencrypt}
```

Traefik proxies WebSockets with its defaults; no annotation is needed.
To use Traefik's own ACME resolver instead of cert-manager:

* leave `certManager.issuer` empty;
* set `ingress.tls.enabled: false`;
* add the annotations
  `traefik.ingress.kubernetes.io/router.tls.certresolver: <resolver>`
  and `traefik.ingress.kubernetes.io/router.entrypoints: websecure`.

### cert-manager

`ingress.certManager.issuer` adds `cert-manager.io/cluster-issuer` to
the Ingress, or `cert-manager.io/issuer` with `issuerKind: Issuer`.
cert-manager then fills the TLS Secret `<release>-tls`
(`ingress.tls.secretName`). A Let's Encrypt ClusterIssuer, created
once per cluster:

```yaml
apiVersion: cert-manager.io/v1
kind: ClusterIssuer
metadata:
  name: letsencrypt
spec:
  acme:
    server: https://acme-v02.api.letsencrypt.org/directory
    email: admin@example.com
    privateKeySecretRef: {name: letsencrypt-account}
    solvers:
      - http01: {ingress: {ingressClassName: nginx}}
```

Without cert-manager, create the Secret yourself
(`kubectl create secret tls platypus-tls --cert=... --key=...`) and set
`ingress.tls.secretName: platypus-tls`.

### Gateway API

```yaml
hostname: platypus.example.com
httpRoute:
  enabled: true
  parentRefs:
    - {name: public, namespace: gateway-system, sectionName: https}
```

The chart creates only the HTTPRoute. TLS terminates on the HTTPS
listener of a Gateway that you manage. cert-manager can fill the
Gateway's Secret when the Gateway carries
`cert-manager.io/cluster-issuer` and cert-manager's Gateway API support
is turned on. Envoy Gateway, Cilium, Istio and the other
implementations pass WebSocket upgrades by default. If yours sets a
request or idle timeout, raise it above a minute.

### LoadBalancer

Without an Ingress, the server keeps its own TLS: a certificate issued
by its project CA, which install commands tell agents to trust. A
LoadBalancer Service can then expose it directly:

```yaml
service:
  type: LoadBalancer
  loadBalancerSourceRanges: [203.0.113.0/24]
externalAddr: platypus.example.com:9443   # the name or IP of the load balancer
```

The ops port is never part of this Service.

## The KEK and other secrets

The KEK encrypts every project CA private key:

* if you lose it, every enrolled agent has to be reinstalled;
* whoever holds it and a copy of the data volume can decrypt the CA
  keys.

So the chart never generates it in a template that is rendered again
on each upgrade. There are two ways to provide it:

* **`kek.existingSecret`**. Recommended, and required with Argo CD,
  Flux in `helm template` mode, kustomize, or any other tool that
  renders without a cluster. You create the Secret by hand or with
  Sealed Secrets, External Secrets or SOPS. The chart only mounts it.
* **Generated once.** Without `kek.existingSecret`, `helm install`
  creates `<release>-kek` with 32 random bytes. After that:
  * on upgrades, the chart reads the key back with `lookup` and renders
    the same value;
  * the Secret is `immutable`, so an accidental rewrite fails instead
    of replacing the key;
  * it carries `helm.sh/resource-policy: keep`, so `helm uninstall`
    leaves it behind, and a reinstall under the same release name picks
    it up again;
  * if the Secret has disappeared, `helm upgrade` stops with an error
    instead of generating a new key;
  * deleting the namespace still deletes it, so back it up.

  `lookup` sees nothing under `helm template` and `--dry-run`. GitOps
  tools render that way, so they would get a new key on every sync:
  that is why they need `kek.existingSecret`.

The KEK is mounted read-only at `/run/secrets/platypus-kek/ca.kek`
(`PLATYPUS_CA_KEK_FILE`). Only the server's group can read it.

The LLM API key (recording summaries) and the Pyroscope password work
the same way. Either:

* `secrets.existingSecret` names a Secret with the keys `llm-api-key`
  and/or `pyroscope-password` (missing keys are skipped), or
* `secrets.llmApiKey` and `secrets.pyroscopePassword` put them into
  `<release>-secrets`.

For anything else, use `server.env` with `valueFrom`.

## Several replicas

Several replicas share one PostgreSQL database and one S3 bucket. The chart brings neither; the guide to the
database says which [settings](database.md#settings-of-postgresql) PostgreSQL should have. Agents
and browsers can reach any replica through the Service. A request for an
agent held by another replica is forwarded to it over an internal,
encrypted channel. Revocations and live events reach every replica, and
one elected replica runs the background jobs. The design, its limits
and its metrics are in [multi-replica](design/multi-replica.md).

```yaml
replicaCount: 3
secrets:
  existingSecret: platypus-secrets   # with a database-url key (postgres://…)
objectStorage:
  backend: s3
  s3: {endpoint: …, bucket: …, existingSecret: platypus-s3}
cluster:
  # Optional: a Secret you manage with a replica-secret key of at least
  # 32 characters. Without it the chart creates <release>-replica once.
  existingSecret: platypus-replica
```

The chart then:

* sets `PLATYPUS_CLUSTER`, uses the pod name as the replica id, and
  listens on and advertises the pod IP on `cluster.port` (9444);
* adds the headless Service `<release>-replicas`, plus a NetworkPolicy
  rule that admits only the other replicas to that port. The port is
  never on the main Service, so `service.type: LoadBalancer` does not
  expose it. Keep `networkPolicy.enabled` on, or restrict the port
  some other way: anyone who reaches it only needs the replica secret;
* renders a PodDisruptionBudget with `maxUnavailable: 1`.

`helm template` fails if `replicaCount > 1` (or `cluster.enabled`) is
set with SQLite, local object storage or `persistence.existingClaim`.
The server itself also refuses to start with `--cluster` on SQLite or
local storage.

The workload stays a StatefulSet:

* each replica keeps a stable id across restarts, so it reclaims its own
  rows at once;
* each replica has its own volume for the recording spool;
* ordered rollouts replace one replica at a time.

On SIGTERM a replica drains: `/readyz` fails at once, it stops accepting
agent links, hands the leader role over, and hands its agents over to
the others (each link once its open requests, commands and transfers finished), while in-flight
requests get up to `server.shutdownGraceSeconds` to finish. Replacing
the replicas one at a time is therefore a rolling upgrade with no
downtime ([upgrading](upgrading.md#kubernetes)), except
[to v2.8.0](upgrading.md#from-v220-to-v280) and
[to v2.9.0](upgrading.md#from-v280-to-v290).

To go from one replica to several:

1. Move to PostgreSQL and S3 with one replica.
2. Optionally set `cluster.enabled: true`.
3. Raise `replicaCount`.

Agents need no change.

## Upgrading

1. Read the [changelog](../CHANGELOG.md), and
   [back up](#backup-and-restore) the volume and the KEK. With several
   replicas, stop them all before [v2.8.0](upgrading.md#from-v220-to-v280) and
   before [v2.9.0](upgrading.md#from-v280-to-v290), and only then back up.
2. Upgrade to the chart of the new release. Its default image is that
   release:

   ```bash
   helm upgrade platypus oci://ghcr.io/wangyihang/charts/platypus \
     --version <new> -n platypus -f platypus-values.yaml
   kubectl -n platypus rollout status statefulset/platypus
   ```

The StatefulSet replaces the pod. With one server, there is a short
outage while the new pod starts (typically 10 to 30 s). With several
replicas the pods are replaced one at a time, highest ordinal first,
with no downtime: each pod leaves the Service during its preStop sleep,
drains on SIGTERM and hands its agents to the replicas still running,
and the next pod goes only once its successor is Ready. Migrations run
at start, exactly once (the first new pod takes the database lock), and
`/readyz` fails until they finish; the startup probe allows 30
minutes. The old pods keep running on the migrated schema. Agents
reconnect on their own.

The settings involved (`server.shutdownGraceSeconds`,
`server.preStopDelaySeconds`, `terminationGracePeriodSeconds`,
`rollout.partition` for a canary) and the rules that make two versions
coexist are in [upgrading](upgrading.md).

How to go back to an older version is there too. Always make the backup first.

## Backup and restore

The backup is one encrypted file with the data and the KEK, made while the server
runs. Write the password into the file `password` and keep it: without it
the backup is worthless. [More about backups](backup.md).

```bash
kubectl -n platypus exec -i platypus-0 -- \
  platypus-server backup --password-file /dev/stdin < password > platypus.tar.gz.age
```

A VolumeSnapshot of `data-platypus-0` works as well. It does not have the KEK:

```bash
kubectl -n platypus get secret platypus-kek -o jsonpath='{.data.ca\.kek}' | base64 -d > ca.kek
```

**To restore into a new cluster**, take the KEK out of the backup for the Secret in step 1 of
[the installation](#install), and install the chart:

```bash
age -d platypus.tar.gz.age | tar xzO keys/ca.kek > ca.kek
kubectl -n platypus create secret generic platypus-kek --from-file=ca.kek
```

Then, and also in the old cluster, stop the server and let a pod with its
volume read the backup:

```bash
image=ghcr.io/wangyihang/platypus-server:<version>
kubectl -n platypus create secret generic platypus-backup --from-file=password
kubectl -n platypus scale statefulset/platypus --replicas=0
kubectl -n platypus wait --for=delete pod/platypus-0
kubectl -n platypus run platypus-restore -i --rm --restart=Never --image="$image" --overrides='
  {"apiVersion": "v1", "spec": {
     "securityContext": {"runAsUser": 65532, "runAsGroup": 65532, "fsGroup": 65532},
     "volumes": [{"name": "data", "persistentVolumeClaim": {"claimName": "data-platypus-0"}},
                 {"name": "kek", "secret": {"secretName": "platypus-kek"}},
                 {"name": "password", "secret": {"secretName": "platypus-backup"}}],
     "containers": [{"name": "platypus-restore", "image": "'"$image"'", "stdin": true, "stdinOnce": true,
                     "args": ["restore", "--replace", "--data-dir", "/app/data",
                              "--ca-kek-file", "/kek/ca.kek", "--password-file", "/password/password"],
                     "volumeMounts": [{"name": "data", "mountPath": "/app/data"},
                                      {"name": "kek", "mountPath": "/kek"},
                                      {"name": "password", "mountPath": "/password"}]}]}}' < platypus.tar.gz.age
kubectl -n platypus delete secret platypus-backup
kubectl -n platypus scale statefulset/platypus --replicas=1
```

The data that was there is then in the folder `before-restore-<time>` of the volume.
If Argo CD self-heal is on, pause the Application first; otherwise it
scales the server back up. Several replicas have [their data in PostgreSQL and
S3](backup.md#postgresql-and-s3).

## Observability

With `observability.enabled: true` (the default), the chart installs
these pinned dependencies:

| Component | Chart | Role | Server setting the chart fills in |
|---|---|---|---|
| Prometheus | `prometheus-community/prometheus` | scrapes the ops Service (`job="platypus-server"`) and evaluates the alert rules | |
| Grafana | `grafana-community/grafana` | dashboards and datasources through its sidecars | |
| Loki | `grafana-community/loki` (monolithic, filesystem) | logs over OTLP: the server's own and the lines agents forward | `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT` |
| Tempo | `grafana-community/tempo` | traces over OTLP/HTTP | `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` |
| Pyroscope | `grafana/pyroscope` | continuous profiles | `PLATYPUS_PYROSCOPE_URL` |

The chart uses the plain `prometheus` chart rather than
kube-prometheus-stack because it is lighter: one Deployment and its
config reloader, with no operator and no CRDs (CRDs complicate Argo CD
and upgrades). Alertmanager, node exporter, kube-state-metrics,
Pushgateway and the cluster-wide scrape jobs are turned off.

Retention and storage:

* Prometheus keeps 15 days on an 8 GiB volume;
* Loki and Tempo keep 14 days on 10 GiB each.

Each component's own values go under its key: `prometheus:`,
`grafana:`, `loki:`, `tempo:`, `pyroscope:`.

Grafana is not exposed. Reach it with a port-forward. Its admin
password is generated into the Secret `<release>-grafana`:

```bash
kubectl -n platypus get secret platypus-grafana -o jsonpath='{.data.admin-password}' | base64 -d
kubectl -n platypus port-forward svc/platypus-grafana 3000:80
```

To expose Grafana, use the `grafana.ingress` values.

The **Platypus** folder holds the Server and Fleet dashboards described
in [Docker Compose](deploy-compose.md#observability-profile). The
datasources (UIDs `prometheus`, `loki`, `tempo`, `pyroscope`),
log-to-trace links and Loki labels are the same as there.

### Using existing backends

To use your own backends, turn single components off with
`observability.<name>.enabled: false`, or everything with
`observability.enabled: false`, and point the chart at yours:

```yaml
observability:
  enabled: false
  prometheus: {url: http://prometheus-operated.monitoring:9090}
  loki: {url: http://loki-gateway.monitoring}          # logs go to <url>/otlp/v1/logs, or set otlpEndpoint
  tempo: {url: http://tempo.monitoring:3200, otlpEndpoint: http://tempo.monitoring:4318/v1/traces}
  pyroscope: {url: http://pyroscope.monitoring:4040}
grafanaDashboards: {namespace: monitoring}    # where your Grafana's sidecar looks
grafanaDatasources: {enabled: true, namespace: monitoring}
```

An empty URL leaves that signal off. For other `OTEL_*` settings, such
as headers or sampling, use `server.env`; see
[observability](observability.md).

With kube-prometheus-stack:

* set `metrics.serviceMonitor.enabled` and
  `metrics.prometheusRule.enabled`;
* add the labels your Prometheus selects under their `.labels`, e.g.
  `release: kube-prometheus-stack`;
* add its namespace to `networkPolicy.metricsFrom`.

Its Grafana sidecar picks up the dashboard ConfigMaps (label
`grafana_dashboard: "1"`, folder annotation `grafana_folder`).

### Alerts

`alertRules` holds the rules. Both the bundled Prometheus and the
PrometheusRule load them:

| Alert | Fires when |
|---|---|
| `PlatypusServerDown` | the ops endpoint cannot be scraped for 2 minutes |
| `PlatypusServerNotReady` | the server is up but its database queries fail (the `/readyz` database check) for 5 minutes. The ops Service lists pods that are not ready, so Prometheus still scrapes them. |
| `PlatypusLogIngestDropping` | more than 1 forwarded log line/s is dropped (server rate limits, batch size, agent buffers) for 15 minutes |
| `PlatypusAgentLinkChurn` | there are more than two link connects per connected agent (counting at least 5 agents) in 30 minutes, for 15 minutes |
| `PlatypusAgentLinkFailures` | more than 0.1 link handshakes/s fail for 15 minutes |

No Alertmanager is bundled, so the alerts only show in Prometheus and
Grafana. To route them, point
`prometheus.serverFiles."prometheus.yml".alerting` at your
Alertmanager.

The bundled Prometheus gets its copy of the rules through a YAML alias
in `values.yaml`. Overriding `alertRules` therefore changes only the
PrometheusRule. To change the bundled Prometheus's rules, set
`prometheus.serverFiles."alerting_rules.yml"`.

Some dependency charts use fixed object names (Tempo's ConfigMap is
`tempo`). Install at most one release with the stack per namespace.

## Argo CD

Two example Applications:

* `deploy/argocd/application.yaml` installs the released chart from
  GHCR. GHCR is an OCI Helm repository, so Argo CD needs a repository
  Secret with `enableOCI: "true"`; it is in the same file.
* `deploy/argocd/application-git.yaml` uses the chart from this
  repository at a tag. Argo CD runs `helm dependency build` from
  `Chart.lock` itself.

Argo CD renders charts with `helm template`. So:

* Create the KEK Secret first and set `kek.existingSecret`. A generated
  KEK would change on every sync (see
  [the KEK and other secrets](#the-kek-and-other-secrets)).
* The bundled Grafana would also regenerate its admin password on every
  sync. Set `grafana.admin.existingSecret`, as the examples do.
* `ServerSideApply=true` avoids the annotation size limit that
  client-side apply hits on the dashboard ConfigMaps.

### App of apps

To manage Platypus next to other applications, commit the Application
(with your values) to the Git repository that your root Application
watches, e.g. as `apps/platypus.yaml`:

```yaml
# root Application, once per cluster
apiVersion: argoproj.io/v1alpha1
kind: Application
metadata: {name: root, namespace: argocd}
spec:
  project: default
  source: {repoURL: https://git.example.com/infra.git, targetRevision: main, path: apps}
  destination: {server: https://kubernetes.default.svc, namespace: argocd}
  syncPolicy: {automated: {prune: true, selfHeal: true}}
```

Keep the Secrets in the same repository as SealedSecrets or
ExternalSecrets, in a separate Application with a lower
`argocd.argoproj.io/sync-wave`, so that they exist before the server
starts.

To upgrade, change `targetRevision`. Read the
[upgrade notes](#upgrading) first. Argo CD's self-heal undoes the manual
`kubectl scale` of a restore.

## Without Helm: kustomize

`deploy/kustomize/base` holds the chart rendered as plain manifests
with `deploy/kustomize/values.yaml`: an Ingress for
`platypus.example.com`, an existing KEK Secret `platypus-kek`, and no
observability stack. `deploy/kustomize/overlays/example` is an overlay
that sets the hostname and a cert-manager issuer:

```bash
kubectl create namespace platypus
kubectl -n platypus create secret generic platypus-kek --from-literal=ca.kek="$(openssl rand -hex 32)"
kubectl apply -k deploy/kustomize/overlays/example
```

The base is generated, and `task lint -- docs` fails when it no longer
matches the chart. For other combinations, render your own base from
the chart:

```bash
helm template platypus deploy/helm/platypus -n platypus -f my-values.yaml > platypus.yaml
```

## Working on the chart

* `scripts/task gen -- helm` copies `deploy/grafana` (the dashboards
  and the datasource file, shared with Docker Compose) into the chart's
  `files/grafana`, because Helm cannot read files outside the chart. It
  also re-renders the kustomize base.
* `scripts/task lint -- docs` runs `deploy/helm/check.sh`, which checks
  that:
  * the copies in `files/grafana` are current;
  * `helm lint --strict` and `helm template` (with the values schema)
    pass with the default values and with every `ci/*-values.yaml`.
    These cover an Ingress with existing secrets and operator objects,
    Gateway API with existing backends, and a LoadBalancer;
  * the schema refuses what it should;
  * the kustomize base is current.

  Without `helm`, it checks the copies only and skips the rest with a
  notice.
* `Chart.yaml` pins the dependencies and `Chart.lock` locks them; only
  the lock file is committed. `deploy/helm/deps.sh`, which the check
  runs, fetches them into `charts/` using a private repository config.
  To fetch them by hand:

  ```bash
  helm repo add prometheus-community https://prometheus-community.github.io/helm-charts
  helm repo add grafana-community https://grafana-community.github.io/helm-charts
  helm repo add grafana https://grafana.github.io/helm-charts
  helm dependency build deploy/helm/platypus
  ```

  To move to newer dependency versions, change them in `Chart.yaml`,
  run `helm dependency update deploy/helm/platypus`, and check the
  rendered result.
* `scripts/task k8s:smoke` tests the chart in a throwaway kind cluster.
  It:
  1. creates the cluster and installs the chart;
  2. waits for `/readyz` on the Service and on the ops port;
  3. upgrades into the Ingress layout (plain HTTP) and checks that the
     generated KEK survives and that the agent link WebSocket upgrade
     works;
  4. deletes the cluster.

  Options:
  * `IMAGE_TAG=dev` loads a local image built with
    `scripts/task image -- server IMAGE_TAG=dev`;
  * `OBSERVABILITY=1` adds the stack, and checks that Prometheus
    scrapes the server and that Grafana has its datasources and
    dashboards;
  * the environment variable `SMOKE_PRELOAD=1` pulls every image on the
    host and loads it into the node, for nodes that cannot pull images
    themselves.
* `task release` sets the chart's `version` and `appVersion` from the
  release tag when it packages the chart ([releasing](releasing.md)).
