# Signing the manifest with the code

**Status: accepted** (2026-12-22). [#568](https://github.com/WangYihang/Platypus/issues/568), step 4 of [the website](website.md). Step A is built, step B waits for the signing batch.

The signature of a plugin covers its wasm. It must also cover `plugin.yaml`: the id, the version and the permissions.

## Facts that shape the design

| Fact | Where | Consequence |
|---|---|---|
| A minisign file signs a second text, the trusted comment, together with the signature of the file. Our verifier has always checked it, and nobody reads it | `signing.go`, go-minisign | There is already a signed place for a hash |
| The agent takes three parts in a fixed order: manifest, wasm, signature | `install_receive.go` | A fourth file needs a new protocol, column, upload slot and cache entry |
| Only the CLI and the agent verify the wasm. The server compares the key id and checksums | `ops_plugin_publishers.go` | The server has to start verifying |
| `v2.0.0-rc.1` is released, with 40 plugins signed the old way | the tag | Installed plugins and agents of that build are real |
| A reconcile installs only when the version differs | `plugin_sync.go` | A plugin signed again under the same version does not reach hosts that have it |
| Manifests travel as bytes everywhere (base64, chunks, files) | API, CLI, web UI | A hash of the file is safe |

## What is signed

One signature, one file, as today. The trusted comment gets a fixed form:

```
trusted comment: platypus-plugin:1 com.example.disk@1.2.0 manifest-sha256:<64 hex digits>
```

The hash is over the bytes of `plugin.yaml`. Id and version are there for people; what counts is the hash.

| Other way | Why not |
|---|---|
| A second signature, `plugin.yaml.minisig` | Two signatures say nothing about belonging together. A new part in the protocol, database, API, upload dialog, cache and registry |
| One signature over both hashes | Agents of rc.1 refuse it: they expect the signature of the wasm |

Tried with the code of `v2.0.0-rc.1`: it accepts such a signature, and refuses it when the comment is changed. `minisign(1)` can set this comment too (`-t`), so an author does not need our CLI; a test signs and verifies with it both ways.

## One check

`plugin.VerifyPackage(key, manifest, wasm, signature)` in `internal/agent/plugin` replaces the separate steps. In this order:

1. The signature is right for the wasm and the comment.
2. The comment starts with `platypus-plugin:` and is **exactly** the one computed from this manifest. Any other text after that prefix is refused, also a later format.
3. The manifest is valid and names this key. The key is not asked of the old way: agents never checked it, and what is installed must keep loading.

A comment without the prefix is the **old way** and gives its own error, `ErrManifestNotSigned`, so that each caller says what it does with it.

| Who | When |
|---|---|
| CLI | `plugin sign` (checks its own result), `plugin verify`, `plugin install` before the upload |
| Server | In `checkPublisher`, which every install, upgrade, bulk task and preview passes; for system plugins once, when the bundle is read. A bad one is left out and logged |
| Agent | At install and at every load |
| Website | `inspect-plugin`, which already calls the agent's code |

The website's build also verifies in JavaScript; it gets the same comparison, and a test that both agree.

## Id, version and downgrades

- The manifest holds id and version, so the signature binds both. The server compares them with what was asked for, as the agent does today. An old version under a new number is refused.
- Cutting the hash out of the comment breaks the signature, so a new package cannot be turned into an old one.
- A real old signature stays valid for its wasm. That ends only when the old way is refused, so this must not take long.
- An old version under its own number is still a correctly signed package. The UI calls it a downgrade. That is not part of this work.

## Plugins signed the old way

| | Signed the old way | Signed the new way |
|---|---|---|
| **rc.1 agent** | As today | Installs and runs; the agent does not compare the hash, the server has done it |
| **New agent, already installed** | Keeps running, also after a restart; one warning at start in the agent's log with the number and the ids | Compared at every load |
| **New agent, install or upgrade** | Refused, `manifest_not_signed` | Compared |
| **New server, install or upgrade** | Refused, `manifest_not_signed`, before anything is sent | Compared |

- A refused upgrade leaves the running version alone. The next version signed the new way replaces it.
- A new agent on an rc.1 server keeps its plugins but gets no new ones from it. Upgrade the server first.
- Not possible any more: going back to a version signed the old way.
- Whoever signs their own system plugins (`<data-dir>/system-plugins/`) has to sign them again before the upgrade. The changelog says so.
- An author signs again under a **new version**. The registry refuses changed files of a listed version, and the server's cache holds the old signature.

There is no release that only warns. The one release with the old way is a pre-release, and a warning there would keep the gap open for one version more.

## Two steps

Step A and the batch are done: every system plugin on main is signed the new way. Refusing the old way before that would have left main without plugins.

| Step | What | When |
|---|---|---|
| **A** | Signing writes the hash; everybody compares it when it is there. The old way still installs, with a warning in the log. | Before the next signing batch |
| **Batch** | The owner runs `task plugins:stage` once. It already builds and signs every system plugin, so all get the new signature, with or without a new version. | After A |
| **B** | The old way is refused at install. A test fails if an embedded plugin is not signed the new way. | Right after the batch, **before the next release** |

## Signing

- `task plugins:stage` stays the one command. It signs the manifest it writes, after it put in the key id. At the end it verifies every staged package with `VerifyPackage`, says how many are signed the new way and fails if one is not.
- It stops when it does not find the system key, or finds another one, and says which key it looked for and where. `-- --new-key` makes one, for a rotation; it never replaces a key that is there.
- `platypus-cli plugin sign --key … --manifest plugin.yaml --wasm x.wasm`. `--manifest` becomes required, and the command refuses a manifest that names another key or another wasm; `--set-key-id` writes the key id into it first. `plugin verify` takes `--manifest` too. `--comment` goes away, as the comment now has a meaning.
- A changed manifest always needs a new signature. [SECURITY.md](../plugins/SECURITY.md) calls the opposite an advantage today; that goes.

## What changes

`signing.go`, `signature.go`, `install.go` and `loader.go` in `internal/agent/plugin`; `checkPublisher` and the reading of the system bundle; the CLI's `sign`, `verify` and `install`; the staging, re-signing and dev scripts; the error codes `manifest_changed` (A) and `manifest_not_signed` (B) with their texts in CLI and web UI; the website's check. No migration, no change of the protocol, nothing in `host_*.go`.

Tests: a changed permission, id, version or key id is refused by each of the four; a comment that is cut, doubled or of another format; an old package at install, upgrade and load; a plugin installed by rc.1 that survives the upgrade of its agent.

Docs: SECURITY, AUTHORS, PUBLISHING, and the texts on the website that say the manifest is not signed.

## Decided in review

1. The next release refuses the old way, without a release that only warns. It is a breaking change for people who sign their own plugins.
2. `plugins:stage` does not make a key by itself any more.
