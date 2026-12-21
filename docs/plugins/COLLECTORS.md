# Writing paginated collectors

A collector is a plugin method that gathers more data than fits in one
reply: every process's environment, every user's shell history, every
file under a tree. This guide shows the pattern the host inventory
collectors use, with `sys-env-linux` and `sys-command-history-linux`
(`examples/plugins/system/`) as worked examples. Read
[AUTHORS.md](AUTHORS.md) first; what the server does with their data is
in [host inventory](../host-inventory.md).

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
  it returned (`after_pid` / `next_after_pid`), `collect_env_files` an
  offset into its file list. Missing means the start.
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
makes progress. `fit_process_item` in `sys-env-linux` does the same for
a process: it keeps the metadata and drops variables (in sorted order)
until the item fits, and records how many it dropped.

Make sure a page always advances: an item that does not fit an empty
page must be shrunk or skipped, never left for the next page, or the
caller asks for the same position forever. `collect_env`
(`place_process`) cuts the command line of a process whose metadata
alone exceeds the page, leaving the environment at least half of the
room, and sets `cmdline_truncated`; one that still does not fit is
skipped. Both are named in the page's `errors`, and `next_after_pid`
moves past them (#511). Mark a shrunk item and say what was dropped,
so the result is never silently incomplete.

## The caller's loop

The server drives the collectors in `internal/inventory/collect.go`.
Whatever drives yours should bound the loop the same way:

- a maximum number of pages and of items or bytes in total, marking the
  result truncated when it stops early (the environment collection
  stops at 64 pages, 4 096 processes, 2 048 files or 16 MiB; history at
  200 pages or 50 000 entries);
- a no-progress check: stop when a page returns nothing and the cursor
  did not move;
- a timeout per call (`timeout_ms`, here 30 s, matching the manifest's
  `max_invocation_ms`) and one for the whole collection (2 minutes);
- error handling: `plugin_not_installed` and `plugin_disabled` are
  "not available here", anything else a failure.

### Trying a page by hand

`POST /api/v1/projects/{pid}/agents/bulk/plugin_call` (`rpc:invoke`)
calls one method; `payload` is base64 in both directions:

```sh
req=$(printf '{"cursor":"","max_entries":50,"max_bytes":65536}' | base64 -w0)
curl -s -X POST -H "Authorization: Bearer $PLATYPUS_TOKEN" \
  "$API/agents/bulk/plugin_call" \
  -d '{"agent_ids":["'$AGENT'"],"plugin_id":"com.platypus.sys-command-history-linux",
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
3. Try it against a real agent with the `plugin_call` loop above,
   including a page budget small enough to force many pages, a host
   with an unreadable file and one with a huge item.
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
     `internal/server/sysplugins/embedded/system-plugins/<id>/<version>/`;
     commit the staged files.
