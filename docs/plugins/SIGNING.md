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
8. `go test ./internal/agent/plugin ./internal/api ./internal/server/...`
9. Commit `internal/server/sysplugins` and `docs/plugins/CROSS_PLATFORM.md`,
   and push.
10. Without the key, also later or by others: repeat `pnpm test:platforms` for
    the systems that `pnpm check` in `website/` names. It is red until then.

## Sign first, then refuse the old signatures

Up to v2.0.0-rc.1 a signature did not cover `plugin.yaml`. The change that
refuses such plugins (part B of #568) must reach `main` after this signing:

1. Sign and push, as above.
2. Merge part B. `TestPrebuiltPackagesVerify` is red until step 1 is done.
3. Release.

Hosts keep their unchanged plugins with the old signature. Those run on, also
after a restart or after somebody turns them off and on.

The other way round, a server built in between ships no system plugin. Hosts
keep what they have, but get no upgrades, and a new host gets none: no files,
no inventory. The server's log says how many it leaves out when the first host
connects. An agent
with part B on a server from before the signing refuses them as well. Nothing
is lost: the next server with signed plugins installs what is missing when the
hosts connect.

## What gets signed

Every plugin is built and signed again, so files of unchanged ones differ too.
Hosts keep those they have, as the version is the same.

`plugins:changes` compares sources, not the wasm in the server, which comes
from another compiler. Where a source differs under the same version it builds
both, without line numbers: a comment or a test is no change.
