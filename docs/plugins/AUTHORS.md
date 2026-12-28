# Writing Platypus plugins

This guide is for **plugin authors** — anyone building a new
extension that will be installed onto a Platypus agent. Operator-side
documentation (browse the marketplace, install on a fleet, audit
capability grants) lives in [USERS.md](USERS.md). The trust model
+ sandbox guarantees live in [SECURITY.md](SECURITY.md). A plugin can
declare settings in a `config:` block, also with secrets — see [CONFIG_AUTHORING.md](CONFIG_AUTHORING.md).

## Quick start

```sh
platypus-cli plugin new
```

The interactive wizard walks you through 5–6 questions (language,
plugin id, capabilities, optional config block) and emits a
buildable starter project. The generated `plugin.yaml` is
guaranteed to pass `platypus-cli plugin validate-manifest`; the
README inside the project carries the build / sign / install
recipe parameterised on your inputs.

For non-interactive use (CI / scripts), pass every required field
via flags:

```sh
platypus-cli plugin new \
    --id com.example.my-plugin --name "My Plugin" \
    --author-name "Jane" --author-email jane@example.com \
    --capabilities log,sysinfo --with-config ./my-plugin
```

The rest of this document covers the underlying spec — read it
when you outgrow the scaffold.

## TL;DR

A Platypus plugin is a single **WebAssembly module** plus a
`plugin.yaml` manifest, signed with **minisign Ed25519**. The same
artefact runs on every supported agent platform (linux/darwin/windows
× amd64/arm64/arm/...) — no per-target builds.

Plugins are written in **Rust** against the
[Extism PDK](https://extism.org/docs/concepts/pdk) — smallest
binaries, fastest startup, strongest type system. The scaffolder
(`platypus-cli plugin new`) and every shipped example
(`examples/plugins/*`, `plugins/system/*`) target Rust;
the bundled toolchain expects a `cargo build --release --target
wasm32-unknown-unknown` artefact.

## 1. Scaffold the project

Easiest: `platypus-cli plugin new`, or copy an example:

| Example | Shows |
|---|---|
| `examples/plugins/echo` | the smallest plugin there is |
| [nvidia-gpu](https://github.com/WangYihang/platypus-plugins/tree/main/nvidia-gpu) | a [report](#a-page-for-what-your-plugin-finds) from one [fixed command](#fixed-commands), tested with recorded outputs |
| [fail2ban](https://github.com/WangYihang/platypus-plugins/tree/main/fail2ban) | the same with a command that has to ask several times, and long lists |
| `examples/plugins/echo-stream` | a stream |

They need nothing else from this repository; the middle two have one of their own, with scripts to build and release. The plugins in `plugins/system` share crates that are not published, so
they cannot be built outside of it.

The structure for a Rust plugin is:

```
your-plugin/
  Cargo.toml          # crate-type=cdylib, depends on extism-pdk
  Cargo.lock          # commit it, see "A build that others can repeat"
  plugin.yaml         # Platypus manifest (id, version, capabilities, …)
  src/lib.rs          # one or more #[plugin_fn] exports
  README.md
```

Required toolchain:

```
rustup target add wasm32-unknown-unknown
go build -o build/platypus-cli ./cmd/platypus-cli   # for sign + verify
```

## 2. Write your code

Each RPC method is a `#[plugin_fn]` function:

```rust
use extism_pdk::*;
use serde::{Deserialize, Serialize};

#[derive(Deserialize)]
pub struct PingRequest { pub greeting: String }

#[derive(Serialize)]
pub struct PingResponse { pub reply: String }

#[plugin_fn]
pub fn ping(req: Json<PingRequest>) -> FnResult<Json<PingResponse>> {
    Ok(Json(PingResponse {
        reply: format!("hello, {}!", req.0.greeting),
    }))
}
```

The function name (`ping`) becomes the **method** the server calls
via `RpcRequest.plugin_call.method`. List every method you export in
your `plugin.yaml` under `rpc:` — methods not declared there are
rejected before reaching the wasm runtime, even if the binary
exports them.

### Calling host functions

The agent exposes a small set of capability-gated host functions in
the `platypus` namespace. Each requires a matching capability in your
manifest (and operator confirmation at install time):

| Host fn                         | Capability  | What it does                                      |
|---------------------------------|-------------|---------------------------------------------------|
| `host_log`                      | `log`       | Structured log line (always granted)              |
| `host_kv_get` / `host_kv_put`   | `kv`        | Per-plugin namespaced scratch on disk: 256 KiB a value, 1024 keys, 64 MiB in all |
| `host_fs_read`                  | `fs.read`   | Read a file under a manifest-allowlisted path     |
| `host_fs_read_range`            | `fs.read`   | Read up to 256 KiB of a file from an offset, or [send a range of any size](#sending-a-file-to-the-stream) |
| `host_fs_listdir_page`          | `fs.read`   | One page of a directory listing (see below)        |
| `host_fs_listdir`               | `fs.read`   | Legacy: first page only, as a bare array           |
| `host_fs_stat`                  | `fs.read`   | Stat a path under the same allowlist (owner `uid`/`gid` on unix, see [COLLECTORS.md](COLLECTORS.md#file-owners)) |
| `host_fs_readlink`              | `fs.read`   | Read a symlink's target without following it (see below) |
| `host_fs_write`                 | `fs.write`  | Create or replace a file under an allowlisted path (text only; `host_fs_write_range` takes any bytes) |
| `host_fs_write_range`           | `fs.write`  | Write base64-encoded bytes at an offset            |
| `host_fs_mkdir`                 | `fs.write`  | Create a directory, with `mkdirs` also its parents |
| `host_fs_chmod`                 | `fs.write`  | Change the mode of a file or directory             |
| `host_fs_delete`                | `fs.write`  | Delete a file, with `recursive` a directory and all in it |
| `host_fs_rename`                | `fs.write`  | Rename or move; both paths must be allowlisted     |
| `host_exec`                     | `exec`      | Run a command from the manifest's exact-path list  |
| `host_command`                  | `commands`  | Run a command line of the manifest by its name (Linux, see below) |
| `host_uname`                    | `sysinfo`   | Operating system and architecture; returns `{"os": "...", "arch": "...", "go_version": "..."}` |
| `host_home_dir`                 | `sysinfo`   | Home directory of the agent process user; returns `{"home": "..."}` |
| `host_http`                     | `net.http`  | Not available yet: always returns `capability_denied` |
| `host_process_spawn`            | `process`   | Start an allowlisted command, with or without a terminal; returns a handle |
| `host_process_relay`            | `process`   | Connect the process to the current stream until it ends |
| `host_process_kill`             | `process`   | End the process                                    |
| `host_net_dial`                 | `net.dial`  | Open a TCP connection to an allowlisted `host:port`; returns a handle |
| `host_net_relay`                | `net.dial`  | Connect a connection to the current stream until one side closes |
| `host_net_close`                | `net.dial` or `net.listen` | Close a connection or a listener    |
| `host_net_listen`               | `net.listen` | Listen on an allowlisted TCP address; returns a handle |
| `host_net_accept`               | `net.listen` | Wait for the next connection to a listener: takes the handle, or `{"handle": 1, "timeout_ms": 30000}`. Returns `accept_timeout` after 10 s unless set, then call it again. The time limit of the plugin's call (`max_invocation_ms`) runs on while it waits |
| `host_stream_read` / `host_stream_write` / `host_stream_close` | none | Read, write and end the stream the method was called for (see [streams](../design/streaming-abi.md), a draft) |

Bind them from Rust with the attribute `host_fn`:

```rust
#[host_fn("platypus")]
extern "ExtismHost" {
    fn host_command(name: String) -> String;
}

let answer = unsafe { host_command("status".into())? };
```

Every function but `host_log` and those for streams answers with JSON around what is described here:
`{"ok": true, "data": {…}}`, or `{"ok": false, "error": "capability_denied: …"}`. `agent.rs` of the example
[fail2ban](https://github.com/WangYihang/platypus-plugins/tree/main/fail2ban) is a small reader for it.

`host_log` takes a number and an offset, which the attribute cannot express: `platypus-cli plugin new` writes the
import for it. If you make hundreds of calls in one invocation, import the others in that way too and free each
result, as `plugins/shared/collector/src/wasm.rs` does: the attribute frees none, and every call gets slower with
what is not freed.

### Sending a file to the stream

A plugin that serves `STREAM_TYPE_FILE_READ` (only one that comes with Platypus may) can let the agent answer, which is
some ten times faster than reading and writing each piece. Write nothing
yourself and call `host_fs_read_range` once, with `to_stream`:

```json
{"path": "/var/log/big.log", "offset": 0, "length": 1073741824, "to_stream": true}
```

The agent checks the path as always. It sends the `FileReadResponse` with size
and mode, then at most `length` bytes (0: up to the end) as `FileChunk`s, the
last one with `eof`, and answers `{"sent": 1073741824}`. Bytes that are added to
the file meanwhile are not sent.

If the answer is an error, look at `sent`:

- Without it nothing was sent: write a `FileReadResponse` with the error.
- With it the header and so many bytes were sent: write a last `FileChunk` with
  the error and `eof`.

An older agent ignores `to_stream` and returns the first 256 KiB as `data`, with
`size` and `mode` but without `sent`. Send the header and the data yourself and
ask for the rest, and your plugin works with every agent. The feature
`fs_read_to_stream` tells them apart, but you need not require it.

### Running commands and capturing output

`host_exec` runs one command from your manifest's exact-path allowlist
and returns its exit code, stdout and stderr as a JSON object. Each
captured stream is bounded: the request may set `max_output_bytes`, and
the agent keeps only that many bytes per stream. When it is absent (the
default for any build that predates the cap) the agent applies a
generous default of 16 MiB, so a command that floods — package lists,
`journalctl`, `log show`, Windows event logs — can no longer grow the
agent's memory without limit.

**The tail is kept.** When a stream exceeds the cap the agent discards
the *start* and keeps the last `max_output_bytes`, because the end of a
command's output (the final log lines, the error that ended it) is
almost always what a plugin needs. The response then sets
`stdout_truncated` / `stderr_truncated` so you can tell. A truncated
stream may begin mid-line; parse tolerantly (skip the first partial
line) as the shipped system plugins do.

```json
{ "command": "/usr/bin/journalctl", "args": ["-o", "json"],
  "timeout_ms": 25000, "max_output_bytes": 4194304 }
```

Setting `max_output_bytes` is a hint on older agents: a build before
this cap ignores the field, applies no limit, and never sets the
truncated flags. If your plugin *must* have the cap enforced or must
read the truncated flags, require the `exec_max_output` feature flag
(see below). If you only want to lower the default as insurance and can
live with an older agent ignoring it, you need not require it.

### Fixed commands

If you know the arguments when you write the plugin, prefer `commands` to `exec`: the operator approves whole
command lines, not a program with any arguments.

```yaml
runtime: { os_targets: [linux] }            # and type, entry, abi as always
requires_features: [fixed_commands]
capabilities:
  commands:
    - name: postgresql-sizes
      program: [/usr/bin/psql]              # the first that exists
      args: ["-X", "-w", "-c", "SELECT 1"]  # printable ASCII only
      user: postgres                        # optional; then the agent has to be root
      timeout_seconds: 8                    # 1 to 60
      max_output_kb: 256                    # 1 to 4096, for stdout and stderr each
```

`host_command` takes the name as a plain string and answers like `host_exec`. An error with
`cannot_switch_user` says that the agent is not root, `unsafe_program` that others than root could
change the program, *no such file* that none of them exists ([rules](SECURITY.md#fixed-commands-commands)).
A program with file capabilities (`getcap`) is not refused, and has them also as another `user`.

- **At the time limit** the answer is no error: `exit_code` is -1, `stderr` ends with `timed out after 8 s`, and what
  the program wrote until then is there.
- **There are no placeholders.** If a program has to be asked once for each of something, a short fixed line for
  `/bin/sh` can do that, as in the example `fail2ban`. Whoever installs the plugin reads that line: keep it short, and use
  double quotes in it, as the dialog puts single ones around it.

### Listing directories

`host_fs_listdir_page` takes a JSON request and returns one page of
entries, by default in byte-wise name order:

```json
{"path": "/var/log", "cursor": "", "limit": 1000}
```

```json
{"entries": [{"name": "a.log", "is_dir": false, "size": 12, "mtime_unix": 1700000000, "mode": 420}],
 "next_cursor": "djE6YS5sb2c"}
```

`limit` defaults to 1,000 and is clamped to 10,000. Pass `next_cursor`
back as `cursor` for the next page; it is empty on the last page. The
cursor is opaque and names a position in the sorted order, so it stays
valid when entries are added or removed between calls. Loop until
`next_cursor` is empty or your plugin has seen enough entries, so its
memory is bounded by one page rather than by the directory's size.

Name order has a cost: every page re-reads the whole directory on the
agent, so walking an n-entry directory in pages of k costs O(n²/k).
Plugins that only need every entry once (scans, audits, `/proc`) should
ask for filesystem order instead:

```json
{"path": "/proc", "order": "fs", "cursor": "", "limit": 1000}
```

```json
{"entries": [...], "next_cursor": "czE6NDI6Nw", "order": "fs"}
```

The agent opens the directory on the first request and keeps it open
for the rest of the current plugin call, returning pages straight from
`readdir`, so a full walk reads each entry once (O(n)) and holds one
page in memory. Rules:

- Entries come in no particular order. Sort what you collect if your
  output should not depend on it.
- `next_cursor` is valid only within the same plugin call. Every
  directory still open closes when the call returns, fails or times out,
  so a cursor cannot be saved and resumed in a later call or resumable
  segment (keep what you need, such as a pid list, in your own state
  instead). A cursor from another call is rejected with `invalid_cursor`.
- At most 64 listings may be open at once in one call; opening another
  fails with `too_many_open_listings`. A listing read to the end (empty
  `next_cursor`) closes itself. If you stop early, release it with
  `{"path": ..., "order": "fs", "cursor": "<next_cursor>", "close": true}`,
  but only when the page said `"order": "fs"`.
- Permission checks are the same as in name order: the path must be
  under `fs.read`, after resolving symlinks.
- Agents that do not know `order` ignore it and answer in name order
  with a name cursor, without the `order` field. Treat `next_cursor` as
  opaque and loop until it is empty, and the same code works on both,
  only slower on the old agent. An unchanged cursor is not the end.
  Agents that support it advertise the
  `listdir_stream` feature flag; you don't need to require it.

The system plugins' `walk_dir_pages` helper (for example in
`plugins/system/sys-info/src/lib.rs`) implements this loop,
including the release on early stop.

For browsing across calls (the file browser's sorted pages with a total
and page jumps), ask for a browse snapshot:

```json
{"path": "/var/log", "order": "snapshot", "snapshot": "", "offset": 0, "limit": 100,
 "sort": "size", "desc": true, "dirs_first": true, "hide_hidden": false, "filter": "log"}
```

```json
{"entries": [...], "order": "snapshot", "snapshot": "b1.…", "total": 289113, "dir_total": 289200,
 "offset": 0, "taken_at_unix_nano": 1765880000000000000, "has_more": true}
```

The agent reads the directory once and keeps `{name, type}` per entry,
sorted by name (natural, case-insensitive), outside the plugin. Pass the
returned `snapshot` back to read further pages of the same point-in-time
view: each page is a slice plus an `lstat` of its entries. `sort` is
`name` (default), `size`, `mtime`, `mode` or `type`; the first three
`lstat` every entry once per snapshot. `filter` (case-insensitive
substring) and `hide_hidden` cover the whole snapshot, and `total`
counts what matches. Snapshots are capped (1,000,000 entries each,
64 MiB across all of them with least-recently-used eviction, 90 s idle);
an expired or evicted id is rebuilt transparently and the reply carries
the new id. A snapshot only serves the plugin, path and `fs.read`
allowlist it was built for. A directory over the caps gets
`"too_large": true` and a page in filesystem order; continue with
`"fs_order": true` and an `offset`, which cannot sort, filter or count.
Agents that support snapshots advertise the `listdir_snapshot` feature
flag; others answer in name order without `"order"`.

`host_fs_listdir` (plain path in, bare array out) is kept for older
plugins. It returns only the first 10,000 entries in name order and
gives no cursor; new plugins should use `host_fs_listdir_page`.

### Reading symlinks

`host_fs_readlink` takes an absolute path (a plain string, like
`host_fs_stat`) and returns the link's contents exactly as readlink(2)
gives them:

```json
{"target": "/srv/app"}
```

The target is never followed or checked: it may be relative, dangling,
or outside your allowlist, and for `/proc` magic links it may not be a
path at all (`pipe:[123]`, `mnt:[4026531840]`) or may end in
` (deleted)`. Reading what it points to is a separate `host_fs_*` call
with the usual checks.

The check is on the link path itself. The path is cleaned (so `..`
cannot climb out of the allowlist), every directory above the link is
resolved, and the resolved directory plus the link's own name must be
inside `fs.read.paths`. So a link under an allowed directory is
readable wherever it points, while `/allowed/dir-symlink/link`, where
`dir-symlink` leads out of the allowlist, is denied. Errors:
`not_a_symlink`, `readlink: ... no such file or directory`,
`capability_denied: ...`.

`host_fs_readlink` is newer than the other `fs` functions; importing it
holds your plugin back from agents that predate it (next section).

### Host functions and older agents

The agent resolves a plugin's imports when it loads it, so a build that
imports a host function an agent does not register cannot load there.
Each agent therefore reports the host functions it registers and a few
feature flags (`internal/agent/plugin/support.go`). The server reads
the import section of your wasm and will not install a build on an agent
that lacks something it imports. The agent keeps the version it has, and
the plugin page shows the reason, for example
`v2.0.3 held back: needs agent upgrade: missing host_fs_listdir_page`.
Agents that report nothing (built before this check) are assumed to have
every host function except `host_fs_listdir_page`. A manual, marketplace
or system install of such a build is refused with HTTP 409 and
`"code": "needs_agent_upgrade"`. Imports from `extism:host/user` or any
other unknown module are refused on every agent. Logic lives in
`internal/plugincompat`.

So importing a new host function raises the agent version your plugin
needs.

Some dependencies don't show up as imports, such as a new field in a
typed response that an older agent's bridge would reject. Declare those
in `plugin.yaml` as feature flags, and the server gates on them the same
way (`missing feature <name>`):

```yaml
requires_features:
  - typed_response_unknown_fields   # agent ignores unknown response fields
  - plugin_continuation             # agent knows the resumable-job field
  - exec_max_output                 # host_exec enforces max_output_bytes + truncated flags
  - fixed_commands                  # host_command; required with capabilities.commands
  - fs_read_to_stream               # host_fs_read_range sends to the stream; better fall back, see above
  - fs_stat_owner                   # host_fs_stat / listdir entries carry uid and gid (unix)
```

The known flags are the `Feature*` constants in
`internal/plugincompat/support.go`. Agents ignore this key, so declaring
it is safe on any agent version.

### What the sandbox refuses

WebAssembly's linear memory means anything not exposed via a host
function is impossible to do. Out of the box:

- **No filesystem syscalls** beyond `host_fs_*`.
- **No network** beyond `host_net_*`, and only to and from the
  addresses in the manifest. `host_http` does not work yet.
- **No commands** beyond the manifest's lists for `exec`, `commands` and `process`.
- **No threads** (pure single-threaded execution).
- **No clocks beyond what extism's runtime provides.**

If you need something else, open an issue against `WangYihang/Platypus`
proposing a new host function.

## 3. Write the manifest

`plugin.yaml` is the contract between your plugin and the operator.
Every field that affects security is operator-visible at install time.

```yaml
api_version: 1                              # only 1 is accepted today
id: com.acme.disk-monitor                   # reverse-DNS, globally unique; not com.platypus.*
                                            # for the directory: io.github.<account>.<plugin>
name: Disk Monitor
version: 1.4.2                              # strict semver MAJOR.MINOR.PATCH
author:
  name: Acme Corp
  email: plugins@acme.example
license: Apache-2.0
homepage: https://github.com/acme/platypus-disk-monitor
description: |
  Watches disk usage on every mounted filesystem and reports
  thresholds back via the Platypus event stream.

runtime:
  type: wasm
  entry: disk_monitor.wasm                  # built artefact filename
  abi: extism/1

rpc:
  - name: scan
    request:  { proto: ScanRequest }
    response: { proto: ScanResponse }
    proto_descriptor: descriptor.binpb      # optional; informational

capabilities:
  fs.read:
    paths: [/proc/mounts, /sys/block]       # exact paths or directory roots
  exec:
    commands: [/usr/bin/df]                 # exact paths, no wildcards

resources:
  max_memory_mb: 32                         # wazero memory cap, per instance
  max_invocation_ms: 5000                   # ceiling of a call; for a stream see below
  # max_instances: 1                        # optional, see below

signature:
  algo: minisign-ed25519                    # only algorithm in MVP
  key_id: <16-hex-chars>                    # your publisher key id
  sig_file: disk_monitor.wasm.minisig
```

**A stream may last longer than `max_invocation_ms`.** It lives as long as
its peer, its process or its file, for days if need be. The limit counts only
while your method does something other than wait to read or write the stream
(or relay a process or connection), and starts anew each time data moved. So a
stream method that computes for `max_invocation_ms` without reading or writing
is ended.

**Several instances serve your plugin at once.** The agent compiles
each plugin once and runs calls and streams on a small pool of wasm
instances (default 4, or 16 for a plugin with `streams`), so a long stream
does not hold up short calls. All streams together leave one instance free
for calls, if there are two or more; further streams wait for their turn.
Each instance has its own linear memory: a `static`, `thread_local!`
or other global in your wasm is per instance, not per plugin, and a
call may land on a different instance than the previous one. Caches
that any instance can rebuild (compiled regexes, a log-once set) are
fine. State that must be shared between calls belongs in the KV store
(`host_kv_get` / `host_kv_put`). A plugin that cannot work that way
sets `resources.max_instances: 1` (at most 16): every call and stream
then runs on one instance, one at a time. The agent also caps the pool
so that instances × `max_memory_mb` stays within 512 MiB, and an
instance whose call fails (a trap, a timeout, an error return) is
discarded rather than reused.

**A plugin nobody uses is unloaded.** Five minutes after its last call or
stream ended, the agent drops the instances and the compiled module, and
what your globals held. The next call loads it again, about 0.1 s for a
small plugin. It stays loaded with `max_instances: 1`, and while a process
or connection it opened is still open. Close what you no longer need: an
instance has at most 128 processes, and 128 connections and listeners, open
at a time, and gets `too_many_open_handles` for more.

**Capability declarations are an upper bound.** The operator
installing your plugin ticks each capability separately; if they
deny `exec`, `host_exec` calls return `capability_denied` even
though your manifest requests it. Make every capability worth its
cost.

`capabilities.fs.write.paths` accepts absolute paths or a leading
`~/...` (for example `~/.platypus`), expanded at runtime against the
home directory returned by `host_home_dir`. Symlinks are resolved
before the allowlist check, and `..` components in a `~/...` entry
are rejected at manifest validation.

### A page for what your plugin finds

A plugin with a method `report` gets the button **Show report** on the **Plugins** page of a host, and an entry in
the side list of the host. The method changes nothing and answers with a JSON object:

```json
{"size_bytes": 2048, "disks": [{"level": "warning", "name": "sda", "ends_unix": 1798479636}]}
```

- A list of objects is a table, everything else a line. Values are shown as text.
- The end of a name says what a number is: `_unix`, `_bytes`, `_seconds`, `_percent`.
- `level` is `ok`, `warning` or `critical`.
- Everything is shown in your order. Put `notes` before a list that may be long.

- A number without such an end gets separators, as in 12,345. Send a pid, a port or an id as text.
- `null` is shown as a dash, and a column with nothing but `null` is left out. So say `null` for what is not known,
  never 0, and why in a list `notes` with `about` and `note`.
- The page shows 1,000 rows of a table. An answer over 1 MiB does not arrive at all: set a limit, and say what is left out.

**Headings and languages.** From Platypus 2.10.0 on, the page calls `report` with the language it is shown in, `{"lang": "zh"}` or
`{"lang": "en"}`; before, with `{}`. Write your notes in that language, and in English for every other one. With `_labels` you give
your keys their headings, also in English, for example to name a unit that the page does not know:

```json
{"_labels": {"cards": "显卡", "temperature_celsius": "温度（°C）"}, "cards": [{"name": "Tesla T4", "temperature_celsius": 41}]}
```

- Send `_labels` only when you were asked with `lang`: an older page shows it as data.
- A heading is plain text of at most 60 characters. A key without one gets the word that the web UI has for it, such as
  `name`, `address`, `version` or `notes` (`desktop/frontend/src/i18n/locales/*/pluginReport.json`), or else the key itself: `failed_total` reads *Failed total*.
- Values are never translated, except the three levels and the codes in that file. The rest of the page keeps its own words.

The name and the description of the plugin are in the manifest, in English and, if you like, in Chinese. The signature covers them:

```yaml
translations:
  zh:
    name: 磁盘监控                   # at most 60 characters
    description: 监控每个文件系统的使用情况。   # at most 4,000
```

Leave out what is the same in both; the English one is shown then. The install dialog always shows the English name and the id too.
Agents and servers before 2.10.0 ignore the block.

The name has at most 60 characters, the author 100 and the description 8,000. Invisible characters, such as those that turn the
direction of writing, are refused there and in paths, hosts and commands: when you sign, in the directory, and at an install.

The call may take 30 seconds. More is in [the design](../design/optional-plugin-pages.md).

## 4. Test it

Host functions exist only in WebAssembly. Keep them behind `#[cfg(target_arch = "wasm32")]`, let the rest take their answers as
arguments, and `cargo test` runs on your machine. The best input is a recorded output of the real program; say where it comes from.

## 5. Generate a publisher key

If you don't already have one:

```
platypus-cli plugin keygen \
    --out-secret  ~/.platypus/keys/me.secret \
    --out-public  ~/.platypus/keys/me.pub
```

The public key id goes into your manifest's `signature.key_id`; `plugin sign --set-key-id` writes it. It is spelled in two
ways, the same 8 bytes in one order (`keygen`, the server) or the other (`--set-key-id`, minisign), and both are accepted. The secret stays on your build machine — never
checked in, never published.

The public key (`me.pub`) travels with every install: the agent
verifies your signature with it and pins it to its key id on first
use, so a later install under the same key id with a different key is
refused (`publisher_key_conflict`). One key can sign all your plugins. Keep a copy of the secret
in a safe place: without it you need a new key, and every host has to approve that change. Keep using one key per key id; to
change keys, generate a new pair, which has a new key id. System
plugins are signed with the system publisher key compiled into the
agent (`internal/server/sysplugins/embedded/system-plugins/publisher.pub`).

## 6. Build + sign + ship

```
# Build to WebAssembly
cargo build --release --target wasm32-unknown-unknown

# Validate the manifest
platypus-cli plugin validate-manifest plugin.yaml

# Sign the manifest and the artefact together
platypus-cli plugin sign \
    --key  ~/.platypus/keys/me.secret \
    --manifest plugin.yaml \
    --wasm target/wasm32-unknown-unknown/release/disk_monitor.wasm
```

The signature covers `plugin.yaml` too: ship exactly the file you signed,
and sign again after any change to it, under a new `version`. `--set-key-id`
writes your key's id into the manifest first. `platypus-cli plugin verify`
checks the result as a server does.

### A build that others can repeat

Without more, the wasm holds the paths of your machine, such as `/home/anna/.cargo/registry/…`. They are nobody's
business, and nobody else can build the same file. So leave them out, commit `Cargo.lock`, and name your
compiler in the README:

```
RUSTFLAGS="--remap-path-prefix=${CARGO_HOME:-$HOME/.cargo}=/cargo --remap-path-prefix=$PWD=/src" \
    cargo +1.93.0 build --release --locked --target wasm32-unknown-unknown
```

The same compiler then makes the same bytes in any directory, and a reviewer can compare them with your release.

### Signing with minisign

You can sign with [minisign(1)](https://jedisct1.github.io/minisign/) and a key
of its own instead. Sign the wasm, with a trusted comment of exactly this form:

```
minisign -S -s me.key -m disk_monitor.wasm \
    -t "platypus-plugin:1 com.acme.disk-monitor@1.4.2 manifest-sha256:$(sha256sum plugin.yaml | cut -d' ' -f1)"
```

You now have three files ready to ship:

```
plugin.yaml
disk_monitor.wasm
disk_monitor.wasm.minisig
```

Distribution paths:

- **Direct install** onto one agent, by you or an operator with
  `plugins:manage`. An administrator has to trust your key first, once, under **Admin → Plugin publishers**
  ([more](USERS.md#trusting-a-publisher)); until then the server answers `publisher_not_trusted`. It takes the three files plus your `me.pub`, either from the
  host's **Plugins** view (**Install from files**: pick or drop the four
  files, review the manifest and grant capabilities) or from the
  command line:

  ```
  export PLATYPUS_TOKEN=pat_...   # Account → Tokens in the web UI
  platypus-cli plugin install \
      --server https://platypus.example.com \
      --project <project-id> --agent <agent-id> \
      --pubkey ~/.platypus/keys/me.pub --grant all \
      .
  ```

  The CLI checks the signature and `signature.key_id` locally, grants
  capabilities only with `--grant` (`all` or a comma list) and prints
  the agent's install phases. Both refuse a `.pub` whose key id is not
  the manifest's `signature.key_id`. Both use the REST endpoint
  described in [USERS.md](USERS.md#installing-on-one-agent), which you
  can also call yourself.

- **Bulk install** of the same four files on the hosts ticked in the host
  list (**Install plugin…**), or on every host with a tag:
  see [USERS.md](USERS.md#installing-on-many-agents).

- **The official directory** (from v2.10.0): a pull request adds your plugin to the
  directory of the Platypus website, after a check and a review; see
  [PUBLISHING.md](PUBLISHING.md).

- **System plugin** (you're a Platypus maintainer): drop the three
  files under
  `internal/server/sysplugins/embedded/system-plugins/<plugin_id>/<version>/`.
  They are built into the server, which installs those meant
  for a host when its agent connects. [SIGNING.md](SIGNING.md) has the
  steps.

A build may have a wasm of up to 64 MiB, a manifest of up to 1 MiB and a
signature of up to 8 KiB; the server refuses a larger one before it
sends it to an agent. The directory takes a wasm of up to 20 MiB.

## 7. Iterate

After install, the agent surfaces your plugin's stdout/stderr-style
log lines (everything you wrote with `host_log`) via the
`GET .../plugins/:id/logs` REST endpoint. Use it during development
instead of guessing what your plugin is doing inside the sandbox.

Versions are strictly compared: an in-place upgrade requires bumping
`version` in the manifest. The runtime's hot-load path tears down the
prior wasm instance and brings the new one up without a server-side
reconnect.

## See also

- [USERS.md](USERS.md) — installing + managing plugins as an operator
- [SECURITY.md](SECURITY.md) — the trust model + sandbox guarantees
- [COLLECTORS.md](COLLECTORS.md) — paginated collectors that stay under
  the 1 MiB reply limit (cursors, byte budgets, testing), after
  `sys-env-linux` and `sys-command-history-linux`
- [CROSS_PLATFORM.md](CROSS_PLATFORM.md) — per-OS plugin matrix +
  exemplar references for multi-backend dispatch (M5a `sys-pkg-linux`),
  shell-out + column parsing (M4a `sys-services-darwin`),
  `host_fs_read` + structured-text parsing (M3a `sys-net-linux`),
  and PowerShell injection-safe string builders (M4b `sys-services-windows`)
- `examples/plugins/` — complete plugins to copy from
- [Extism Rust PDK](https://extism.org/docs/concepts/pdk) — PDK
  reference for the toolchain
