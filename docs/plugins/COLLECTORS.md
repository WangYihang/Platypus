# Writing paginated collectors

A collector is a plugin method that gathers more data than fits in one
reply: every process's environment, every user's shell history, every
file under a tree. This guide shows the pattern the host inventory
collectors use, with `sys-env-linux` and `sys-command-history-linux`
(`examples/plugins/system/`) as worked examples. Read
[AUTHORS.md](AUTHORS.md) first; what the server does with their data is
in [host inventory](../host-inventory.md).

`examples/plugins/shared/collector` is a library crate for the Linux
collectors: the file calls behind a trait with a fake for tests, the
accounts of `/etc/passwd` and `/home`, text cleaning, a page with its
budgets, a cursor over named sources, a file source that keeps warnings,
the crontab line format, and the socket tables of `/proc/net` with the
processes that have each socket. `sys-ssh-audit-linux`, `sys-cron-linux`,
`sys-autostart-linux`, `sys-containers-linux`,
`sys-credential-files-linux`, `sys-net-security-linux`,
`sys-pkg-audit-linux`, `sys-net-linux`, `sys-systemd-linux`,
`sys-hardware-linux`, `sys-devtools-linux` and `sys-git-repos-linux` use it.

`examples/plugins/shared/powershell` runs one PowerShell script and decodes
its answer, for `sys-pkg-audit-windows` and `sys-security-windows`. It is a
crate of its own because a change of `collector` is a new version of every
plugin that uses it.

`examples/plugins/shared/shell` puts a path of the host into a command that a
finding shows. Use it for every such command: anyone can choose a file name.

## The limits a page must fit

| Limit | Value | Where |
|---|---|---|
| One RPC reply on the agent link | 1 MiB, the plugin's JSON plus the protobuf around it | `link.FrameMaxBytes` |
| One `host_fs_read` | 4 MiB by default; larger files fail with `file_too_large` | agent plugin loader |
| One call | the manifest's `resources.max_invocation_ms`, and the caller's `timeout_ms` | manifest, caller |
| Memory | `resources.max_memory_mb` per instance | manifest |

A reply over 1 MiB is not cut: the agent cannot write the frame, the
stream closes and the caller gets an error and no data. So a collector
never returns "everything"; it returns one page whose size it has
measured, and the caller asks again.

## The page contract

Request and response, as `collect_history` has them:

```json
{"cursor": "", "max_entries": 500, "max_bytes": 400000}
```

```json
{"entries": [...], "next_cursor": "3:120", "done": false,
 "truncated": false, "files_total": 42, "files_scanned": 4, "errors": []}
```

- **A position to resume from.** `collect_history` uses an opaque
  cursor (`"<file index>:<entry index>"`), `collect_env` the last pid
  it returned (`after_pid` / `next_after_pid`, plus a `continuation`
  when a page ends inside a process, see
  [Splitting an item across pages](#splitting-an-item-across-pages)),
  `collect_env_files` an offset into its file list. Missing means the
  start.
- **Two bounds, both clamped.** An item count (`max_entries`,
  `max_items`) and a byte budget (`max_bytes`). The shipped collectors
  default to 400 000 bytes and clamp what a caller asks to
  16 384 – 700 000, which leaves room under 1 MiB for the envelope
  whatever the caller sends.
- **`done`**, so the caller does not have to guess from an empty page.
- **`truncated`** whenever anything was cut or skipped to fit, and per
  item when that item was (`environment_truncated` with
  `omitted_variables`, an entry's `truncated`).
- **Errors as data.** A file or process that cannot be read is reported
  (a bounded `errors` list, or `environment_error` on the item) and
  skipped; it does not fail the page. Bound the error list too: the
  history collector keeps at most 20 errors of 240 bytes.

## Choosing the cursor

| Kind | Example | Stable when the data changes between pages? |
|---|---|---|
| Key | `after_pid`: the next page starts after the last pid returned | Yes: new or exited processes never shift the rest. Needs a sortable key. |
| Position in a derived list | `offset`, `"<file>:<entry>"` | Only while the list is the same. Build it deterministically (the collectors sort paths through a `BTreeMap`) so each call rebuilds the same list. |

A page is a separate plugin call, possibly on another wasm instance
(see "Several instances serve your plugin" in AUTHORS.md), so nothing
in memory survives from one page to the next: every call re-derives its
input list from the cursor. That also means a `host_fs_listdir_page`
cursor in filesystem order cannot be carried in your own cursor, as it
is valid only within the call that opened it. Use the name-ordered
listing, or rebuild what you need, as `list_entries` in both
collectors does.

## Filling a page by bytes

Measure each item's serialized size before adding it, and stop when the
next one does not fit. `collect_history` (simplified):

```rust
let max_entries = clamp_entries(req.max_entries);
let max_bytes = clamp_bytes(req.max_bytes);
let (mut file_idx, mut entry_offset) = parse_cursor(&req.cursor);
let mut bytes_used = 64; // the response's own fields
while file_idx < candidates.len() {
    let parsed = parse_history(/* file file_idx */);
    while entry_offset < parsed.len() && entries.len() < max_entries {
        let remaining = max_bytes.saturating_sub(bytes_used);
        match fit_entry(&parsed[entry_offset], &candidates[file_idx], entry_offset, remaining) {
            Some((entry, size, trunc)) => {
                truncated |= trunc;
                entries.push(entry);
                bytes_used += size;
                entry_offset += 1;
            }
            // Nothing fits even in an empty page: skip it, or the
            // caller would ask for the same position forever.
            None if entries.is_empty() => { truncated = true; entry_offset += 1; }
            None => break, // full: this entry starts the next page
        }
    }
    if entry_offset < parsed.len() { break; } // page full mid-file
    file_idx += 1;
    entry_offset = 0;
}
```

`fit_entry` measures the entry with `serde_json::to_string(...).len()`,
cuts a command over 64 KiB, and, for the first entry of a page only,
shrinks an entry that still does not fit until it does, so every page
makes progress.

Make sure a page always advances: an item that does not fit an empty
page must be split, shrunk or skipped, never left for the next page, or
the caller asks for the same position forever. Mark a shrunk or
skipped item and say what was dropped in the page's `errors`, so the
result is never silently incomplete.

## Splitting an item across pages

Shrinking loses data. When an item is bounded but can be larger than a
page, split it instead, as `collect_env` does for a process (Linux
allows about 2 MB of command line and environment; a page is 400 KB)
(#521):

- A process that fits the page goes whole. One that does not fit what
  is left of the page but fits an empty one starts the next page. A
  larger one is split: the page carries its metadata and as much of its
  command line, then its environment (variables in key order), as
  fits, cutting an argument or a value where the budget ends, on a
  character boundary and with JSON escapes counted (`cut_json_str`).
- The page then ends with a `continuation` and `done: false`;
  `next_after_pid` is that process's pid:

  ```json
  {"processes": [..., {"pid": 812, "name": "java", "cmdline": ["java", "-cp", "/opt/a.jar:/op"], ...}],
   "next_after_pid": 812, "done": false,
   "continuation": {"pid": 812, "start_ticks": 1234567, "digest": "9f0c...",
                    "field": "cmdline", "index": 2, "offset": 14}}
  ```

  `field` is `cmdline` or `environment`, `index` the argument (or the
  variable in sorted key order) and `offset` the byte in it (in the
  variable's value) where the rest starts.
- The caller sends the continuation back unchanged in the next request
  (`{"after_pid": 812, "continuation": {...}, ...}`). That page starts
  with a chunk marked `"continued": true` that holds only the pid and
  the next part of the command line and environment, then goes on with
  the following processes, or ends inside the same process again.
- The caller joins the chunks: when the continuation's `field` was
  `cmdline` with an `offset` above 0, the chunk's first argument
  continues the last one; every other argument is appended; a variable
  that is already there continues (only the one a page cut can appear
  twice), the others are added.
- Each page re-reads `/proc`, so the continuation carries the process's
  start time (`start_ticks`, from `/proc/<pid>/stat`) and an FNV-1a
  `digest` of its command line and environment. If the process exited,
  its pid now belongs to another process, its command line or
  environment changed, or the position does not match, the plugin does
  not continue it: it notes why in `errors` and goes on after that pid.

The server (`collectEnvProcesses` in `internal/inventory/collect.go`)
checks each continuation before it sends it back: it must name the
page's last process, which must have been kept, with a known `field`
and a position that moves forward (the same `pid`, `start_ticks` and
`digest` as the last one and a later place, or a later pid), on a page
that is not `done`. A continuation that fails, a page that does not
start with the expected chunk, or the page or snapshot limit ends the
sequence: the process is stored with what arrived and marked incomplete
(`cmdline_truncated` and `environment_truncated`, or only the latter
when the command line was complete) and a note goes into the
snapshot's errors. The next request then asks for the processes after
that pid, so the plugin never resumes a sequence the server refused.

What still cannot be split is dropped with a note: a variable whose name
alone takes more than half a page (`omitted_variables`), or a process
whose metadata (executable, working directory) does not fit an empty
page.

## The caller's loop

The server drives the collectors in `internal/inventory/collect.go`.
Whatever drives yours should bound the loop the same way:

- a maximum number of pages and of items or bytes in total, marking the
  result truncated when it stops early (the environment collection
  stops at 128 pages, 4 096 processes, 2 048 files or 16 MiB; history at
  200 pages or 50 000 entries). Count split items in the page limit:
  128 pages leave room for 4 096 processes at 64 a page plus 16 MiB of
  large processes in 400 KB chunks;
- a no-progress check: stop when the cursor did not move (for
  `collect_env`, neither `next_after_pid` nor a continuation moved it);
- a timeout per call (`timeout_ms`, here 30 s, matching the manifest's
  `max_invocation_ms`) and one for the whole collection (2 minutes);
- error handling: `plugin_not_installed` and `plugin_disabled` are
  "not available here", anything else a failure.

### Trying a page by hand

`POST /api/v1/projects/{pid}/agents/bulk/plugin_call` (`rpc:invoke`)
calls one method; `payload` is base64 in both directions. It refuses the
collectors of the system plugins, whose results the inventory policy
masks ([permissions](../permissions.md#calling-a-plugin-by-id-and-method)),
so install the build you are trying under an `id` of your own:

```sh
req=$(printf '{"cursor":"","max_entries":50,"max_bytes":65536}' | base64 -w0)
curl -s -X POST -H "Authorization: Bearer $PLATYPUS_TOKEN" \
  "$API/agents/bulk/plugin_call" \
  -d '{"agent_ids":["'$AGENT'"],"plugin_id":"com.example.my-history",
       "method":"collect_history","payload":"'$req'","timeout_ms":30000}' |
  jq -r '.results[0].payload' | base64 -d |
  jq '{next_cursor, done, truncated, n: (.entries | length), errors}'
```

Pass `next_cursor` back as `cursor` until `done` is `true`. A row with
`error` (offline agent, plugin not installed, timeout) has no payload;
drop the last two filters to see it.

## Capabilities and `fs.read` scope

Declare the narrowest paths that hold your data. The environment
collector asks for `/proc`, `/etc`, `/home` and `/root`. The history
collector asks for `/etc/passwd`, `/home`, `/root` and, for homes
elsewhere (`/var/lib/postgresql`, `/srv/...`), one glob per standard
history file name (`/**/.bash_history`, `/**/.psql_history`, ...):
`*` stays within a path component and `**` crosses them, so those
homes give the plugin their history files and nothing else, rather than
all of `/var/lib` (#512). The agent resolves symlinks before checking
the allowlist ([SECURITY.md](SECURITY.md#path-allowlist-semantics-fsread)),
so a path that leads outside it is refused. Report what you could not
read instead of treating it like a missing file: the history collector
puts a note in the page's `errors` for a home it was denied, a file
that resolves outside its scope and a file over the read limit (only a
file that does not exist is silent), and the server shows them as the
status's `warnings`.

The path scope is part of the manifest, not of the operator's grant
(which names capabilities such as `fs.read`), so a new version with
wider paths applies once installed. For a system plugin the server
installs it on every agent after a server upgrade, with no new
confirmation; say so in the changelog. Narrow paths where you can: the
history collector reads only `/etc/passwd`, so it no longer asks for
all of `/etc`.

`host_fs_readlink` checks the link path, not its target, which is how
`sys-env-linux` reads `/proc/<pid>/exe` and `/proc/<pid>/cwd` without
having the targets in scope. Both collectors import
`host_fs_listdir_page`, so the server holds them back from agents that
predate it ([AUTHORS.md](AUTHORS.md#host-functions-and-older-agents)).

## File owners

`host_fs_stat` and every `host_fs_listdir(_page)` entry return `name`,
`is_dir`, `size`, `mtime_unix` and `mode` (permission bits plus
setuid, setgid and sticky). On unix agents that advertise the
`fs_stat_owner` feature they also return the owner's numeric `uid` and
`gid` from lstat(2), e.g.
`{"name":"authorized_keys","is_dir":false,"size":402,"mtime_unix":1766300000,"mode":384,"uid":1000,"gid":1000}`.
Windows agents and agents built before the feature omit both fields.
`0` is root, so test for the field being present, not for a non-zero
value, and report the owner as unknown when it is missing; do not list
`fs_stat_owner` in `requires_features` just to read it, or older agents
lose the whole collector.

A link has `"is_link": true`, its target in `link_target`, and its own
size and mode. Agents before #566 omit both fields (a link looks like a
file) and leave `mode` out when it is 0, so read a missing `mode` as
unknown.

## Example: many item types and a command

`sys-ssh-audit-linux` (#444) is a third example. The server's side is
`internal/inventory/ssh_audit.go`.

- `collect_ssh_config` returns one page of at most 400 KB. Each list has
  a share of the page; what does not fit is counted in a
  `response_truncated` warning. The effective settings come from
  `sshd -T`. When that fails (for example because `/run/sshd` does not
  exist), `effective.source` is `derived`: worked out from the files and
  the defaults in sshd_config(5), without the algorithm lists.
- `collect_ssh_keys` returns `items` of several types, told apart by
  `kind`, in account name order. Its cursor holds the account's name, so
  accounts added or removed between pages shift nothing, and a byte
  offset into an `authorized_keys` file, which is therefore not parsed
  again from the start for each page. A file that changed between pages
  gets a `file_changed` warning. Problems with one file are `warning`
  items rather than `errors`, so none is lost to the bound on that list.
  Those about no account have an empty `user` and come first. `errors`
  holds the few about the whole host, repeated on every page.
  A page also ends after 100 accounts or about 16 MiB of reading, so it
  can have few items, or none, with `done: false`: go on while
  `next_cursor` changes.
- The request's `skip_user` lets the server give up on one account that
  has too much and go on with the next: when the cursor is in that
  account, the page starts after it. A total limit alone would cost the
  accounts after it.
- Text a user controls is bounded and stripped of control characters,
  and a line that does not parse is reported by number and reason, never
  by content, since it may be a line of a private key.
- Whatever is left out is reported. A setting's value over 32 KiB is cut
  with a `value_truncated` warning that names the keyword. Lines of
  `/etc/passwd` that are not used are counted in one warning each for
  malformed lines, repeated names, oversized fields and NIS entries
  (`passwd_malformed_lines`, `passwd_duplicate_accounts`,
  `passwd_oversized_fields`, `passwd_nis_entries`), with line numbers but
  not the text. Other text that is cut has a `truncated` flag beside it
  or ends in `...[cut]`.
- A file whose size is 0 is not opened. `host_fs_stat` does not tell a
  FIFO from an empty file, and opening a FIFO that a user left in
  `~/.ssh` would block the agent.
- `host_fs_listdir_page` returns the mode of a symlink itself (always
  0777); `host_fs_stat` returns that of the file it leads to.
- A `fs.read` path without wildcards covers everything below it. To
  allow a directory's own mode and names but not its contents, the
  manifest uses globs that match one path component: `/home/*` for each
  home, `/roo?` for `/root`.

## Example: a command per item

`sys-hardware-linux` asks each disk with `smartctl`, which can hang on a
broken one. `src/smart.rs` gives a call 8 seconds and charges it to the page's
work (`page.charge`), so a page asks at most three disks and ends within
`max_invocation_ms`; the caller asks for the next page. What a command could
not say is a value of the item with a reason (`"missing": "standby"`), not a
warning: the server then keeps what it knew. `testdata/README.md` says which of
the recorded outputs are recordings.

## Example: logs read backwards

`sys-logins-linux` (#445) collects logins, failed logins, sudo and su.
The server's side is `internal/inventory/auth_events.go`. Its one method,
`collect_auth_events`, is an example
for data that has no end but has a time, newest first:

```json
{"sources": ["wtmp", "journal"], "since": {"wtmp": 1766300000},
 "now": 1766387000, "cursor": "", "max_items": 1000, "max_bytes": 400000}
```

```json
{"events": [{"event_key": "6435dc312497e676c6771674f61d9252", "source": "journal",
   "kind": "login", "ts_us": 1766386990123456, "service": "sshd",
   "user": "alice", "user_known": true, "success": true,
   "remote_ip": "192.0.2.1", "remote_port": 50022, "pid": 4242,
   "method": "publickey", "key_type": "ED25519", "key_fingerprint": "SHA256:..."}],
 "next_cursor": "eyJ...", "done": false, "truncated": false, "errors": [],
 "sources_status": [{"source": "journal", "path": "/usr/bin/journalctl",
   "available": true, "reason": "records start at 2025-12-19T08:00:00Z",
   "covers_from_ts": 1766131200}]}
```

- **Request.** `sources` are `utmp`, `journal`, `auth_log`, `wtmp` and
  `btmp`, all when empty. `since` is per source in seconds since 1970,
  inclusive, 30 days before `now` when missing (utmp: everything) and
  0 for everything. A plugin has no clock: without `now` it uses the
  newest time it finds on the host. A page with a `cursor` ignores all
  three.
  `without_failed: true` leaves out failed attempts to log in. It is not
  part of the cursor, so a caller can go on without them from any page.
- **Paging.** A page may have no events and `done: false`. Each source's
  status comes once, on the page that finishes it.
- **`covers_from_ts`** says how far back a source goes: everything it has
  from then on was read. It is in seconds, like `since`; at or before
  `since` means the whole time asked for is covered (reading stops
  there). When it is later, `reason` says so with `available: true`,
  because it is no error: the log may be that young, or older rotated
  files have names that are not looked for ("records start at ...; older
  rotated files were not found"). When something could not be read (no
  permission, `.xz`, a gzip file over 128 MiB, a missing number between
  rotated files), it stops at the oldest record newer than that, and
  `reason` says "not everything older could be read". For a log, the time
  is that of its oldest record, or of a rotated file last written before
  `since`; for the journal, that of an entry of root at most a week
  before `since`, or else of the first entry of the system's journal
  files. It is `null` when a source is not available, has no records, or
  its start is not known, when the agent sees only part of the journal,
  when the journal was read in place of a text log, and for utmp, which
  is not a history. Two things cannot be seen: a missing file between
  two dated ones, and a wrong clock after 2000 in a log's oldest record.
- **`event_key`** is a hash of the record and its source, so collecting
  again, in other pages or after a rotation, gives the same key. Records
  that are identical down to the second are numbered. The same login seen
  by two sources (wtmp and the journal) is two events with two keys.
  `since` can therefore overlap: store by key and ignore what is there.
- **`kind`** is `login`, `login_failed`, `logout`, `session_active`
  (utmp), `boot`, `shutdown`, `sudo`, `su`, and from sshd `invalid_user`,
  `login_denied`, `max_attempts`, `disconnect`, `session_opened`,
  `session_closed`, `pam_auth_failed` (also of sudo and su). One failed
  attempt can give several of these. Fields without a value are left out:
  `success`, `target_user`, `target_group`, `remote_host`, `tty`, `cwd`,
  `command`, `reason`, `count` (when the log says it happened more than
  once), `log_host` (the host name in a line of a text log, which may
  hold the lines of other hosts).
- **`flags`**: `<field>_truncated`; `ambiguous`, the message can be read
  in two ways, for example because a user name looks like the end of an
  sshd message (the address is then the one sshd wrote last);
  `env_omitted`, variables given to sudo, which are never returned;
  `unverified_sender`, a journal entry that did not come from the program
  it names. Lines in text logs cannot be checked like that: any local
  user can write one with `logger`.
- **Names typed as user names can be passwords.** `user_known: false`
  says that the name is not in `/etc/passwd`.
- **Files are read from the end** and reading stops after 200 records in
  a row that are older than `since`, so a btmp of several GB costs what
  the time asked for needs. One old record is not enough: a machine
  without a clock battery starts in 1970. The cursor holds the offset and
  a hash of the bytes after it; when they do not match, the file was
  rotated and is looked for under its other names, or else the log is
  started again, twice at most.
- **Rotated files are found by name** (`.1` to `.99`, `-YYYYMMDD` up to
  400 days back, each also `.gz`), because the manifest does not allow
  listing `/var/log`.
- **The journal** is read with `journalctl --reverse -n N --until`. The
  agent keeps the end of a command's output, so a listing that is too
  large loses its newest entries; it is then asked for again with fewer
  lines. Entries that share the time of the page's edge are told apart by
  journalctl's own cursor. The text logs are read only for the time
  before the journal's first entry, or in full when it has none of these
  programs or the agent may not see all of it.
- **Traditional syslog times** have no year and no zone. The year comes
  from the file's modification time and then from line to line, the zone
  from `/etc/localtime`; such events have `ts_inferred: true`.

Not read, and not reported as such: other programs that write to these
logs (login, cron, display managers), the getty, run-level and
clock-change records of wtmp and utmp, sshd lines without a user name,
sshd's "Disconnecting ..." lines (too many attempts have their own line),
the PAM session lines of sudo and su, and partial multi-factor logins.
sshd or sudo set to log to another facility than auth and authpriv is
not found in the journal.

## Adding an inventory kind on the server

The server collects each inventory kind on connect, on the schedule
and on demand, records its status and honours the policy switch that
turns automatic collection off. All of that walks one registry,
`registry` in `internal/inventory/kinds.go`. A new kind needs:

1. a `storage.InventoryKind*` constant (the name in
   `host_inventory_status.kind` and the policy's `collect` map);
2. its policy switch: a migration adding
   `collect_<kind> INTEGER NOT NULL DEFAULT 1` to `inventory_policies`,
   and an entry in `inventoryPolicyColumns`
   (`internal/storage/inventory_policy.go`);
3. a `KindSpec` entry: the collector plugin per host OS (the `""`
   entry is the fallback) and a `Collect` function that pages the
   plugin, stores the result and returns the collector's warnings;
4. the toggle's label in `COLLECT_KINDS`
   (`desktop/frontend/src/pages/settings/InventoryPolicyCard.tsx`) and
   the `InventoryKind` type in `desktop/frontend/src/lib/api/hosts.ts`.

`TestRegistry_Complete` fails when a registered kind has no policy
switch. A kind kept as one snapshot per host can store it through
`snapshotStore` (`internal/storage/host_snapshot.go`): create a table
with the columns of `host_env_snapshots` and wrap the store as
`EnvSnapshotRepo` does; payloads of 512 bytes or more are kept
gzip-compressed and a snapshot whose content hash is unchanged only
refreshes its timestamps.

## Checklist

1. Keep parsing and page budgeting in plain functions, and put host
   function calls behind `#[cfg(target_arch = "wasm32")]`, so they run
   under a native `cargo test` (both collectors start with
   `#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code, unused_imports))]`).
   Test at least: an oversized first item still fits, a page never
   exceeds `max_bytes`, a cursor round-trips, and each input format.
2. `scripts/task test -- rust` runs every plugin crate's tests;
   `scripts/task lint -- rust` builds them for wasm32 with warnings as
   errors.
3. Try it against a real agent with the `plugin_call` loop above
   (under an id of your own), including a page budget small enough to
   force many pages, a host with an unreadable file and one with a huge
   item. A method of a system plugin also goes into `systemPluginRules`
   (`internal/operations/plugin_calls.go`), marked as masked.
4. Bump `version` in `plugin.yaml`; the agent only replaces a plugin
   with a newer version.
5. Sign and ship:
   - your own plugin: `platypus-cli plugin sign` (or
     `scripts/task plugins -- <crate>` with `PLATYPUS_PUBLISHER_KEY`
     set), then install it from files on one host and, once it works,
     on a tagged group with the bulk install
     ([USERS.md](USERS.md#installing-on-many-agents));
   - a system plugin: `scripts/task plugins:stage` builds every crate
     under `examples/plugins/system/`, signs them with the system key
     (`scripts/.system-signing.secret`) and stages them under
     `internal/server/sysplugins/embedded/system-plugins/<id>/<version>/`.
     [SIGNING.md](SIGNING.md) has the steps. Until then hosts go without a
     new collector; add its id to the two lists in
     `TestReconcileSystemPlugins_PrebuiltEmbed`
     (`internal/api/plugin_sync_test.go`).
