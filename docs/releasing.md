# Releasing

For the maintainer. A release is cut from a tagged commit on the
maintainer's machine with one command, `task release`; GitHub Actions is
not needed for it ([what is different without](release-checklist.md#when-github-actions-does-not-run)),
and no workflow holds the signing key. When the release is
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
public key.

If the key leaks, mint a new one (move the old files away first),
commit the new public key, release, and reinstall agents: they only
accept manifests signed with the key they were built with.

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

### Usage statistics

`USAGE_ADDRESS` in `scripts/release.sh` is where a released server sends its
[usage statistics](usage-statistics.md) if an administrator agrees. It is empty, and with that no server asks or
sends. Before it is set, the receiver has to be published and the privacy notice on the website complete:
[website/receiver/README.md](../website/receiver/README.md) has the steps. Snapshots, packages by others and own builds have no address.

### The Python client

`platypus-client` goes to PyPI with a workflow that is started by hand, after
the release: **Actions → Publish the Python client → Run workflow**, and under
*Use workflow from* the tag, `v2.1.0` or later. It checks and builds
[`sdk/python`](../sdk/python/README.md) with the version of the tag, and waits for
your approval before it uploads. A version on PyPI cannot be replaced, only
followed by another one.

PyPI trusts the workflow itself (*trusted publishing*), so no token is stored
anywhere. Once, before the first time:

1. On GitHub, **Settings → Environments → New environment**, name `pypi`. Add
   yourself under *Required reviewers*, and under *Deployment branches and tags*
   allow only tags `v2.*`.
2. On [pypi.org](https://pypi.org), make an account with two-factor
   authentication.
3. There, open **Publishing** in the sidebar of your account and add a pending
   publisher for GitHub: project `platypus-client`, owner `WangYihang`,
   repository `Platypus`, workflow `pypi.yaml`, environment `pypi`.

A pending publisher does not reserve the name: that happens with the first
upload.

**While Actions does not run**, upload by hand, from a checkout of the release's tag. This needs Python 3.11, Java 11,
Go and Node.js:

```bash
scripts/task check -- python
scripts/task build VERSION=v2.1.0 -- python
python3 -m venv /tmp/publish
/tmp/publish/bin/pip install --require-hashes -r sdk/python/requirements-publish.txt
/tmp/publish/bin/pip install twine
/tmp/publish/bin/twine check --strict build/python/*
python3 -m venv /tmp/try && /tmp/try/bin/pip install build/python/*.whl
/tmp/try/bin/python -c 'import platypus_client'
/tmp/publish/bin/uv publish build/python/*
```

The last command asks for a user name, which is `__token__`, and a password: an API token from the account
settings of PyPI. It is not shown and not stored. For the first upload its scope has to be the *entire account*, as the
project does not exist yet; delete the token right after. Then add the trusted publisher in the project,
**Manage → Publishing**, with the values of step 3, and delete the pending one. All but the upload to PyPI was tried.

### The TypeScript client

`platypus-client` goes to npm in the same way, with **Actions → Publish the
TypeScript client**: [`sdk/typescript`](../sdk/typescript/README.md) with the version of the tag. A pre-release
gets the tag `next`, so that `npm install` does not take it.

npm trusts the workflow only for a package that exists. So the first version goes there by hand:

1. On [npmjs.com](https://www.npmjs.com), make an account with two-factor
   authentication.
2. In a checkout of the release's tag:

   ```bash
   scripts/task check -- sdk-ts
   scripts/task build VERSION=v2.1.0 -- sdk-ts
   npm install --prefix /tmp/try-npm build/sdk-ts/platypus-client-2.1.0.tgz
   (cd /tmp/try-npm && node -e 'import("platypus-client")')
   npm login
   npm publish --access public build/sdk-ts/platypus-client-2.1.0.tgz
   npm logout
   ```
3. In the settings of the package, under **Trusted publisher**, choose GitHub Actions: owner `WangYihang`,
   repository `Platypus`, workflow `npm.yaml`, environment `npm`. Forbid publishing with tokens there.
4. On GitHub, make the environment `npm` like `pypi` above.

All but `npm login`, the upload and the workflow was tried.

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
