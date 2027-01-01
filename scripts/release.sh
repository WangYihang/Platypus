#!/usr/bin/env bash
#
# release.sh — the whole release, for `task release` / `task release:snapshot`.
# Runs on the maintainer's machine today and unchanged in CI later.
# docs/releasing.md walks through it.
#
#   scripts/release.sh vX.Y.Z[-rc.N]              publish
#   scripts/release.sh --snapshot [vX.Y.Z]        build and verify everything, publish nothing
#
# Publish:
#   1. checks: clean tree, HEAD tagged VERSION here and on GitHub, VERSION not
#      published yet and named where it has to be (scripts/set-release.sh),
#      release key present and matching the committed scripts/release-signing.pub
#   2. packages the Helm chart, and writes compose.yaml and platypus-compose.tar.gz
#   3. goreleaser: static binaries, the files of step 2, the SBOM, the licence texts, checksums.txt and agent-manifest.json
#      signed with the release key, GitHub Release as a draft that only the
#      maintainers see (pre-release for -rc.N), with docs/whats-new.md as its text
#   4. verifies the signed assets in dist/, and writes the Homebrew and Scoop files
#      of platypus-cli to build/release/packages/
#   5. multi-arch images ghcr.io/wangyihang/platypus-{server,agent}:VERSION
#      (and :latest if no higher final version is published), docker buildx --push;
#      the agents in the server image have to be those of step 3
#   6. adds release.json to the draft: the digests of the images, the schema and
#      the oldest secure version (scripts/secure-from), signed
#   7. pushes the chart to oci://ghcr.io/wangyihang/charts
#   8. pushes the tag sdk/go/VERSION, the version of the Go client
#   9. makes the GitHub Release public
#
# When a step fails, run the same command again: until step 8 everything is
# replaced. After step 9 the script refuses. The tag of step 8 stays: Go keeps
# what a version once was, so another commit needs another version.
#
# Snapshot: the same steps with a throwaway signing key under
# build/release-snapshot/, goreleaser --snapshot, images built for this
# machine's platform only and loaded into the local docker, chart
# packaged but not pushed. Set SKIP_IMAGES=1 to leave images out.
#
# Environment:
#   RELEASE_SIGNING_KEY  secret key path (default scripts/.release-signing.secret)
#   IMAGE_REPO           image registry/owner (default ghcr.io/wangyihang)
#   CHART_REPO           chart OCI repo (default oci://ghcr.io/wangyihang/charts)
#   GITHUB_TOKEN         for goreleaser and gh; taken from `gh auth token` when unset

set -euo pipefail

cd "$(dirname "$0")/.."

PUB_FILE=scripts/release-signing.pub
IMAGE_REPO="${IMAGE_REPO:-ghcr.io/wangyihang}"
CHART_REPO="${CHART_REPO:-oci://ghcr.io/wangyihang/charts}"
CHART_DIR=deploy/helm/platypus
REPO=WangYihang/Platypus
# The receiver of the usage statistics (docs/design/usage-statistics.md). As
# long as this is empty, servers of a release ask nobody and send nothing.
USAGE_ADDRESS=""
NOTES_SOURCE=docs/whats-new.md
PLATFORMS=linux/amd64,linux/arm64

die() { printf '\033[31mrelease: %s\033[0m\n' "$*" >&2; exit 1; }
step() { printf '\n\033[1m==> %s\033[0m\n' "$*"; }

snapshot=0
if [ "${1:-}" = "--snapshot" ]; then
  snapshot=1
  shift
fi
VERSION="${1:-}"
if [ "$snapshot" = 1 ] && [ -z "$VERSION" ]; then
  VERSION="v0.0.0-snapshot+$(git rev-parse --short=12 HEAD)"
fi
[ -n "$VERSION" ] || die "usage: $0 vX.Y.Z[-rc.N]  |  $0 --snapshot [vX.Y.Z]"
[[ "$VERSION" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?(\+[0-9A-Za-z.]+)?$ ]] \
  || die "VERSION $VERSION is not vMAJOR.MINOR.PATCH[-pre], e.g. v2.0.0-rc.1"

need() { command -v "$1" >/dev/null || die "$1 not found: $2"; }
need goreleaser 'go install github.com/goreleaser/goreleaser/v2@latest'
need go 'https://go.dev/dl/'
need helm 'https://helm.sh/docs/intro/install/'
need cargo 'https://rustup.rs/ (for the licence texts of the plugins)'

preflight_publish() {
  [ -z "$(git status --porcelain)" ] || die "the working tree is not clean; commit or stash first"
  [ "$(git describe --tags --exact-match --match 'v*' 2>/dev/null || true)" = "$VERSION" ] \
    || die "HEAD is not tagged $VERSION: git tag -s $VERSION -m $VERSION"
  [ "$(git ls-remote origin "refs/tags/$VERSION" | cut -f1)" = "$(git rev-parse "refs/tags/$VERSION")" ] \
    || die "GitHub does not have this tag $VERSION: git push origin $VERSION"
  if ! grep -qx "appVersion: $VERSION" "$CHART_DIR/Chart.yaml" || ! grep -qF "$VERSION" "$NOTES_SOURCE" ||
    ! grep -qF "tag: $VERSION," website/data/docs.yaml; then
    die "$CHART_DIR/Chart.yaml, $NOTES_SOURCE or website/data/docs.yaml does not name $VERSION: scripts/set-release.sh $VERSION, before the tag"
  fi
  [ -f "$PUB_FILE" ] || die "$PUB_FILE is missing: run \`task release:keygen\` once and commit $PUB_FILE (docs/releasing.md)"
  RELEASE_SIGNING_KEY="${RELEASE_SIGNING_KEY:-scripts/.release-signing.secret}"
  # Not shown: it may be the key itself by mistake.
  [ -f "$RELEASE_SIGNING_KEY" ] || die "the release key is not there: RELEASE_SIGNING_KEY has to be the path of a file (default scripts/.release-signing.secret); restore it from your backup"
  go run ./scripts/release_tool check -secret "$RELEASE_SIGNING_KEY" -pub "$PUB_FILE" \
    || die "release key check failed (restore $RELEASE_SIGNING_KEY from your backup)"
  need gh 'https://cli.github.com/'
  if [ -z "${GITHUB_TOKEN:-}" ]; then
    GITHUB_TOKEN="$(gh auth token)" || die "no GITHUB_TOKEN and \`gh auth token\` failed"
    export GITHUB_TOKEN
  fi
  # A draft has no address by its tag, so what is found here is public.
  if gh api "repos/$REPO/releases/tags/$VERSION" >/dev/null 2>&1; then
    die "$VERSION is published already; what people have downloaded is not replaced"
  fi
  # A repair of an older version is not the latest release, nor its images.
  LATEST="$(gh api "repos/$REPO/releases?per_page=100" --jq '.[].tag_name' | go run ./scripts/release_tool latest -version "$VERSION")" \
    || die "cannot compare $VERSION with the published versions"
  need docker 'https://docs.docker.com/get-docker/'
  docker buildx version >/dev/null 2>&1 || die "docker buildx is required for the multi-arch images"
}

preflight_snapshot() {
  # Never touch the real key: a throwaway pair under build/ signs the
  # snapshot, so the whole signing path is exercised.
  local dir=build/release-snapshot
  rm -rf "$dir"
  mkdir -p "$dir"
  go run ./scripts/release_tool keygen -secret "$dir/signing.secret" -pub "$dir/signing.pub" >/dev/null
  RELEASE_SIGNING_KEY="$dir/signing.secret"
  PUB_FILE="$dir/signing.pub"
  # The geo databases are release assets. Offline, stand in placeholders
  # for this run only, so the rest of the pipeline can still be tried.
  if ! scripts/task data -- v6; then
    local xdb
    for xdb in internal/ipinfo/data/ip2region_v4.xdb internal/ipinfo/data/ip2region_v6.xdb; do
      if [ ! -s "$xdb" ]; then
        echo "snapshot placeholder, not a geo database" >"$xdb"
        PLACEHOLDERS+=("$xdb")
      fi
    done
    export GEO_PLACEHOLDERS=1
    printf '\033[33mnote: ip2region download failed; the snapshot ships placeholder geo files\033[0m\n'
  fi
  if [ ! -f scripts/release-signing.pub ]; then
    printf '\033[33mnote: scripts/release-signing.pub is missing; `task release` would refuse to run until `task release:keygen` has been run and the file committed.\033[0m\n'
  fi
}

# The commit's, in UTC and in the form of goreleaser's CommitDate.
DATE="$(TZ=UTC git show -s --date=format-local:%Y-%m-%dT%H:%M:%SZ --format=%cd HEAD)"
LATEST=false
PLACEHOLDERS=()
unset GEO_PLACEHOLDERS
cleanup() { [ ${#PLACEHOLDERS[@]} -eq 0 ] || rm -f "${PLACEHOLDERS[@]}"; }
trap cleanup EXIT

if [ "$snapshot" = 1 ]; then preflight_snapshot; else preflight_publish; fi

# describe [images]: release.json in build/release/, signed.
SECURE_FROM=scripts/secure-from
mkdir -p build/release
if [[ "$VERSION" == v0.0.0-* ]]; then
  SECURE_FROM=build/release/secure-from
  echo "$VERSION" >"$SECURE_FROM"
fi
describe() {
  go run ./scripts/release_tool describe -secret "$RELEASE_SIGNING_KEY" -version "$VERSION" \
    -secure-from "$SECURE_FROM" -dir build/release -images "${1:-}"
}
# Now, and not after an hour, if something in it is wrong.
describe || die "release.json cannot be made; see scripts/secure-from"

RELEASE_PUBKEY_B64="$(tr -d '\n' <"$PUB_FILE")"
# Pin the tag goreleaser uses: other tags in the clone (e.g. archive/*)
# are not valid versions and must not be picked by `git describe`.
export GORELEASER_CURRENT_TAG="$VERSION"
# Build with the Go of go.mod's toolchain line, not a newer one installed
# here, so that the same tag gives the same binaries anywhere.
GOTOOLCHAIN="$(sed -n 's/^toolchain //p' go.mod)"
export GOTOOLCHAIN
export PLATYPUS_VERSION="$VERSION" USAGE_ADDRESS RELEASE_PUBKEY_B64 RELEASE_SIGNING_KEY

step "helm chart $CHART_DIR"
# The chart's Grafana copies must match deploy/grafana, and its
# dependencies (Chart.lock) are packaged into the .tgz.
deploy/helm/sync-grafana.sh --check || die "run scripts/task gen -- helm and commit the result"
deploy/helm/deps.sh
# Chart version = release version without the "v"; appVersion is the
# chart's default image tag. Image tags cannot hold "+": snapshot versions
# use "-" there.
VERSION_TAG="${VERSION//+/-}"
CHART="build/release/platypus-${VERSION#v}.tgz"
helm package "$CHART_DIR" --version "${VERSION#v}" --app-version "$VERSION_TAG" -d "$(dirname "$CHART")"

step "Compose files"
# Packs the chart again too, and what is a release asset is what is pushed.
go run ./scripts/release_tool archives -version "$VERSION_TAG" -date "$DATE" \
  -chart "$CHART" -out build/release
export CHART

# The text of the GitHub Release: the page without its title, with links
# that work outside docs/, and each paragraph on one line: GitHub shows every
# line break of a release's text.
NOTES=build/release/notes.md
sed -E -e 1d -e "s#\]\(\.\./#](https://github.com/$REPO/blob/$VERSION/#g" \
  -e "s#\]\(([A-Za-z0-9/_-]+\.md)#](https://github.com/$REPO/blob/$VERSION/docs/\1#g" "$NOTES_SOURCE" |
  perl -0777 -pe 's/(?<=\S)\n *(?=[^\s#-])/ /g' >"$NOTES"

step "goreleaser $VERSION"
args=(release --clean --release-notes "$NOTES")
if [ "$snapshot" = 1 ]; then args+=(--snapshot); fi
goreleaser "${args[@]}"

step "verify signed assets"
go run ./scripts/release_tool verify -pub "$PUB_FILE" -dir dist
go run ./scripts/release_tool packages -checksums dist/checksums.txt -version "$VERSION" -out build/release/packages

build_images() {
  local commit tags target
  commit="$(git rev-parse HEAD)"
  for target in server agent; do
    tags=(-t "$IMAGE_REPO/platypus-$target:$VERSION_TAG")
    if [ "$LATEST" = true ]; then
      tags+=(-t "$IMAGE_REPO/platypus-$target:latest")
    fi
    local args=(
      --target "$target"
      --metadata-file "build/release/image-$target.json"
      --build-arg "VERSION=$VERSION"
      --build-arg "COMMIT=$commit"
      --build-arg "DATE=$DATE"
      --build-arg "RELEASE_PUBKEY_B64=$RELEASE_PUBKEY_B64"
      --build-arg "USAGE_ADDRESS=$USAGE_ADDRESS"
      --build-arg "RELEASE_SIGNED=1"
      --secret "id=release_signing_key,src=$RELEASE_SIGNING_KEY"
      --label "org.opencontainers.image.source=https://github.com/WangYihang/Platypus"
      --label "org.opencontainers.image.version=$VERSION"
      --label "org.opencontainers.image.revision=$commit"
      "${tags[@]}"
    )
    if [ "$snapshot" = 1 ]; then
      docker buildx build --load "${args[@]}" .
    else
      docker buildx build --platform "$PLATFORMS" --push "${args[@]}" .
    fi
  done
}

# The agents in the server image have to be, byte for byte, those of the release.
check_image_agents() {
  local image="$IMAGE_REPO/platypus-server:$VERSION_TAG" dir=build/release/image-agents
  local platform id platforms=("")
  if [ "$snapshot" = 0 ]; then IFS=, read -ra platforms <<<"$PLATFORMS"; fi
  for platform in "${platforms[@]}"; do
    rm -rf "$dir"
    id="$(docker create ${platform:+--pull always --platform "$platform"} "$image")"
    docker cp "$id:/usr/local/share/platypus/releases/artifacts/$VERSION" "$dir"
    docker rm "$id" >/dev/null
    go run ./scripts/release_tool image-agents -checksums dist/checksums.txt -dir "$dir"
  done
}

IMAGES=
if [ "${SKIP_IMAGES:-0}" = 1 ]; then
  step "images skipped (SKIP_IMAGES=1)"
else
  need docker 'https://docs.docker.com/get-docker/'
  step "images $IMAGE_REPO/platypus-{server,agent}:$VERSION_TAG$([ "$snapshot" = 1 ] && echo ' (local platform, not pushed)')"
  build_images
  check_image_agents
  IMAGES=server=build/release/image-server.json,agent=build/release/image-agent.json
fi

step "release.json"
describe "$IMAGES"
cat build/release/release.json

if [ "$snapshot" = 1 ]; then
  step "snapshot $VERSION done: assets in dist/, chart and release notes in build/release/, nothing published"
else
  gh release upload "$VERSION" --repo "$REPO" --clobber build/release/release.json build/release/release.json.sig
  step "push $CHART"
  helm push "$CHART" "$CHART_REPO"
  step "tag sdk/go/$VERSION"
  # Nothing to do when it is there; an error when it is on another commit.
  git push origin "refs/tags/$VERSION^{commit}:refs/tags/sdk/go/$VERSION"
  step "publish the GitHub Release"
  gh release edit "$VERSION" --repo "$REPO" --draft=false --latest="$LATEST"
  step "released $VERSION"
  [ "$LATEST" = false ] || echo "Homebrew and Scoop: commit the files of build/release/packages (docs/releasing.md)."
  echo "First release? Make the GHCR packages public once (docs/releasing.md)."
fi
