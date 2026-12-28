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

## A plugin in the directory

The maintainer's own plugins for the directory live in
[platypus-plugins](https://github.com/WangYihang/platypus-plugins) and go the same way as those of other people
([PUBLISHING.md](PUBLISHING.md)), with a **publisher key**: never the system key, which the check refuses there. The
commands for the key and for each version are in [its README](https://github.com/WangYihang/platypus-plugins#release).
`scripts/release.sh` there prints the entry. Here, with the entry in `website/registry/<id>.yaml`:

```sh
scripts/task plugins:check
git add website/registry && git commit -m "feat(plugins): fail2ban 1.0.0 in the directory"
```

## The index of the plugin directory

The website and the servers take the plugins of other people only from a signed
list ([design](../design/plugin-directory.md)). Sign it when the registry has
changed, with the **system key**, which every server has compiled in:

```sh
git switch main && git pull                # nothing uncommitted
scripts/task plugins:check                 # also installs what the website needs
scripts/task plugins:index                 # shows what is new; y signs it
git add website/data/plugin-index.json website/data/plugin-index.json.minisig
git commit -m "chore(plugins): sign the index" && git push
```

`plugins:index` needs the system key at `scripts/.system-signing.secret`. It
shows what is new since the last index: plugins, keys, permissions, withdrawals.
Answer `y` only if you agree. The releases of the plugins have to be public by then, and their repository too.

While a release is made, from step 6 to step 11 of [the checklist](../release-checklist.md), commit nothing here
and push nothing to `main`. An index for the day of a release comes before step 3, without the `git push`: the release takes it along.

The website publishes the index with its next build, but not before v2.10.0 is
released; the build says `index: waits for its release` until then. Servers get
it within a day, or at once with **Sync index**. A build that finds a signature
that does not match stops and says so, and the website stays as it was.

`scripts/task plugins:index -- -check` verifies the index that is there, without
the key.

## Signatures over the wasm only

The server, the agent and the CLI refuse a plugin whose signature does not
cover `plugin.yaml` (#568). So never commit such a bundle: the server would leave it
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
