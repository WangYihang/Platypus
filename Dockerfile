# Stage 0: Build the React web UI bundle.
#
# The platypus-server embeds this bundle via //go:embed (see
# internal/webui/), so the Go builder needs the dist-web/ output staged
# under internal/webui/dist/ before `go build`. Doing it in a separate
# stage keeps the Go image free of Node and lets pnpm install cache on
# the lockfile alone.
# Base images are pinned by digest, so that a release can be built again;
# Dependabot moves them. The golang tag names the toolchain of go.mod: the
# image sets GOTOOLCHAIN=local, so its own Go is the one that is used.
#
# The build stages run on the build machine's platform ($BUILDPLATFORM)
# and cross-compile, so `docker buildx build --platform linux/amd64,linux/arm64`
# (the release images, scripts/release.sh) needs no emulation.
FROM --platform=$BUILDPLATFORM node:26-alpine@sha256:5f34ae846dc28d3666d2929d94301a3cf79ca946c36f467525ee869dfb171e33 AS frontend-builder
# As in the repository: the build reads docs/ for the guides under Help. Not below
# /src: the size limits take the first "src/" of a path as that of the web UI.
WORKDIR /platypus/desktop/frontend
# pnpm via corepack, at the version package.json names.
# desktop/frontend/pnpm-lock.yaml is lockfileVersion 9.0, the format
# pnpm 10 writes natively, so --frozen-lockfile stays strict. Node 25+
# no longer bundles corepack, so install it from npm first.
RUN npm install -g corepack@0.37.0 && corepack enable
COPY desktop/frontend/package.json desktop/frontend/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY desktop/frontend/ ./
COPY docs/ /platypus/docs/
COPY website/data/docs.yaml /platypus/website/data/
RUN pnpm run build:web

# Stage 1: Build the binaries
FROM --platform=$BUILDPLATFORM golang:1.27.5@sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a AS builder

WORKDIR /app

COPY go.mod go.sum ./
COPY sdk/go/go.mod sdk/go/go.sum ./sdk/go/
RUN go mod download

COPY . .

# Overlay the freshly built web bundle on top of the committed stub so
# //go:embed picks up the real frontend.
COPY --from=frontend-builder /platypus/desktop/frontend/dist-web/ ./internal/webui/dist/

# Pull the ip2region v4 + v6 xdb files. The Go binary stopped embedding
# them (saved ~11 MB v4 + ~36 MB v6 on the server binary) and now
# resolves them at runtime from <exec dir>/data/, the XDG data dir, or
# ./data/. We stage them under /out/xdb/ here and the server runtime
# stage copies both next to the binary so the loader's "<exec dir>/data/"
# probe finds them — without v6 the dual-stack public-IP geo lookup
# falls back to "classification only" for v6 addresses.
RUN ./scripts/fetch-ip2region.sh --v6 \
    && mkdir -p /out/xdb \
    && cp internal/ipinfo/data/ip2region_v4.xdb /out/xdb/ \
    && cp internal/ipinfo/data/ip2region_v6.xdb /out/xdb/

# Release builds pass the tag, commit, date and the release signing
# public key (scripts/release.sh); a plain `docker build` reports the
# dev version derived from the VCS stamp. The agents of a release are, byte for
# byte, those of goreleaser: the flags are the same, and there is no stamp.
ARG TARGETOS=linux
ARG TARGETARCH
ARG VERSION=
ARG COMMIT=
ARG DATE=
ARG RELEASE_PUBKEY_B64=
ARG USAGE_ADDRESS=
ARG RELEASE_SIGNED=0
# Agent binaries embedded in every server image so an amd64 server can
# bootstrap arm64 hosts and vice versa, plus macOS/Windows targets over
# the tunnel. Override with a space-separated os/arch list to include
# more of the goreleaser matrix (or trim the image).
ARG AGENT_TARGETS="linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64"
RUN set -eu; \
    ld="-s -w"; vcs=auto; \
    if [ -n "$VERSION" ]; then \
      ld="$ld -X github.com/WangYihang/Platypus/pkg/version.Version=$VERSION -X github.com/WangYihang/Platypus/pkg/version.Commit=$COMMIT -X github.com/WangYihang/Platypus/pkg/version.Date=$DATE"; \
      vcs=false; \
    fi; \
    srv="$ld"; agt="$ld"; \
    if [ -n "$RELEASE_PUBKEY_B64" ]; then \
      srv="$srv -X github.com/WangYihang/Platypus/internal/releases.PublicKey=$RELEASE_PUBKEY_B64"; \
      agt="$agt -X github.com/WangYihang/Platypus/internal/agent.SigningPublicKey=$RELEASE_PUBKEY_B64"; \
    fi; \
    if [ -n "$USAGE_ADDRESS" ]; then \
      srv="$srv -X github.com/WangYihang/Platypus/internal/usage.Address=$USAGE_ADDRESS"; \
    fi; \
    export CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH"; \
    go build -trimpath -ldflags="$srv" -o /out/platypus-server ./cmd/platypus-server; \
    go build -trimpath -buildvcs=$vcs -ldflags="$agt" -o /out/platypus-agent ./cmd/platypus-agent; \
    for target in $AGENT_TARGETS; do \
      os="${target%%/*}"; arch="${target##*/}"; \
      if [ -z "$os" ] || [ -z "$arch" ] || [ "$os" = "$arch" ]; then \
        echo "invalid AGENT_TARGETS entry: $target" >&2; exit 1; \
      fi; \
      ext=""; if [ "$os" = "windows" ]; then ext=".exe"; fi; \
      mkdir -p "/out/agents/$os/$arch"; \
      GOOS="$os" GOARCH="$arch" go build -trimpath -buildvcs=$vcs -ldflags="$agt" \
        -o "/out/agents/$os/$arch/platypus-agent$ext" ./cmd/platypus-agent; \
    done

# Stage every embedded agent binary as a minimal local release tree,
# outside /app/data: Docker copies what an image has at a mount target
# into a new volume once, and the agents of the first image would then
# hide those of every later one. This keeps a fresh server image self-contained: the distributor
# serves /v1/artifacts/<os>/<arch>/latest without needing a GitHub
# release download or an operator-populated data volume, and each
# server image can bootstrap agents of every embedded architecture.
RUN set -eu; \
    relver="${VERSION:-0.0.0-dev}"; \
    released_at="${DATE:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}"; \
    rm -rf /out/share; \
    mkdir -p /out/share/platypus/releases/manifest; \
    artifacts=""; \
    for target in $AGENT_TARGETS; do \
      os="${target%%/*}"; arch="${target##*/}"; \
      ext=""; if [ "$os" = "windows" ]; then ext=".exe"; fi; \
      src="/out/agents/$os/$arch/platypus-agent$ext"; \
      if [ ! -f "$src" ]; then echo "missing agent artifact: $src" >&2; exit 1; fi; \
      artdir="/out/share/platypus/releases/artifacts/${relver}/${os}/${arch}"; \
      mkdir -p "$artdir"; \
      cp "$src" "$artdir/platypus-agent$ext"; \
      chmod 0755 "$artdir/platypus-agent$ext"; \
      size=$(stat -c %s "$artdir/platypus-agent$ext"); \
      sha=$(sha256sum "$artdir/platypus-agent$ext" | cut -d' ' -f1); \
      key="artifacts/${relver}/${os}/${arch}/platypus-agent${ext}"; \
      entry=$(printf '{"os":"%s","arch":"%s","key":"%s","size":%s,"sha256":"%s"}' \
        "$os" "$arch" "$key" "$size" "$sha"); \
      if [ -n "$artifacts" ]; then artifacts="${artifacts},"; fi; \
      artifacts="${artifacts}${entry}"; \
    done; \
    printf '{"version":"%s","channel":"stable","released_at":"%s","artifacts":[%s]}' \
      "$relver" "$released_at" "$artifacts" \
      > /out/share/platypus/releases/manifest/stable.json

# Sign the embedded release manifest with the release key supplied as
# a BuildKit secret (scripts/release.sh passes it; it is never copied
# into a layer). Agents verify this signature before self-upgrading, so
# an unsigned tree would make the embedded agents unusable. A plain
# build without the secret drops the tree instead, letting the server
# fall back to the GitHub Release manifest.
RUN --mount=type=secret,id=release_signing_key \
    set -eu; \
    if [ "$RELEASE_SIGNED" = 1 ]; then \
      [ -s /run/secrets/release_signing_key ] || { echo "RELEASE_SIGNED=1 but release_signing_key secret is missing" >&2; exit 1; }; \
      [ -n "$RELEASE_PUBKEY_B64" ] || { echo "RELEASE_SIGNED=1 but RELEASE_PUBKEY_B64 is empty" >&2; exit 1; }; \
      go run ./scripts/release_tool sign-manifest \
        -secret /run/secrets/release_signing_key \
        -manifest /out/share/platypus/releases/manifest/stable.json; \
    else \
      rm -rf /out/share/platypus/releases; \
    fi

# Empty dir baked into the server image so a fresh `platypus_data`
# named volume mounted at /app/data inherits 65532:65532 from the
# image — Docker copies a mount target's image content & ownership
# into a new volume on first attach. Without this the volume comes
# up root:root and the distroless `nonroot` runtime can't open
# platypus.db (SQLITE_CANTOPEN).
RUN mkdir -p /out/data

# Stage 2: Server runtime
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5 AS server
LABEL org.opencontainers.image.source="https://github.com/WangYihang/Platypus"
WORKDIR /app
COPY --from=builder /out/platypus-server /usr/local/bin/platypus-server
# ip2region xdb at <exec dir>/data/ — first hit in the runtime
# resolution order, and unaffected by the platypus_data volume mount
# at /app/data (which would otherwise shadow it).
COPY --from=builder /out/xdb/ip2region_v4.xdb /usr/local/bin/data/ip2region_v4.xdb
COPY --from=builder /out/xdb/ip2region_v6.xdb /usr/local/bin/data/ip2region_v6.xdb
COPY --from=builder --chown=nonroot:nonroot /out/data /app/data
# The agents of this version: <exec dir>/../share/platypus/releases
# (internal/server/agent_releases.go). Empty without the release key.
COPY --from=builder /out/share/ /usr/local/share/
# A release build has the licence texts of the libraries in the second file
# (scripts/licenses); it takes the place of the one in the repository. The
# pattern lets a checkout without build/ build too.
COPY LICENSE THIRD_PARTY_NOTICES.md buil[d]/release/THIRD_PARTY_NOTICES.md /licenses/
# JSON logs (including lines forwarded by agents) go to stdout only,
# for the container runtime's log collector; no log file in the image.
ENV PLATYPUS_LOG_FILE=
USER nonroot:nonroot
EXPOSE 9443
ENTRYPOINT ["/usr/local/bin/platypus-server"]

# Stage 3: Agent runtime
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5 AS agent
LABEL org.opencontainers.image.source="https://github.com/WangYihang/Platypus"
WORKDIR /app
COPY --from=builder /out/platypus-agent /usr/local/bin/platypus-agent
COPY LICENSE THIRD_PARTY_NOTICES.md buil[d]/release/THIRD_PARTY_NOTICES.md /licenses/
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/platypus-agent"]

# Stage 4: Dev agent publisher
#
# Cross-compiles platypus-agent for the release matrix, signs the
# manifest with a dev Ed25519 key, and writes the result onto the
# shared platypus_data volume at /output/releases/ (mounted by the
# compose `agent-publisher` sidecar). The platypus-server's LocalStore
# reads the same path through PLATYPUS_DATA_DIR=/app/data, so a fresh
# `docker compose -f docker-compose.dev.yml up` lands a working
# enrollment flow without any extra credentials / object store. Not used in production —
# production releases run scripts/release-publish.sh from CI with a
# vault-stored signing key, then rsync the resulting tree onto the
# server's data volume.
FROM golang:1.27.5@sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a AS publisher
WORKDIR /workspace
# python3 + pyyaml are for the marketplace index.json generator the
# publisher entrypoint runs after building the example plugins. They
# add ~25 MB after caches and avoid pulling in a Go-based equivalent.
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        openssl ca-certificates \
        curl build-essential \
        python3 python3-yaml \
    && rm -rf /var/lib/apt/lists/*
# Rust toolchain for compiling the example wasm plugins. The publisher
# script `cargo build`s every plugin under plugins/ and examples/plugins/ for
# wasm32-unknown-unknown. Pinned to stable; bumping rustup just to
# chase a nightly is rarely worth it.
#
# Two CARGO_HOMEs at play:
#   - /usr/local/cargo (build-time)  — where rustup drops the proxy
#     binaries that delegate to RUSTUP_HOME. Read-only after install
#     so the runtime user can't tamper with the toolchain.
#   - /cache/cargo-home (run-time)   — where `cargo build` populates
#     the registry index + crate downloads. Owned by uid 65532 and
#     mounted as a docker volume so warm rebuilds skip the network.
# The runtime ENV below overrides CARGO_HOME to the writable cache;
# rustup's proxy binaries on PATH still resolve via $RUSTUP_HOME.
ENV RUSTUP_HOME=/usr/local/rustup \
    PATH=/usr/local/cargo/bin:$PATH
RUN curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs \
        | CARGO_HOME=/usr/local/cargo \
          sh -s -- -y --default-toolchain stable --target wasm32-unknown-unknown \
    && chmod -R a+rx /usr/local/cargo /usr/local/rustup
# Bind-mounted /workspace is owned by the host user (uid != 0) but the
# container runs as a non-root UID, so git refuses to read .git under
# its "safe.directory" rule and `go build` then fails on VCS stamping
# with `error obtaining VCS status: exit status 128`. Whitelisting any
# path is fine here — the publisher only ever sees source we ourselves
# bind-mount in.
RUN git config --system --add safe.directory '*'
COPY scripts/dev-publish-entrypoint.sh /usr/local/bin/dev-publish-entrypoint.sh
RUN chmod +x /usr/local/bin/dev-publish-entrypoint.sh
# Run as the same UID as the distroless `nonroot` server (65532) so
# files written into the shared platypus_data volume are owned by the
# user that later reads / replaces them — no runtime chown step. Each
# mount target is pre-created with 65532 ownership so Docker
# initializes the matching named volumes with the right perms on
# first attach, regardless of whether the publisher or the server
# runs first.
ENV HOME=/home/publisher \
    GOCACHE=/cache/go-build \
    GOMODCACHE=/cache/go-mod \
    CARGO_HOME=/cache/cargo-home
# CARGO_TARGET_DIR is intentionally NOT set globally — each example
# plugin gets its own per-plugin target dir from the entrypoint
# (BUILD_BASE_DIR/<plugin>/). Setting it globally would force every
# plugin's outputs into a shared dir, causing cross-plugin name
# collisions and breaking the staging logic that reads
# <plugin_dir>/target/ relative paths.
RUN mkdir -p /home/publisher /keys /output \
        /cache/go-build /cache/go-mod /cache/cargo-home /cache/cargo-target \
    && chown -R 65532:65532 /home/publisher /keys /output \
        /cache/go-build /cache/go-mod /cache/cargo-home /cache/cargo-target
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/dev-publish-entrypoint.sh"]
