# Quickstart: one file

`platypus-server` is the whole server: web UI, API, system plugins and
database migrations are built in. This guide runs it from that single
file, with nothing else installed. [Install](install.md) has the short version,
and the ways with Docker and Helm.

## 1. Get the binary

```bash
curl -fsSL https://raw.githubusercontent.com/WangYihang/Platypus/main/scripts/install.sh | sh
```

This gives you 2.10.0. Read [hardening](hardening.md) before the server faces a
network that you do not trust.

The script picks `platypus-server_<os>_<arch>` (linux or macOS, amd64
or arm64) from the newest final v2 release, checks its sha256 against the
release's `checksums.txt` and, with OpenSSL 3, the Ed25519 signature
on that file against the project's key, then installs it to
`/usr/local/bin`. Without OpenSSL 3 (macOS has LibreSSL) it installs and
ends with a warning; `PLATYPUS_REQUIRE_SIGNATURE=1` makes it refuse
instead. Set `PLATYPUS_VERSION=v2.10.0` for a given release, and for
a fork's releases `PLATYPUS_REPO` and its `PLATYPUS_RELEASE_PUBKEY`.

Or download it yourself from the
[Releases page](https://github.com/WangYihang/Platypus/releases)
(Windows too: `platypus-server_windows_amd64.exe`) and compare it with
`checksums.txt`.

## 2. Run it

```bash
platypus-server
```

No flags are needed. On first start the server:

- creates `./data/` (mode 0700) with the SQLite database;
- generates the CA key-encryption-key at `./data/ca.kek`, the project
  CA, the server's TLS certificate and its agent-link (Noise) key;
- picks `--external-addr` as this host's primary IP on port 9443, or
  the address of `--listen` if you gave one, and logs it
  (`external_addr_defaulted`);
- downloads the ip2region geo databases from the release into
  `./data/geo/` in the background (checksum and signature verified).
  Without them everything works; geo / ISP columns stay empty;
- writes the one-time admin secret to `./data/bootstrap.secret` and
  prints the setup link. On a terminal the link carries the secret
  (`https://<addr>/#bootstrap=<secret>`) and opens the first-admin
  form pre-filled; in logs only the address appears.

Open the link, accept the self-signed certificate, and create the
first admin. The secret stops working once an admin exists. To move an
existing server here, [restore its backup](backup.md#restore-in-the-web-ui) instead.

The web UI is made for windows from 1280 px wide. In a narrower one, also on a
phone, every page can be reached and wide tables scroll in their own frame.

`platypus-server --version` prints the version; `platypus-server
config print` shows every effective setting.

## 3. Add hosts

In the web UI, **Enroll agent** gives a one-line `curl … | sh` command.
The host then waits under *Hosts* until you **Approve** it, unless you
allowed it to skip that. For Windows, choose it as the target platform and run
the command in a PowerShell started with *Run as administrator*: the agent
becomes [a service](agent-link.md#as-a-windows-service) and starts with
Windows.
Install links are single-use by default; raise **Max URL uses** and
**Expires in** when generating the command to get a long-lived,
reusable `curl … | sh` link for fleet bootstrap (each fetch still mints
a fresh single-use enrollment token). The agent binaries it installs
come from the same GitHub Release as the server (the container image has
those for the common platforms in it): the server downloads the signed
`agent-manifest.json` and each agent binary the first time it is asked
for, verifies them against the release signing key baked into the server,
and caches them under
`./data/release-cache/<version>/`. Agents verify the manifest again
with the same key before every self-upgrade.

The generated bootstrap script detects the host platform and selects
the matching release artifact. Supported targets mirror the agent
release matrix: linux (amd64, arm64, arm, 386, riscv64, ppc64le, s390x,
loong64), darwin (amd64, arm64), windows (amd64, arm64, 386), freebsd
(amd64, arm64), openbsd (amd64, arm64), netbsd (amd64, arm64), and android (arm64). Android is
detected in Termux or stock Android and selects `android/arm64`
directly (it does not fall back to `linux/arm64`; an Android host with
a different ABI is reported as unsupported). The script also pins its
allowlist to the active channel's manifest, so a platform absent from
the published release fails with an explicit list of available targets.

If the server cannot reach github.com, install links answer with an
explicit error (HTTP 503 naming the cause). Then either set
`--release-url` to a mirror with GitHub's layout, use a "full" build
(below), or publish agent binaries under `./data/releases/`
(`task release:dev` in a checkout) and restart the server.

## 4. Keep it running (Linux)

```bash
sudo platypus-server install --external-addr platypus.example.com:9443
```

`install` copies the binary to `/usr/local/bin`, writes
`/etc/systemd/system/platypus-server.service` and starts it:

- state in `/var/lib/platypus` (`StateDirectory`), service runs as a
  transient unprivileged user (`DynamicUser`), with systemd sandboxing;
- the KEK is created in `/etc/platypus/ca.kek` (root only) and handed
  to the service as a systemd credential, so the data directory never
  holds the key that decrypts the CA private keys;
- further settings go in `/etc/platypus/platypus.env` as `PLATYPUS_*`
  variables ([configuration reference](configuration.md)).

`--dry-run` prints the unit and the steps instead. The command only
works on Linux; elsewhere run `platypus-server` under your own service
manager, or use the container image.

Then: `journalctl -u platypus-server -f`, and the first-admin secret
is in `/var/lib/platypus/bootstrap.secret`.

## Going to production

The whole list, with TLS and network access, is in [hardening](hardening.md).

- Set `--external-addr` to the DNS name agents use; it is in the TLS
  certificate and in every install link.
- Keep the KEK off the data volume (`install` does this): a copy of the
  data directory plus `ca.kek` decrypts every CA private key. A bare
  `platypus-server` keeps it in `./data/ca.kek` and warns about it
  (`ca_kek_in_data_dir`).
- [Back up the server](backup.md) with one command, and keep the password of the
  backup elsewhere.
- Behind a TLS-terminating proxy, see `--listen-plain` in the
  [configuration reference](configuration.md); for metrics and probes,
  [observability](observability.md).

## Variants

- **Container images**: `ghcr.io/wangyihang/platypus-server` and
  `ghcr.io/wangyihang/platypus-agent` (linux/amd64, linux/arm64), tagged
  with the release version; `latest` follows final releases only.
  [Docker Compose](deploy-compose.md) runs the server image with an
  optional observability stack and reverse proxy.
- **Kubernetes**: the Helm chart `oci://ghcr.io/wangyihang/charts/platypus`
  (or `deploy/helm/platypus`), with an optional in-cluster
  observability stack, Argo CD examples and a kustomize base; see
  [Kubernetes](deploy-kubernetes.md).
- **Full build** (`scripts/task build:full` in a checkout): the web UI,
  the agent binaries and (after `scripts/task data -- v6`) the geo
  databases are embedded in the server, so it needs no network at all.
  It builds the UI and a signed dev agent release first (needs Node,
  `goreleaser` and `openssl`), and it is large
  (about 650 MB: agents for every platform are inside). Run
  `./build/platypus-server-full` and continue at step 2.
- **From source**: `scripts/task build`, see [CONTRIBUTING.md](../CONTRIBUTING.md#build-from-source).
