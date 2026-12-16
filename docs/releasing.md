# Releasing

For the maintainer. A release is cut from a tagged commit on the
maintainer's machine with one command, `task release`; CI can run the
same script later. The first release is **v2.0.0-rc.1**; v2.0.0 follows
once the rc has been checked on real hosts.

## What a release contains

| Where | What |
| --- | --- |
| GitHub Release `vX.Y.Z[-rc.N]` | `platypus-server_<os>_<arch>[.exe]` and `platypus-cli_…` for linux, darwin, windows × amd64, arm64; `platypus-agent_<os>_<arch>[.exe]` for every platform the agent supports; `ip2region_v4.xdb`, `ip2region_v6.xdb`; `checksums.txt` + `checksums.txt.sig`; `agent-manifest.json` + `agent-manifest.json.sig`; `release-signing.pub`; `install.sh`. Pre-releases (`-rc.N`) are marked pre-release. |
| `ghcr.io/wangyihang/platypus-server`, `ghcr.io/wangyihang/platypus-agent` | multi-arch (linux/amd64, linux/arm64) images tagged `vX.Y.Z[-rc.N]`; `latest` moves only on final releases. |
| `oci://ghcr.io/wangyihang/charts/platypus` | the Helm chart ([deploy-kubernetes](deploy-kubernetes.md)), version `X.Y.Z[-rc.N]`, appVersion (its default image tag) `vX.Y.Z[-rc.N]`, with its dependency charts inside. |

Binaries are static (`CGO_ENABLED=0`). Every binary reports the tag as
its version (`--version`, the `platypus_build_info` metric, agent
sysinfo); there is no version number in the source. A build that is
not given one reports `v0.0.0-dev+<commit>`.

## The release signing key

A dedicated Ed25519 key, separate from the system-plugin key, signs
`checksums.txt` and `agent-manifest.json`. Its public half is baked
into the server (to verify what it downloads from the release: agent
binaries, geo data) and into the agents (to verify the manifest before
every self-upgrade), and `install.sh` can check it.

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
   the release public key linked in, writes `checksums.txt`, signs it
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
Compose default `PLATYPUS_VERSION`) and run `scripts/task gen -- helm`
to re-render the kustomize base.

If a step after the GitHub Release fails (say the image push), fix the
cause and re-run just that part by hand; the commands are in
`scripts/release.sh`. Re-running the whole task would fail on the
existing GitHub Release.

### Try it first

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
