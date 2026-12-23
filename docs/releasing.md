# Releasing

For the maintainer. A release is cut from a tagged commit on the
maintainer's machine with one command, `task release`; CI can run the
same script later. No workflow holds the signing key. On a `v*` tag,
`desktop.yaml` adds the desktop packages to the release; they are not
signed and not in `checksums.txt`. The first release is **v2.0.0-rc.1**; v2.0.0 follows
once the rc has been checked on real hosts.

## What a release contains

| Where | What |
| --- | --- |
| GitHub Release `vX.Y.Z[-rc.N]` | `platypus-server_<os>_<arch>[.exe]` and `platypus-cli_…` for linux, darwin, windows × amd64, arm64; `platypus-agent_<os>_<arch>[.exe]` for every platform the agent supports; `ip2region_v4.xdb`, `ip2region_v6.xdb`; `sbom.cdx.json`, the packages inside (CycloneDX); `checksums.txt` + `checksums.txt.sig`; `agent-manifest.json` + `agent-manifest.json.sig`; `release-signing.pub`; `install.sh`. Pre-releases (`-rc.N`) are marked pre-release. |
| `ghcr.io/wangyihang/platypus-server`, `ghcr.io/wangyihang/platypus-agent` | multi-arch (linux/amd64, linux/arm64) images tagged `vX.Y.Z[-rc.N]`; `latest` moves only on final releases. |
| `oci://ghcr.io/wangyihang/charts/platypus` | the Helm chart ([deploy-kubernetes](deploy-kubernetes.md)), version `X.Y.Z[-rc.N]`, appVersion (its default image tag) `vX.Y.Z[-rc.N]`, with its dependency charts inside. |

Binaries are static (`CGO_ENABLED=0`). Every binary reports the tag as
its version (`--version`, the `platypus_build_info` metric, agent
sysinfo); there is no version number in the source. A build that is
not given one reports `v0.0.0-dev+<commit>`.

### Build a release again

The binaries depend on the commit and the tag only: `task release` uses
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
`.goreleaser.yaml`. Agents for Linux and Windows are compressed with `upx`
where the release was made with it. Signatures, `agent-manifest.json` and
`sbom.cdx.json` carry the time or random ids and differ every time.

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

## Cutting a release

Prerequisites: Go, Node + pnpm, `goreleaser`
(`go install github.com/goreleaser/goreleaser/v2@latest`), Docker with
buildx (no QEMU needed: the images cross-compile), `gh`
logged in (or `GITHUB_TOKEN`) with permission to create releases, a
`docker login ghcr.io` with a token that has `write:packages`, and
`helm` once the chart exists. Optional: `upx` (halves agent downloads).

```bash
git switch main && git pull
# update CHANGELOG.md: move "Unreleased" under the new version, commit
git tag -s v2.0.0-rc.1 -m v2.0.0-rc.1
git push origin main v2.0.0-rc.1
scripts/task release VERSION=v2.0.0-rc.1
```

`task release` (`scripts/release.sh`) then:

1. checks that the tree is clean, `HEAD` is tagged `VERSION`, and the
   secret key matches `scripts/release-signing.pub` (missing pub file:
   it stops and says so);
2. runs goreleaser: builds the web UI bundle the server embeds, fetches
   the ip2region data, cross-compiles every binary with the version and
   the release public key linked in, writes the bill of materials
   (`scripts/sbom.sh`) and `checksums.txt`, signs it
   and writes + signs `agent-manifest.json`
   (`scripts/release_tool sign-release`), and creates the GitHub
   Release with all assets;
3. re-verifies the signed assets in `dist/`;
4. builds and pushes the server and agent images for linux/amd64 and
   linux/arm64 with `docker buildx`, tagged `VERSION` (plus `latest`
   for a final release);
5. checks that the chart's copies of `deploy/grafana` are current,
   fetches its dependencies from `Chart.lock` (`deploy/helm/deps.sh`),
   and packages and pushes the chart with `--version X.Y.Z[-rc.N]
   --app-version vX.Y.Z[-rc.N]`, whatever `Chart.yaml` says.

`Chart.yaml` in the tree still names the previous release; the Git
variant of the Argo CD example and the kustomize base read it from
there. In the release commit, set `version` and `appVersion` in
`deploy/helm/platypus/Chart.yaml` to the new version (next to the
Compose default `PLATYPUS_VERSION`, `deploy/compose/quick/compose.yaml`,
`docs/install.md` and `RELEASE` in `website/site.config.mjs`; the website's
`pnpm check` fails when they differ) and run `scripts/task gen -- helm`
to re-render the kustomize base.

If a step after the GitHub Release fails (say the image push), fix the
cause and re-run just that part by hand; the commands are in
`scripts/release.sh`. Re-running the whole task would fail on the
existing GitHub Release.

### The Python client

`platypus-client` goes to PyPI with a workflow that is started by hand, after
the release: **Actions → Publish the Python client → Run workflow**, and under
*Use workflow from* the tag, such as `v2.0.0`. It checks and builds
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

### Try it first

Run the browser tests with the slow parts, which the default run leaves out
(waiting for a real alert on disk usage, about 4 minutes):

```bash
PLATYPUS_E2E_SLOW=1 scripts/task e2e:run
```

Then build the release:

```bash
scripts/task release:snapshot              # SKIP_IMAGES=1 to leave the images out
```

The same pipeline, publishing nothing: goreleaser `--snapshot`, all
binaries in `dist/`, signed with a throwaway key under
`build/release-snapshot/` (the real key is never read), verified, and
images built for this machine's platform into the local Docker as
`ghcr.io/wangyihang/platypus-{server,agent}:v0.0.0-snapshot-<commit>`.
Offline, placeholder geo files stand in for the ip2region download.
`scripts/task clean` removes `dist/` and `build/`.

## Manual release without GitHub Actions

`scripts/release.sh` runs entirely on the maintainer's machine: it does
not need GitHub Actions enabled. Use this path when Actions are disabled,
unavailable, or you simply prefer to publish by hand.

Prerequisites are the same as for `task release` (Go, Node + pnpm,
`goreleaser`, Docker with buildx, `gh` logged in, `helm`), plus logins
that can write to GHCR and the chart registry:

```bash
go install github.com/goreleaser/goreleaser/v2@latest
docker login ghcr.io -u WangYihang          # token with write:packages
helm registry login ghcr.io -u WangYihang   # for the OCI chart
gh auth status                              # repo scope, to create the GitHub Release
```

If this is the very first release, mint and commit the release signing
key first (see [the release signing key](#the-release-signing-key)):

```bash
scripts/task release:keygen
git add scripts/release-signing.pub
git commit -m "build(release): add the release signing public key"
```

### Prepare and tag the release commit

```bash
git switch main && git pull

# Move CHANGELOG.md "Unreleased" under the new version and commit it.
# If this changes the chart version, also update version/appVersion in
# deploy/helm/platypus/Chart.yaml and run:
scripts/task gen -- helm

git tag -s v2.0.0-rc.1 -m v2.0.0-rc.1   # annotated `-a` is fine without GPG
git push origin main v2.0.0-rc.1
```

Pushing the tag does not need to trigger anything; the next command is
the release.

### Dry-run first (publishes nothing)

```bash
scripts/task release:snapshot VERSION=v2.0.0-rc.1
# SKIP_IMAGES=1 skips the local image builds
scripts/task clean   # removes dist/ and build/
```

`release:snapshot` uses a throwaway signing key, builds all binaries,
verifies the signed assets, builds local-platform images and packages
the chart under `dist/`.

### Publish from the local machine

```bash
export GITHUB_TOKEN="$(gh auth token)"
scripts/task release VERSION=v2.0.0-rc.1
```

That runs `scripts/release.sh`: creates the GitHub Release, pushes the
multi-arch `platypus-server` / `platypus-agent` images, and pushes the
Helm chart to `oci://ghcr.io/wangyihang/charts`.

### If one step fails: run it by hand

After the GitHub Release is created, re-running `task release` fails on
the existing release. Re-run only the failed step.

Push the images:

```bash
VERSION=v2.0.0-rc.1
COMMIT=$(git rev-parse HEAD)
DATE=$(git show -s --format=%cI HEAD)
PUB=$(tr -d '\n' < scripts/release-signing.pub)

for target in server agent; do
  docker buildx build \
    --platform linux/amd64,linux/arm64 \
    --push \
    --target "$target" \
    --build-arg VERSION="$VERSION" \
    --build-arg COMMIT="$COMMIT" \
    --build-arg DATE="$DATE" \
    --build-arg RELEASE_PUBKEY_B64="$PUB" \
    --build-arg RELEASE_SIGNED=1 \
    --secret id=release_signing_key,src=scripts/.release-signing.secret \
    --label "org.opencontainers.image.source=https://github.com/WangYihang/Platypus" \
    --label "org.opencontainers.image.version=$VERSION" \
    --label "org.opencontainers.image.revision=$COMMIT" \
    -t "ghcr.io/wangyihang/platypus-$target:$VERSION" .
done
# For a final (non-rc) release also add -t ghcr.io/wangyihang/platypus-$target:latest
```

Package and push the chart:

```bash
VERSION=v2.0.0-rc.1

deploy/helm/sync-grafana.sh --check || scripts/task gen -- helm
deploy/helm/deps.sh
mkdir -p dist/helm
helm package deploy/helm/platypus \
  --version "${VERSION#v}" \
  --app-version "$VERSION" \
  -d dist/helm
helm push "dist/helm/platypus-${VERSION#v}.tgz" oci://ghcr.io/wangyihang/charts
```

If the GitHub Release step failed, run goreleaser locally (it needs the
same `GITHUB_TOKEN` and the tag checked out):

```bash
export GITHUB_TOKEN="$(gh auth token)"
export GORELEASER_CURRENT_TAG=v2.0.0-rc.1
export PLATYPUS_VERSION=v2.0.0-rc.1
export RELEASE_PUBKEY_B64="$(tr -d '\n' < scripts/release-signing.pub)"
export RELEASE_SIGNING_KEY=scripts/.release-signing.secret
export GOTOOLCHAIN="$(sed -n 's/^toolchain //p' go.mod)"
goreleaser release --clean
```

### After publishing

Make the GHCR packages public once (see
[After the first release](#after-the-first-release-make-the-packages-public)),
then check that anonymous pulls work:

```bash
docker pull ghcr.io/wangyihang/platypus-server:v2.0.0-rc.1
helm show chart oci://ghcr.io/wangyihang/charts/platypus --version 2.0.0-rc.1
```

## After the first release: make the packages public

GHCR creates new packages as **private**. Once, after the first
`task release`, open each package and make it public, or nobody can
pull the images or the chart:

1. https://github.com/users/WangYihang/packages/container/package/platypus-server
2. https://github.com/users/WangYihang/packages/container/package/platypus-agent
3. https://github.com/users/WangYihang/packages/container/package/charts%2Fplatypus
   (after the first release that has the chart)

For each: **Package settings → Danger Zone → Change visibility →
Public**, and under **Manage Actions access / Repository** link it to
`WangYihang/Platypus` so it shows on the repository page. Later
releases keep the visibility.

## Local development releases

`task release:dev` still builds a dev agent tree under
`data/releases/`, signed with a dev key (`scripts/.agent-signing.*`),
for a server built from source. It is optional: a released server
fetches its agents from its own GitHub Release, and a "full" build
(`task build:full`, after `task release:dev`) embeds them.
