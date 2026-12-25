# Signing the system plugins

For the maintainer who has the system key. Hosts get a changed system plugin
only when it is signed under a new version and in the server.

1. Start on an up-to-date `main` with nothing uncommitted and the full history
   (`git fetch --unshallow` if the clone is shallow).
2. Put the system key at `scripts/.system-signing.secret`. Git ignores it.
3. `scripts/task plugins:changes` lists what this signing ships. It has to end
   with `0 need a new version`.
4. `scripts/task plugins:changes -- -permissions` shows what those plugins may
   read, write or run from now on. Sign only if you agree.
5. `scripts/task plugins:stage` builds, signs and verifies all of them.
6. `(cd website && pnpm install && pnpm docs:matrix)` updates the platform table.
7. `scripts/task plugins:changes` says `0 new, 0 with a new version`.
8. `go test ./internal/pluginbundle ./internal/agent/plugin ./internal/api ./internal/server/...`
9. Commit `internal/server/sysplugins` and `docs/plugins/CROSS_PLATFORM.md`,
   and push.
10. Without the key, also later or by others: repeat `pnpm test:platforms` for
    the systems that `pnpm check` in `website/` names. It is red until then.

## The index of the plugin directory

The website and the servers take the plugins of other people only from a signed
list ([design](../design/plugin-directory.md)). Sign it when the registry has
changed, with the same key:

1. Start on an up-to-date `main` with nothing uncommitted, with the key in its
   place and `pnpm install` done in `website/`.
2. `scripts/task plugins:index` checks and downloads every package, and shows
   what is new since the last index: plugins, keys, permissions, withdrawals.
   Answer `y` only if you agree.
3. Commit `website/data/plugin-index.json` and
   `website/data/plugin-index.json.minisig`, and push. The website publishes
   them with its next build.

`scripts/task plugins:index -- -check` verifies the index that is there, without
the key.

## Signatures from before

Up to v2.0.0-rc.1 a signature did not cover `plugin.yaml`. The server, the
agent and the CLI refuse to install such a plugin (#568). Hosts keep the
unchanged plugins they have with the old signature. Those run on, also after a
restart or after somebody turns them off and on.

So never commit a bundle that is signed the old way: the server would leave it
out. `TestPrebuiltPackagesVerify` finds it. The server's log says how many it
leaves out when the first host connects.

## What gets signed

Every plugin is built and signed again. The same compiler makes the same bytes,
so the diff shows only the plugins that changed. The wasm in the server was made
with `rustc 1.93.0-nightly (53732d5e0 2025-11-20)`; if you sign with another one, write it here.
Files of unchanged plugins then differ too, and hosts keep those they have, as the version is the same.

`plugins:changes` compares sources, not the wasm in the server, which may come
from another compiler. Where a source differs under the same version it builds
both, without line numbers: a comment or a test is no change.
