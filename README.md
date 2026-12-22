# Platypus

[![GitHub stars](https://img.shields.io/github/stars/WangYihang/Platypus.svg)](https://github.com/WangYihang/Platypus/stargazers)
[![GitHub license](https://img.shields.io/github/license/WangYihang/Platypus.svg)](https://github.com/WangYihang/Platypus)
[![GitHub Release Downloads](https://img.shields.io/github/downloads/wangyihang/platypus/total)](https://github.com/WangYihang/Platypus/releases)
[![Sponsors](https://opencollective.com/platypus/tiers/badge.svg)](https://opencollective.com/platypus)

A host management hub for fleets of Linux machines. Install the Platypus
agent on every host you own; the agent dials back to your Platypus server
over TLS + protobuf; from the server you get an interactive shell, file
management, and network tunnelling on every managed host — through one
central control plane.

## Screenshots

A project opens on what needs attention, next to the state of its fleet:

![Project overview: security findings, a host awaiting approval, offline hosts and pending updates, with the fleet's figures, sessions by hour and recent activity](docs/screenshots/project-overview.png)

More pictures are where the feature is described: the
[host list, host page and bulk tasks](docs/hosts.md) and the
[environment, command history, SSH and logins of a host](docs/host-inventory.md).

## Architecture

Platypus ships as two backend binaries plus a standalone desktop client:

| Binary | Role |
|---|---|
| `platypus-server`  | Daemon. Accepts inbound agent connections on TLS ingress ports; exposes a REST + WebSocket API for admin tooling; serves agent binaries for distribution. |
| `platypus-agent`   | The process that runs on each managed host. Dials back to the server over TLS + protobuf. |
| `platypus-desktop` | Native (Wails v2) desktop GUI. Connect to any reachable server with URL + secret; tabbed UI for sessions, terminals, listeners, files, tunnels. See [`desktop/`](./desktop/). |

The server is purely an API — no embedded web UI. Multiple desktops can
connect to the same server simultaneously.

## Features

- TLS + protobuf channel between agent and server
- Multiple ingress ports so fleets in different networks share one hub
- Interactive shell per host, streamed over WebSocket
- File read / write / upload / download with chunked transfer
- Network tunnels: local-port-forward, remote-port-forward, dynamic SOCKS5
- Bearer-token-authenticated [REST API](./docs/swagger.yaml)
- [MCP server](./docs/mcp.md) so AI agents (Claude Code and others) can inspect hosts
- [Python SDK](https://github.com/WangYihang/Platypus-Python)
- Auto-start listeners from `config.yml`
- Graceful shutdown (drains connections on SIGINT/SIGTERM within 30s)

## Documents

* [Chinese | 中文文档](https://platypus-reverse-shell.vercel.app/)

## Quick start

### One-Click Deployment (Recommended)

For production, [`deploy/compose`](./deploy/compose) runs the released
server image with a named volume, the CA key as a Compose secret, a
`/readyz` healthcheck, and optional profiles for a local
observability stack (Prometheus, Grafana, Loki, Tempo, Pyroscope) and
a Caddy reverse proxy with automatic HTTPS. See
[docs/deploy-compose.md](./docs/deploy-compose.md).

On Kubernetes, the Helm chart (`oci://ghcr.io/wangyihang/charts/platypus`,
source in [`deploy/helm/platypus`](./deploy/helm/platypus)) runs the
server as a StatefulSet behind one Ingress hostname, with the same
observability stack in the cluster, Argo CD examples and a kustomize
base. See [docs/deploy-kubernetes.md](./docs/deploy-kubernetes.md).

To try the current source instead, `docker-compose.dev.yml` builds the
server from this checkout and runs a sidecar that publishes dev-signed
agent binaries and the example plugins:

```bash
git clone https://github.com/WangYihang/Platypus
cd Platypus
docker compose -f docker-compose.dev.yml up -d   # or: export COMPOSE_FILE=docker-compose.dev.yml
```

*   **Web UI**: Open `https://localhost:9443` in your browser (the
    container ships with a self-signed cert; your browser will prompt
    you to accept it on first visit).
*   **Login**: The `bootstrap_secret` is written to
    `/app/data/bootstrap.secret` inside the container on first boot
    (mode 0600). Read it with
    `docker compose -f docker-compose.dev.yml cp platypus-server:/app/data/bootstrap.secret - | tar -xO`,
    and use it once to create the first admin. The server deletes the
    file once the first admin exists, and the secret is no longer
    accepted.
*   **Add Agents**: Click "Add Agent" in the UI to get a one-line
    `curl ... | sh` command, signed and pinned to the project CA, to
    deploy agents to your fleet.

### Build from source

Requires Go 1.27+, Node + pnpm (web UI) and Rust with the
`wasm32-unknown-unknown` target (plugins); `protoc` only if you
regenerate protobuf code. Builds run through [Task](https://taskfile.dev):
`scripts/task` runs the pinned version (installed, or built once with
`go install`), as does `go run github.com/go-task/task/v3/cmd/task@v3.55.0`.

```bash
git clone https://github.com/WangYihang/Platypus
cd Platypus
scripts/task build           # → ./build/platypus-{server,agent,cli}, web UI, plugins
scripts/task build -- go     # Go binaries only (fast iteration)
scripts/task dev             # run the server + the web UI with hot reload
```

Other useful tasks: `test`, `lint`, `check` (everything, before pushing),
`release:snapshot` (cross-platform via goreleaser), `tools:check`;
`scripts/task --list` shows them all. Arguments after `--` narrow a
verb, e.g. `scripts/task test -- go`.

Planning to send a patch? [CONTRIBUTING.md](./CONTRIBUTING.md) covers the checks, the layout, and what a reviewable PR looks like.

### Development (pre-commit hooks)

Contributors should install the git hooks so `gofmt` / `goimports` / `go vet` /
`golangci-lint` run before each commit:

```bash
pip install pre-commit   # or: pipx install pre-commit
scripts/task hooks:install   # one-time: wires .git/hooks/pre-commit
scripts/task hooks:run       # optional: run all hooks against every file now
```

### Build the desktop app

Requires Node 22+, Wails CLI dependencies (`wails doctor`), and the platform's WebView libraries (webkit2gtk-4.1 on Linux, WebView2 on Windows, WKWebView on macOS).

```bash
scripts/task desktop:deps    # one-time: install Wails CLI + pnpm packages
scripts/task desktop:build   # → desktop/build/bin/platypus-desktop
scripts/task desktop:dev     # hot-reload dev mode
```

### Or: use the standalone web UI (no install)

Same pages, same features (minus real-time event push), runs in any browser:

```bash
scripts/task build -- ts     # → desktop/frontend/dist-web/ (static bundle)
scripts/task web-ui:serve    # preview at http://localhost:7777
```

`dist-web/` is fully static; drop it on GitHub Pages / S3 / nginx. Point it at any `platypus-server` via the login form.

Full notes in [`desktop/README.md`](./desktop/README.md).

### Install from release binaries

The server is one file. [docs/quickstart.md](./docs/quickstart.md)
walks through it:

```bash
curl -fsSL https://raw.githubusercontent.com/WangYihang/Platypus/main/scripts/install.sh | sh
platypus-server                      # creates ./data, prints the first-admin link
sudo platypus-server install         # optional: systemd service (Linux)
```

Binaries for linux, macOS and Windows (amd64, arm64) and the signed
`checksums.txt` are on the [Releases page](https://github.com/WangYihang/Platypus/releases);
images are `ghcr.io/wangyihang/platypus-server` and `ghcr.io/wangyihang/platypus-agent`.
Maintainers: [docs/releasing.md](./docs/releasing.md).

### Run with Docker

```bash
docker build -t platypus-server .
umask 077 && openssl rand -hex 32 > ca.kek   # keep it: it decrypts every CA private key
docker run --rm -p 9443:9443 \
  -e PLATYPUS_EXTERNAL_ADDR=localhost:9443 \
  -e PLATYPUS_CA_KEK="$(cat ca.kek)" \
  -v platypus_data:/app/data \
  platypus-server
```

The CA private-key encryption key (KEK) is kept outside the data
volume, so a copy of the volume alone cannot decrypt the CA keys. With
Docker or Kubernetes secrets, mount the key as a file and set
`PLATYPUS_CA_KEK_FILE` instead; with `PLATYPUS_CA_KEK_GENERATE=1` the
server creates that file on first start (this is what
`docker-compose.dev.yml` does; [`deploy/compose`](./docs/deploy-compose.md)
uses a Compose secret). Every setting can also come
from a YAML file (`--config`); `platypus-server config print` shows
the effective configuration with secrets redacted. See
[`docs/configuration.md`](./docs/configuration.md) for the full
reference.

### Run

```bash
./build/platypus-server                # foreground; Ctrl-C for graceful shutdown
```

For production, run the server under `systemd` rather than backgrounding it manually.

### Monitoring

Liveness and readiness probes (`/livez`, `/readyz`) are served on the
main listener. Prometheus metrics are on a separate ops listener,
`127.0.0.1:9464/metrics` by default (`--metrics-listen`; `off`
disables it), next to Go pprof profiles under `/debug/pprof/`.
OpenTelemetry tracing (standard `OTEL_*` variables) and a Pyroscope
profile push (`--pyroscope-url`) are off by default. See
[`docs/observability.md`](./docs/observability.md) for the probe
contract, every metric, span and setting.

### Production caveats

* **Single-instance only.** The opaque-token verifier caches verified
  tokens in a per-process LRU. Revocation (logout, password change,
  AAT revoke, user delete) drops the entry on the same process
  synchronously — but a multi-replica deployment has no cross-process
  invalidation channel today, so a revoked token can keep working on
  other replicas for up to the cache TTL (30s). Don't run more than
  one `platypus-server` against the same DB until cross-process
  revocation lands. Vertical scale + an HA stand-by is the supported
  shape; horizontal load-balanced replicas are not.
* **The CA key-encryption-key.** The CA private key is sealed
  with AES-256-GCM against a 32-byte hex value from `PLATYPUS_CA_KEK`
  or the file named by `PLATYPUS_CA_KEK_FILE`. Without either, the
  server refuses to start unless `PLATYPUS_DEV=1` is present (a
  dev-only on-disk fallback at `<data-dir>/ca.kek` — unsafe for
  production because the ciphertext and key end up on the same
  volume).
* **Built for a desktop, usable on a phone.** The Web UI is laid out for
  viewports from 1280px. On narrower ones every page stays reachable and
  the page itself does not scroll sideways, but wide tables scroll inside
  their own frame.
* **Object-store credentials.** When the distributor is enabled
  (`distributor.store.endpoint` set), set
  `PLATYPUS_DISTRIBUTOR_STORE_ACCESS_KEY_ID` and
  `PLATYPUS_DISTRIBUTOR_STORE_SECRET_ACCESS_KEY` rather than baking
  them into `config.yml`. The bundled `config.docker.yml` ships with
  the YAML fields blank for that reason.

## Usage

### Topology

* Server: `192.168.88.129`
  * Unified TLS ingress (REST API + agent link + installer): `0.0.0.0:9443`
* Managed host: `192.168.88.130` (runs `platypus-agent`)

### Quick tour

First, run `./platypus-server`. A `config.yml` is generated from
`assets/config.example.yml` if none exists. Defaults are sensible.

To enrol a new managed host:

1. Open the Web UI / desktop app, navigate to the project, click
   **Add Agent**.
2. Pick the target OS / arch and TTL, click **Generate**.
3. Copy the one-liner the UI displays and run it on the managed host.

The server-rendered one-liner looks like:

```bash
curl -fsSL https://<server>/api/v1/install/<one-shot-token> | sh
```

The single-use install token expires shortly after issuance and is
burnt on the first successful hit. The script the server returns:

* pins the server's link key (`--server-key`), which is what actually
  authenticates the server: enrolment and the agent link run a Noise
  handshake inside the HTTPS connection, so they work through any
  TLS-terminating reverse proxy, Ingress or CDN;
* uses normal HTTPS trust (system roots) for downloads, plus the
  server's own CA when the server serves a certificate that system
  roots do not trust;
* injects a single-use PAT so the agent can enrol and obtain its
  project certificate.

See [docs/agent-link.md](./docs/agent-link.md) for the protocol,
deploying behind a proxy (`--listen-plain`, `--agent-hostname`) and
rotating the server link key.

> **Do not** hand-write `curl http://...` URLs against the legacy
> `/agent/<host>:<port>` path — that flow is removed. Always render
> the install command via the UI so it carries the trust anchor.

### Desktop / Web

Open the desktop app (`platypus-desktop`) or the web UI (`scripts/task web-ui:serve`),
fill in the server URL and secret, and you're in. Tabs: Sessions (every
agent that's dialled in), Terminal, Files, Tunnels, Listeners.

## Advanced usages

* [REST API](./docs/swagger.yaml)
* [MCP server for AI agents](./docs/mcp.md)
* [Permissions and roles](./docs/permissions.md)
* [Host notes, tags and bulk actions](./docs/hosts.md): label hosts, filter by tag, run a command, upgrade agents or install a plugin on a tagged group
* [Host report](./docs/host-report.md): one document about a host, kept to look at later, hand over or print
* [Host inventory](./docs/host-inventory.md): environment variables and command history, permissions, policy, retention
* [Alerts](./docs/alerts.md): new SSH keys, suspicious logins, new security findings, offline hosts
* [Agent link security](./docs/agent-link.md): the agent protocol, certificates and their renewal, host approval
* Plugins: [installing](./docs/plugins/USERS.md), [writing](./docs/plugins/AUTHORS.md), [paginated collectors](./docs/plugins/COLLECTORS.md)
* [Metrics, health probes, tracing and profiling](./docs/observability.md)
* [External notifications](./docs/notifications.md): Feishu host online/offline alerts, templates and host links
* [Upgrading the server](./docs/upgrading.md): restarts, and rolling upgrades with no downtime on several replicas
* Python SDK

## Other materials

* [Presentation on KCon 2019](https://github.com/WangYihang/Presentations/blob/master/2019-08-24%20Introduction%20to%20Platypus%20(KCon)/Introduction%20to%20Platypus%20on%20KCon%202019.pdf)
* [Presentation on GCSIS 2021](https://github.com/WangYihang/Presentations/blob/master/2021-04-24%20Introduction%20to%20Platypus%20(GCSIS)/Introduction%20to%20Platypus%20on%20GCSIS%202021.pptx)

## Contributors

This project exists thanks to all the people who contribute.
<a href="https://github.com/WangYihang/Platypus/graphs/contributors"><img src="https://opencollective.com/Platypus/contributors.svg?width=890&button=false" /></a>

## Backers

Thank you to all our backers! 🙏 [[Become a backer](https://opencollective.com/Platypus#backer)]

<a href="https://opencollective.com/Platypus#backers" target="_blank"><img src="https://opencollective.com/Platypus/backers.svg?width=890"></a>

## Sponsors

Support this project by becoming a sponsor. Your logo will show up here with a link to your website. [[Become a sponsor](https://opencollective.com/Platypus#sponsor)]

<a href="https://opencollective.com/Platypus/sponsor/0/website" target="_blank"><img src="https://opencollective.com/Platypus/sponsor/0/avatar.svg"></a>
<a href="https://opencollective.com/Platypus/sponsor/1/website" target="_blank"><img src="https://opencollective.com/Platypus/sponsor/1/avatar.svg"></a>
<a href="https://opencollective.com/Platypus/sponsor/2/website" target="_blank"><img src="https://opencollective.com/Platypus/sponsor/2/avatar.svg"></a>
<a href="https://opencollective.com/Platypus/sponsor/3/website" target="_blank"><img src="https://opencollective.com/Platypus/sponsor/3/avatar.svg"></a>
<a href="https://opencollective.com/Platypus/sponsor/4/website" target="_blank"><img src="https://opencollective.com/Platypus/sponsor/4/avatar.svg"></a>
