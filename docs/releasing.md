# Releasing

For the maintainer. A release is cut from a commit on the maintainer's machine
with one command, `task release:all`; GitHub Actions is not needed for it, and no
workflow holds the signing key. When the release is
public, `desktop.yaml` adds the desktop packages to it; they are not signed
and not in `checksums.txt`.

**To make a release, follow the [checklist](release-checklist.md).** This page
explains what stands behind it.

## What a release contains

| Where | What |
| --- | --- |
| GitHub Release `vX.Y.Z[-rc.N]` | `platypus-server_<os>_<arch>[.exe]` and `platypus-cli_…` for linux, darwin, windows × amd64, arm64; `platypus-agent_<os>_<arch>[.exe]` for every platform the agent supports; `ip2region_v4.xdb`, `ip2region_v6.xdb`; `compose.yaml`, the quick Compose setup, and `platypus-compose.tar.gz`, the [full one](deploy-compose.md), both naming this version; `platypus-X.Y.Z[-rc.N].tgz`, the Helm chart, the same file as in the registry; `sbom.cdx.json`, the packages inside (CycloneDX); `checksums.txt` + `checksums.txt.sig`; `agent-manifest.json` + `agent-manifest.json.sig`; `release.json` + `release.json.sig`, what a server reads before an upgrade: the digests of the images, the database schema, and the oldest version without a known security problem; `release-signing.pub`; `install.sh`; `LICENSE`; `THIRD_PARTY_NOTICES.md` with the licence texts of all libraries, which the images (`/licenses`) and the desktop packages have too. Pre-releases (`-rc.N`) are marked pre-release. |
| `ghcr.io/wangyihang/platypus-server`, `ghcr.io/wangyihang/platypus-agent` | multi-arch (linux/amd64, linux/arm64) images tagged `vX.Y.Z[-rc.N]`; `latest` moves only when no higher final version is published, as for the *Latest* mark of the GitHub Release. The agents in the server image are, byte for byte, those of the GitHub Release. |
| `oci://ghcr.io/wangyihang/charts/platypus` | the Helm chart ([deploy-kubernetes](deploy-kubernetes.md)), version `X.Y.Z[-rc.N]`, appVersion (its default image tag) `vX.Y.Z[-rc.N]`, with its dependency charts inside. |

Binaries are static (`CGO_ENABLED=0`). Every binary reports the tag as
its version (`--version`, the `platypus_build_info` metric, agent
sysinfo); there is no version number in the source. A build that is
not given one reports `v0.0.0-dev+<commit>`.

### Build a release again

The binaries, the Compose files and the chart depend on the commit and the tag only: `task release` uses
the Go of `go.mod`'s `toolchain` line, strips paths, takes the dates from
the commit, and the `Dockerfile` pins its base images by digest. To
compare one with what was published, check out the tag and run

```bash
SKIP_IMAGES=1 scripts/task release:snapshot VERSION=v2.0.0
```

The release key is part of the server and the agent, and a snapshot uses a
throwaway one, so compare `platypus-cli_*` with `checksums.txt`; for the
others set `RELEASE_PUBKEY_B64` to the contents of
`scripts/release-signing.pub` and build them with the flags in
`.goreleaser.yaml`. Signatures, `agent-manifest.json` and
`sbom.cdx.json` carry the time or random ids and differ every time.

## Many hosts at once

`scripts/task test:many-hosts` lets 160 simulated hosts enrol within 30 seconds,
take a command and return after a restart of the server, on PostgreSQL. It fails
when a sign-in, the host list, a terminal, a command or a tag takes longer than
2 seconds. The server has only 5 connections to the database there, so that one that is
held too long shows. It takes about four minutes, needs Linux and Docker, and is one of the nightly tests
too. The tables, the server's log and what each stall waited for are in
`build/perf/results`. More about it: [performance](design/performance.md).

## The release signing key

A dedicated Ed25519 key, separate from the system-plugin key, signs
`checksums.txt` and `agent-manifest.json`. Its public half is baked
into the server (to verify what it downloads from the release: agent
binaries, geo data) and into the agents (to verify the manifest before
every self-upgrade), and `install.sh` holds a copy to check downloads
with. When the key changes, change `RELEASE_PUBKEY` there too; a test
compares the two.

### Create it once

```bash
scripts/task release:keygen
git add scripts/release-signing.pub
git commit -m "build(release): add the release signing public key"
```

This writes:

- `scripts/.release-signing.secret`: the secret key (PKCS#8 PEM, mode
  0600). Gitignored; it never leaves your machine except into backups.
- `scripts/release-signing.pub`: the public key, base64 of the raw 32
  bytes. Commit it; releases refuse to run without it.

`release:keygen` refuses to overwrite either file.

### Back it up

Right after keygen, store the secret somewhere offline and separate
from this machine, e.g. a password manager entry or an encrypted USB
stick:

```bash
gpg --symmetric --cipher-algo AES256 -o release-signing.secret.gpg scripts/.release-signing.secret
```

Every agent built from a release trusts exactly this key. Losing it
means agents in the field can no longer self-upgrade to new releases
(they would have to be reinstalled with binaries carrying a new key).
To restore, put the file back at `scripts/.release-signing.secret`
with mode 0600; `task release` checks that it matches the committed
public key. To keep it elsewhere, set `RELEASE_SIGNING_KEY` to the **path** of the file, never to the key itself.

If the key leaks, mint a new one (move the old files away first),
commit the new public key, release, and reinstall agents: they only
accept manifests signed with the key they were built with.

## What `task release:all` does

`scripts/release_all`, in this order. The first three publish nothing.

1. **Checks** (`release:check`). All problems at once: the tree and the commit, the date in the
   changelog, `main`, disk, programs, what the logins of `gh`, docker, helm and npm may do,
   the signing key, and whether the version is free on PyPI and npm.
2. **A rehearsal**, `scripts/release.sh --snapshot`, and the packages of both clients: built from
   `git archive` of the commit, tested, and installed once. They are compared with
   what PyPI and npm have of this version, file by file: the same is skipped, other content stops it.
3. **The stop.** It shows what goes where and what is for ever, takes the token of PyPI, and
   goes on when you type the version. There is no option that skips it.
4. **The tag**, signed if git has a `user.signingkey`.
5. **`task release`**, [below](#what-task-release-does): GitHub Release, images, chart.
6. **A look from outside** (`release:verify`), without your logins: signatures, the digests of the
   images against the signed `release.json`, the chart, `install.sh`, and both images started.
7. **The website and `main`** (`release:website`): `pnpm since`, `release:save`, `build` and `check`, a commit
   of `since.json` and `release.json`, and the push. Cloudflare builds the website from `main`.
8. **PyPI**, then 9. **npm** (`release:clients`).

What cannot be taken back comes late: a fault in 4, 5 or 6 stops everything after it. The
website, PyPI and npm do not wait for each other. They come in this order because
the website belongs to the main release and needs nobody, while npm waits for your one-time
code: without it, or with a fault of a registry, everything else is finished.

No file remembers how far it came. Each run asks GitHub, ghcr.io, PyPI and npm, so it can
be broken off at any moment and started again, also on another machine.

`go test ./scripts/release_all` breaks a run off at every call to the outside and starts it again.
The tests cannot reach a real registry; the top of `world_test.go` says why.

### The token of PyPI

Safest is a token **only for the project `platypus-client`**
([create one](https://pypi.org/manage/account/token/), *Scope: Project*): who steals it can upload
there and nowhere else. Make it for the release and delete it afterwards.

**Type or paste it when the command asks.** It is not shown, and stays in the memory of that one
program. Only `uv` gets it, in its environment; it is in no argument, file or log, and is hidden in
what `uv` writes.

`UV_PUBLISH_TOKEN` in the environment works too, and is less safe: Task and Go, which start the command,
then have the token in their environment as well, for as long as the release takes.
If you need it, take it from a password manager,
`UV_PUBLISH_TOKEN="$(op read …)" scripts/task release:all VERSION=…`, and never write the token
itself into the line or a shell profile.

npm uses your `npm login`; if it has ended when its turn comes, the command starts a new
one. npm itself asks for the one-time code.

## What `task release` does

`scripts/release.sh`, in this order:

1. checks that the tree is clean, that `HEAD` is tagged `VERSION` here and on
   GitHub, that `VERSION` is not published yet, that the chart and the release
   notes name it, and that the secret key matches `scripts/release-signing.pub`;
2. packages the chart with its dependencies from `Chart.lock`
   (`deploy/helm/deps.sh`), with version `X.Y.Z[-rc.N]` and appVersion
   `vX.Y.Z[-rc.N]`, and writes the Compose files with this version in them
   (`scripts/release_tool archives`);
3. runs goreleaser: builds the web UI bundle the server embeds, fetches
   the ip2region data, cross-compiles every binary with the version and
   the release public key linked in, writes the bill of materials
   (`scripts/sbom.sh`), the licence texts (`scripts/licenses`) and
   `checksums.txt`, signs it
   and writes + signs `agent-manifest.json`
   (`scripts/release_tool sign-release`), and uploads everything to a GitHub
   Release that is a **draft**: only the maintainers see it. Its text is
   [what is new](whats-new.md);
4. re-verifies the signed assets in `dist/`, and writes the files for
   [Homebrew and Scoop](#homebrew-and-scoop);
5. builds and pushes the server and agent images for linux/amd64 and
   linux/arm64 with `docker buildx`, tagged `VERSION` (plus `latest`
   if no higher final version is published), and compares the agents in the
   server image with those of step 3;
6. writes and signs `release.json` with the digests of these images
   (`scripts/release_tool describe`), and adds it to the draft;
7. pushes the chart;
8. pushes the tag `sdk/go/VERSION` on the same commit. It is the version of the
   [Go client](../sdk/go/README.md), which has a `go.mod` of its own;
9. makes the GitHub Release public, marked *Latest* by the same rule. That starts `desktop.yaml`, if Actions runs.

When a step fails, fix the cause and run the same command again. Until step 8
it replaces what the attempt before has left: the draft, the images and the
chart. After step 9 it refuses, as people may have downloaded the files. The tag of
step 8 stays: Go remembers for ever what a version was, so once it is pushed, a
change needs a new version. The
images and the chart are on `ghcr.io` for everybody from steps 5 and 7 on, though
nothing names them yet.

The version is named in many files: Compose files, chart, kustomize base,
install commands, website. `scripts/set-release.sh VERSION` changes all of
them, gives "Unreleased" in the changelog its version, and has the website
publish the docs of the release, to which its web UI links. The website's
`pnpm check` fails when they differ.

### With GitHub Actions instead

When Actions runs, **Actions → Publish the Python client** and **Publish the TypeScript
client** can upload too, with no token at all: under *Use workflow from* choose the tag, then approve. `release:clients`
afterwards says `there already`. The setup, once:

| | PyPI | npm |
|---|---|---|
| On the site, in the settings of the project | **Publishing**, add GitHub | **Trusted publisher**, GitHub Actions |
| owner, repository | `WangYihang`, `Platypus` | the same |
| workflow, environment | `pypi.yaml`, `pypi` | `npm.yaml`, `npm` |

On GitHub, make both environments under **Settings → Environments**: yourself under *Required reviewers*,
and under *Deployment branches and tags* only tags `v2.*`.

### Usage statistics

`USAGE_ADDRESS` in `scripts/release.sh` is where a released server sends its
[usage statistics](usage-statistics.md) if an administrator agrees. It is empty, and with that no server asks or
sends. Before it is set, the receiver has to be published and the privacy notice on the website complete:
[website/receiver/README.md](../website/receiver/README.md) has the steps. Snapshots, packages by others and own builds have no address.

### Homebrew and Scoop

`build/release/packages/` has a Homebrew formula and a Scoop manifest for
`platypus-cli`, with the sha256 of the release. After a final release, commit
`platypus-cli.rb` to the folder `Formula` of the tap, and `platypus-cli.json` to
the folder `bucket` of the bucket. Each is a repository of its own, which **does
not exist yet**; `docs/command-line.md` names neither until they do.

### Snapshots

`scripts/task release:snapshot` is the same pipeline and publishes nothing:
goreleaser `--snapshot`, all
binaries in `dist/`, signed with a throwaway key under
`build/release-snapshot/` (the real key is never read), verified, and
images built for this machine's platform into the local Docker as
`ghcr.io/wangyihang/platypus-{server,agent}:v0.0.0-snapshot-<commit>`.
Offline, placeholder geo files stand in for the ip2region download.
`SKIP_IMAGES=1` leaves the images out, `VERSION=` sets another version.
`scripts/task clean` removes `dist/` and `build/`.

## Local development releases

`task release:dev` still builds a dev agent tree under
`data/releases/`, signed with a dev key (`scripts/.agent-signing.*`),
for a server built from source. It is optional: a released server
fetches its agents from its own GitHub Release, and a "full" build
(`task build:full`, after `task release:dev`) embeds them.
