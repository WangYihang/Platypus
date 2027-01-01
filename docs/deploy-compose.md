# Deploying with Docker Compose

`deploy/compose/docker-compose.yml` runs `platypus-server` from the
released image, with its data on a named volume and the CA
key-encryption-key (KEK) as a Compose secret. Two optional profiles add
a local observability stack and a reverse proxy with automatic HTTPS.

| Service | Profile | Published | Purpose |
|---|---|---|---|
| `platypus-server` | always | `${PLATYPUS_BIND:-0.0.0.0}:${PLATYPUS_PORT:-9443}`, TCP and UDP | Web UI, API, agent links, install scripts (TLS); over UDP only [the address of a host](hosts.md#the-public-address) |
| `prometheus`, `loki`, `tempo`, `pyroscope` | `observability` | no | metrics, logs, traces, profiles |
| `grafana` | `observability` | `127.0.0.1:${GRAFANA_PORT:-3000}` | dashboards |
| `caddy` | `proxy` | `80`, `443` | TLS with a publicly trusted certificate |
| `postgres` | [`postgres.yml`](#postgresql) | no | the database, in place of SQLite |

The server's ops listener (`/metrics`, `/debug/pprof/`, probes on port
9464) is reachable on the Compose network only, for Prometheus; it is
never published. For development from a checkout, use
`docker-compose.dev.yml` at the repository root instead (it builds the
images and runs the dev agent publisher).

* [Quickstart](#quickstart)
* [From the quick file](#from-the-quick-file)
* [Configuration](#configuration)
* [PostgreSQL](#postgresql)
* [Upgrading](#upgrading)
* [Backup and restore](#backup-and-restore)
* [Observability profile](#observability-profile)
* [Reverse proxy profile](#reverse-proxy-profile)

Before the server faces a network you do not trust, read
[hardening](hardening.md).

## Quickstart

You need Docker with the Compose plugin (`docker compose version`) and
`openssl`. Get the archive of the newest release. It holds the Compose file,
which names the version, its configuration and the Grafana dashboards:

```bash
curl -fsSL https://github.com/WangYihang/Platypus/releases/latest/download/platypus-compose.tar.gz | tar -xz
cd platypus/compose
```

For a given version, from v2.1.0 on, put `download/<version>` in place of
`latest/download`.

1. Settings. Copy the example and set at least `PLATYPUS_EXTERNAL_ADDR`,
   the `host:port` agents dial. It goes into the server's TLS
   certificate and every install link.

   ```bash
   cp .env.example .env
   echo PLATYPUS_EXTERNAL_ADDR=platypus.example.com:9443 >> .env
   ```

2. The KEK. It encrypts every project CA private key. The server runs
   as uid 65532, which must be able to read the file:

   ```bash
   (umask 077 && mkdir -p secrets && openssl rand -hex 32 > secrets/ca.kek)
   sudo chown 65532:65532 secrets/ca.kek
   ```

   Without this file the CA keys, and so every enrolled agent, are lost.
   [A backup](backup.md) has it in it; before the first one, keep a copy
   somewhere else.

3. Start it and wait until it is healthy:

   ```bash
   docker compose up -d --wait
   ```

4. Create the first admin. Open `https://<PLATYPUS_EXTERNAL_ADDR>/` and
   paste the one-time secret:

   ```bash
   docker compose cp platypus-server:/app/data/bootstrap.secret - | tar -xO
   ```

   The image has no shell, so `docker compose exec ... cat` does not
   work; `docker compose cp` does. The file is removed once an admin
   exists.

   **Unattended first start.** To skip the Web UI onboarding entirely,
   set the `PLATYPUS_BOOTSTRAP_*` variables in `.env` before the first
   `docker compose up -d`:

   ```dotenv
   PLATYPUS_BOOTSTRAP_ADMIN_USERNAME=admin
   PLATYPUS_BOOTSTRAP_ADMIN_PASSWORD=change-me-to-a-long-one
   PLATYPUS_BOOTSTRAP_PROJECT=default
   PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN=plt_<id>.<secret>
   PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_TTL=0s      # 0 = no expiry
   PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_MAX_USES=0  # 0 = unlimited
   PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_AUTO_APPROVE=true
   ```

   Generate a valid token value with:

   ```bash
   python3 -c 'import base64, secrets; f=lambda: base64.b32encode(secrets.token_bytes(13)).decode().rstrip("=").lower()[:20]; print(f"plt_{f()}.{f()}")'
   ```

   On startup the server creates the first admin (only when no human
   user exists yet), creates the project named by
   `PLATYPUS_BOOTSTRAP_PROJECT` if it is missing (`default` is built
   in), and registers the enrollment token given literally in
   `PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN` for that project. The value is
   never logged. Restarts are idempotent: an existing admin is not
   modified, an existing project is reused, and an existing token row
   with the same id/secret/project is reused; a conflicting token id
   fails startup. To rotate the token, change the value (and revoke the
   old token). The admin password and token can also come from Compose
   secrets via `PLATYPUS_BOOTSTRAP_ADMIN_PASSWORD_FILE` and
   `PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_FILE`. `--bootstrap-*` flags and
   the rest of the mapping are documented in the
   [configuration reference](configuration.md).

5. Add a host. **Enroll agent** gives a one-line command to run on it. The
   host then waits under *Hosts* until you **Approve** it, unless you
   allowed it to skip that, and is online within a minute.

`docker compose ps` shows the health status: the healthcheck runs
`platypus-server healthcheck`, which asks `/readyz` on the ops listener
(database, migrations, data directory; see
[observability](observability.md#probe-contract)). Logs are JSON on
stdout: `docker compose logs -f platypus-server`. The json-file log
driver keeps 5 files of 50 MB per container.

## From the quick file

[Install](install.md#docker-compose) has a shorter way: one file, `compose.yaml`. There the server makes the KEK itself and keeps it on the volume `platypus_platypus_key`, on the
same machine as the data. This setup has the same project name and data
volume, so it goes on with that data. Take the KEK along instead of making one in step 2
(`<folder>` is the one with `compose.yaml`):

```bash
(umask 077 && mkdir -p secrets && docker compose -f <folder>/compose.yaml cp platypus-server:/home/nonroot/ca.kek - | tar -xO > secrets/ca.kek)
sudo chown 65532:65532 secrets/ca.kek
docker compose up -d --wait
```

The new container replaces the old one. The copy of the KEK on the old volume
stays until you remove it: `docker volume rm platypus_platypus_key`.

## Configuration

Settings come from `.env` (see `.env.example`); every server setting in
the [configuration reference](configuration.md) can also be added
under `environment:` in an override file. The Compose file fixes the
ones the container layout depends on: `PLATYPUS_LISTEN=0.0.0.0:9443`,
`PLATYPUS_METRICS_LISTEN=0.0.0.0:9464`, `PLATYPUS_DATA_DIR=/app/data`
and `PLATYPUS_CA_KEK_FILE=/run/secrets/platypus_ca_kek`.

| `.env` variable | Default | Meaning |
|---|---|---|
| `PLATYPUS_VERSION` | `v2.13.0` | Image tag. Pin a release; `latest` only follows final releases ([releasing](releasing.md)). |
| `PLATYPUS_IMAGE` | `ghcr.io/wangyihang/platypus-server` | Image repository, for a mirror. |
| `PLATYPUS_EXTERNAL_ADDR` | `localhost:9443` | `host:port` agents dial. |
| `PLATYPUS_AGENT_HOSTNAMES` | | Other names agents may dial, comma-separated. |
| `PLATYPUS_BIND`, `PLATYPUS_PORT` | `0.0.0.0`, `9443` | Where the server's port is published on the host. |
| `PLATYPUS_TRUSTED_PROXIES` | | Proxies whose `X-Forwarded-For` names the client, comma-separated ([reverse proxy profile](#reverse-proxy-profile)). |
| `PLATYPUS_CA_KEK_SECRET` | `./secrets/ca.kek` | Host file with the KEK. |
| `PLATYPUS_LOG_LEVEL` | `info` | |
| `PLATYPUS_PLUGIN_INDEX` | | Marketplace index URL. |
| `PLATYPUS_RELEASE_URL` | `https://github.com` | Where agent binaries and geo data are fetched from; `off` for none. |
| `PLATYPUS_OBJECTS_*` | `local` | Keep recordings, agent binaries and plugin artefacts in an S3-compatible bucket. See [object storage](object-storage.md). |
| `PLATYPUS_CPUS`, `PLATYPUS_MEMORY` | `2`, `2g` | Resource limits. |
| `COMPOSE_FILE` | `docker-compose.yml` | `docker-compose.yml:postgres.yml` adds [PostgreSQL](#postgresql). |
| `PLATYPUS_POSTGRES_MEMORY` | `2g` | Memory of PostgreSQL. |
| `COMPOSE_PROFILES` | | `observability`, `proxy`, or both, comma-separated. |

The server container runs as uid 65532 with a read-only root
filesystem (only `/app/data` and a small `/tmp` are writable), no
capabilities and `no-new-privileges`. It restarts unless stopped, and
gets 40 s to drain connections on `docker compose stop`.

Other secrets work the same way as the KEK: add a Compose secret and
point the setting's `_FILE` variant at it. For example, in
`docker-compose.override.yml` next to the Compose file (Compose reads
it automatically):

```yaml
services:
  platypus-server:
    secrets: [llm_api_key]
    environment:
      PLATYPUS_LLM_API_KEY_FILE: /run/secrets/llm_api_key
secrets:
  llm_api_key:
    file: ./secrets/llm_api_key   # chown 65532 like ca.kek
```

The Compose stack runs one server. Several replicas
([multi-replica](design/multi-replica.md), `--cluster`) also open a
replica-to-replica channel on `--replica-listen`, by default every
interface on port 9444. If you run replicas with Compose on several
hosts, bind it to the private address the other replicas reach
(`PLATYPUS_REPLICA_LISTEN: 10.0.3.7:9444`), do not publish the port
(`ports:`) on a public interface, and give every replica the same
secret of at least 32 bytes (`openssl rand -hex 32`); the server
refuses to start with a shorter one.

## PostgreSQL

SQLite is enough for [up to 500 hosts](performance.md#sqlite-or-postgresql). For more, run PostgreSQL beside the server:

1. Make the secret, a URL with a password that is used only here. The server, uid 65532, must be able to read it:

   ```bash
   (umask 077 && echo "postgres://platypus:$(openssl rand -hex 32)@postgres:5432/platypus?sslmode=disable" > secrets/database-url)
   sudo chown 65532:65532 secrets/database-url
   ```

2. Add this line to `.env`:

   ```bash
   COMPOSE_FILE=docker-compose.yml:postgres.yml
   ```

   With this line Compose no longer reads a `docker-compose.override.yml` by itself: if you have one, add
   `:docker-compose.override.yml` at the end.

3. A new server: `docker compose up -d --wait`. A server that has data in SQLite: take it along, while the server is
   stopped.

   ```bash
   docker compose stop platypus-server
   docker compose up -d --wait postgres
   docker compose run --rm platypus-server db migrate-to-postgres \
     --from /app/data/platypus.db --to "$(sudo cat secrets/database-url)"
   docker compose up -d --wait
   ```

   In a test, 11 GB of 1,000 hosts took 6 minutes. The SQLite file stays in the data volume. To go back to it, remove the
   line from `.env`; what happened since the move is lost then.

PostgreSQL gets 2 GB of memory, and [its settings](database.md#settings-of-postgresql) follow from that. Give it more with
`PLATYPUS_POSTGRES_MEMORY=8g` in `.env` if the machine has it. The password counts only when the database is
made: a new one in the file alone locks the server out.

**Backup.** `platypus-server backup` does not hold this database. Dump it too:

```bash
docker compose exec -T postgres pg_dump -U platypus -Fc platypus > platypus.dump
```

The dump is not encrypted. See [PostgreSQL and S3](backup.md#postgresql-and-s3) for the rest.

**A new major version of PostgreSQL** cannot read the files of the old one. Go through a dump:

```bash
docker compose stop platypus-server
docker compose exec -T postgres pg_dump -U platypus -Fc platypus > platypus.dump
docker compose exec -T postgres pg_restore --list < platypus.dump > /dev/null && echo readable
docker compose down
docker volume rm platypus_postgres_data        # the old database: only once the dump is safe
# set PLATYPUS_POSTGRES_IMAGE in .env to the new version
docker compose up -d --wait postgres
docker compose exec -T postgres pg_restore -U platypus -d platypus --exit-on-error < platypus.dump
docker compose up -d --wait
```

The last three commands also restore a backup. Minor versions, such as 17.12 to 17.13, need no dump.

## Upgrading

The short way is [one command](upgrading.md#with-one-command), in this folder:
it backs up, upgrades, and goes back if the new version does not start. It changes
only `PLATYPUS_VERSION` in `.env`, so do step 2 as well when the changelog
says that the Compose file has changed. By hand:

1. Read the [changelog](../CHANGELOG.md) between your version and the
   new one, and [back up](backup.md) the server.
2. In this folder, unpack the archive of the new release over the old one. It
   replaces the Compose file, `config/` and the dashboards, with changes of yours
   in them. `.env`, `secrets/ca.kek` and a `docker-compose.override.yml` stay:

   ```bash
   curl -fsSL https://github.com/WangYihang/Platypus/releases/latest/download/platypus-compose.tar.gz | tar -xz -C ../..
   ```

   In a Git checkout, as this guide had it for v2.0.0, run
   `git fetch --depth 1 origin tag <new version>` and
   `git checkout <new version>` instead.

3. Set `PLATYPUS_VERSION` in `.env` to the new tag, then:

   ```bash
   docker compose pull
   docker compose up -d --wait
   ```

4. [Upgrade the agents](upgrading.md#upgrading-agents).

This is a restart: expect a few seconds of downtime while the new
container starts (Compose runs one server, so there is nothing to fail
over to). On `docker compose up` the old container gets SIGTERM and
drains for up to `PLATYPUS_SHUTDOWN_GRACE` (20 s): in-flight requests
finish and agents are told to reconnect. Open terminals end at once, and
their tabs offer a new one after the restart. Database
migrations run at start; `/readyz`, and so the healthcheck, fails until
they have. Agents reconnect on their own. How to go
back to an older version, and more, is in [upgrading](upgrading.md).

## Backup and restore

`platypus-server backup` writes the data and the KEK into one encrypted file while
the server runs, and `restore` puts them back. The commands for Compose, and
a script for every night, are in [backing up and restoring](backup.md).

## Observability profile

The `observability` profile adds Prometheus, Loki, Tempo, Pyroscope and
Grafana, preconfigured for this server. Turn it on in `.env`:

```bash
COMPOSE_PROFILES=observability
PLATYPUS_OBSERVABILITY=1
```

and run `docker compose up -d --wait`. (One-off: `PLATYPUS_OBSERVABILITY=1
docker compose --profile observability up -d`.)

| Signal | Path | Server setting |
|---|---|---|
| Metrics | Prometheus scrapes `platypus-server:9464/metrics` every 15 s | always on |
| Traces | OTLP/HTTP to Tempo | `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT=http://tempo:4318/v1/traces` |
| Logs | OTLP/HTTP to Loki's native OTLP endpoint; the server's lines and the lines agents forward | `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT=http://loki:3100/otlp/v1/logs` |
| Profiles | pushed to Pyroscope every 15 s | `PLATYPUS_PYROSCOPE_URL=http://pyroscope:4040` |

`PLATYPUS_OBSERVABILITY=1` fills in the three server settings in the
right column; each stays off while empty. Setting one of them in `.env`
yourself wins, so the server can send a signal to another backend
(Grafana Cloud, an OpenTelemetry Collector) with or without the
profile. `OTEL_RESOURCE_ATTRIBUTES` (default
`deployment.environment.name=production`) is passed through; for other
`OTEL_*` settings, such as sampling, use an override file. See
[observability](observability.md) for every variable.

Grafana listens on `127.0.0.1:3000` (`GRAFANA_PORT`); reach it with
`ssh -L 3000:127.0.0.1:3000 <host>`. The first login is `admin`/`admin`
(or `GRAFANA_ADMIN_USER` / `GRAFANA_ADMIN_PASSWORD`) and asks for a new
password. The **Platypus** folder holds two dashboards:

- **Platypus / Server**: HTTP traffic, latency and errors, agent links,
  server-to-agent RPC rates, errors and latency, plugin calls,
  resumable jobs, log ingest and drops, the database, the Go runtime,
  and the server's log lines.
- **Platypus / Fleet**: enrolled and connected agents by OS and
  version, link churn, plugin and RPC usage, agent log forwarding and
  drops, and the lines agents forward, with the hosts that log the most
  warnings and errors.

In Grafana, log lines link to their trace (`trace_id`) and traces to
their log lines. In Loki, `service`
(`platypus-server` or `platypus-agent`) and `source` (`agent` or
`plugin`) are stream labels next to `service_name`; `project`,
`hostname`, `host_id`, `agent_id` and `plugin` are structured metadata,
for example:

```logql
{service_name="platypus-server", service="platypus-agent"} | hostname="web-01"
```

Retention is 15 days in Prometheus (`PROMETHEUS_RETENTION`) and 14 days
in Loki and Tempo; each keeps its data on its own named volume. Only
the server's own metrics are scraped: agents serve metrics only when
their `--metrics-listen` is set, on their own hosts.

The Grafana provisioning (`deploy/grafana/provisioning`) and dashboards
(`deploy/grafana/dashboards`) are shared with the
[Helm chart](deploy-kubernetes.md#observability), which carries copies
(`scripts/task gen -- helm`; `task lint` fails when they drift). The
datasource file reads its URLs from `PLATYPUS_PROMETHEUS_URL`,
`PLATYPUS_LOKI_URL`, `PLATYPUS_TEMPO_URL` and `PLATYPUS_PYROSCOPE_URL`
in Grafana's environment, and the dashboards pick their datasources
through variables that default to the provisioned UIDs (`prometheus`,
`loki`), so they also work with an existing Grafana: import the JSON
and choose the datasources at the top of each dashboard.

## Reverse proxy profile

The `proxy` profile puts [Caddy](https://caddyserver.com) in front of
the server. Caddy gets a publicly trusted certificate for
`PLATYPUS_DOMAIN` from Let's Encrypt (ports 80 and 443 must reach this
machine and the name must resolve to it) and forwards everything,
agent WebSockets included, to the server. Agent links stay end-to-end
encrypted inside their Noise session, whatever the proxy sees
([agent links](agent-link.md#running-behind-a-tls-terminating-proxy)).

```bash
COMPOSE_PROFILES=proxy
PLATYPUS_DOMAIN=platypus.example.com
PLATYPUS_EXTERNAL_ADDR=platypus.example.com:443
PLATYPUS_BIND=127.0.0.1        # the server's own port stays private
```

Caddy does not pass UDP 443 on, so agents find their
[public address](hosts.md#the-public-address) from the connection, which needs the trusted
proxy below, or from the websites.

Install commands generated after the change use the new address. For agents
that are there already, see [below](#the-server-gets-a-new-address).

The server trusts no proxy's `X-Forwarded-For` header by default, so
behind Caddy every request comes from Caddy's address: the login
throttle and the audit log then cannot tell clients apart. To record
the real client address, give Caddy a fixed address on the Compose
network in an override file and name it in `PLATYPUS_TRUSTED_PROXIES`:

```yaml
# docker-compose.override.yml
networks:
  default:
    ipam:
      config: [{subnet: 172.30.0.0/24}]
services:
  caddy:
    networks:
      default: {ipv4_address: 172.30.0.10}
```

```bash
PLATYPUS_TRUSTED_PROXIES=172.30.0.10
PLATYPUS_BIND=127.0.0.1
```

Name Caddy's address only, not the whole subnet: connections to the
published port can arrive from the network's gateway address, and a
trusted address may name any client it likes.

Caddy reaches the server over the Compose network with the server's
own (self-signed) TLS and does not verify that hop
(`deploy/compose/config/Caddyfile`). To drop TLS on it instead, set
`PLATYPUS_LISTEN_PLAIN: "1"` on the server in an override file and
change the `reverse_proxy` target to `http://platypus-server:9443`.

## The server gets a new address

1. Set `PLATYPUS_EXTERNAL_ADDR` in `.env` to the new `host:port` and run
   `docker compose up -d`. The old address stays accepted.
2. Give the agents the new address: see
   [The server gets a new address](agent-link.md#the-server-gets-a-new-address).

Without the first step the web UI, opened at the new address, asks an
administrator whether to use it. That is enough for agents and install commands.

The name of a Cloudflare quick tunnel changes each time `cloudflared` starts. Use a
named tunnel, or give the server a second address, so that hosts stay connected.
