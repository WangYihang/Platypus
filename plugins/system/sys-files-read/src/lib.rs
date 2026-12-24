// sys-files-read consolidates four older plugins into a single wasm:
//
//   list_dir + stat (RPCs)        ← was sys-listdir
//   read (stream pump)            ← was sys-file-read     (FILE_READ)
//   hash_files, file_contents     file integrity (integrity.rs)
//   newest_files                  the state of backups (newest.rs)
//   scan (stream pump)            ← was sys-file-scan     (FILE_SCAN)
//   archive (stream pump)         ← was sys-file-archive  (FILE_ARCHIVE)
//
// Capabilities required (declared in plugin.yaml):
//   fs.read with paths=["/"] — same posture as the four predecessors,
//                              all of which already declared `fs.read`.
//
// Why one plugin instead of four: the operator's authorisation
// boundary is the capability set, not the plugin id. Splitting four
// fs.read consumers across four plugins forced the operator to tick
// four boxes at enroll time AND four "Install" buttons in the per-tab
// guide whenever the host needed to browse + preview + scan + archive
// — this collapses all of that into a single grant.
//
// Wire formats stay byte-for-byte identical with the older plugins
// (FileReadResponse / FileChunk / FileScanResponse / FileArchiveResponse
// + FileChunk) so the server-side readers don't change.

// The plugin entry points and host calls only exist on wasm32, so a
// native `cargo test` build sees everything they use as dead code.
// The wasm build still reports real dead code.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code, unused_imports))]

use base64::{engine::general_purpose::STANDARD, Engine as _};
use extism_pdk::*;
use flate2::write::GzEncoder;
use flate2::Compression;
use serde::{Deserialize, Serialize};
use std::io::Write;

mod integrity;
mod newest;
mod secrets;

// ============================================================
// Shared host-fn declarations
// ============================================================
//
// Single block declaring every host fn any of the five plugin
// methods consults. Per-method modules call into the same set, so
// this stays in lib.rs scope. Gated to wasm32 so `cargo test` on the
// host can still compile the pure helpers below (varint, tar, proto
// encoding) and exercise them in #[cfg(test)] units — the host has
// no `extism:host/env` to link against.
#[cfg(target_arch = "wasm32")]
#[host_fn("platypus")]
extern "ExtismHost" {
    fn host_fs_listdir_page(req: String) -> Json<Envelope>;
    fn host_fs_stat(path: String) -> Json<Envelope>;
    fn host_fs_read_range(req: String) -> Json<Envelope>;
    fn host_stream_write(bytes: Vec<u8>) -> Json<Envelope>;
}

#[derive(Deserialize, Default)]
struct Envelope {
    ok: bool,
    #[serde(default)]
    data: serde_json::Value,
    #[serde(default)]
    error: String,
}

// ============================================================
// Shared proto-wire helpers
// ============================================================

const WIRE_VARINT: u32 = 0;
const WIRE_LEN: u32 = 2;

fn write_tag(buf: &mut Vec<u8>, field: u32, wire_type: u32) {
    write_varint(buf, ((field << 3) | wire_type) as u64);
}

fn write_varint(buf: &mut Vec<u8>, mut n: u64) {
    while n >= 0x80 {
        buf.push((n as u8) | 0x80);
        n >>= 7;
    }
    buf.push(n as u8);
}

fn read_varint(buf: &[u8]) -> Result<(u64, usize), Error> {
    let mut result: u64 = 0;
    let mut shift: u32 = 0;
    for (i, &b) in buf.iter().enumerate() {
        result |= ((b & 0x7f) as u64) << shift;
        if b & 0x80 == 0 {
            return Ok((result, i + 1));
        }
        shift += 7;
        if shift >= 64 {
            return Err(Error::msg("varint overflow"));
        }
    }
    Err(Error::msg("truncated varint"))
}

#[cfg(target_arch = "wasm32")]
fn write_frame(body: &[u8]) -> Result<(), Error> {
    let env: Envelope = unsafe { host_stream_write(body.to_vec())?.0 };
    if !env.ok {
        return Err(Error::msg(format!("host_stream_write: {}", env.error)));
    }
    Ok(())
}

// ============================================================
// Shared host-fn JSON wrappers
// ============================================================

#[derive(Deserialize, Default, Debug, Clone)]
struct StatRespFull {
    #[serde(default)]
    is_dir: bool,
    #[serde(default)]
    size: i64,
    #[serde(default)]
    mode: u32,
    #[serde(default, rename = "mtime_unix")]
    mtime_unix: i64,
    // Only of a link that leads nowhere: stat follows the others.
    #[serde(default)]
    link_target: String,
    #[serde(default, rename = "name")]
    _name: String,
}

#[derive(Deserialize, Default, Debug, Clone)]
struct ListEntryFull {
    name: String,
    #[serde(default)]
    is_dir: bool,
    #[serde(default)]
    size: i64,
    #[serde(default, rename = "mtime_unix")]
    mtime_unix: i64,
    // None from agents that do not report it; those before #566 also
    // leave it out when it is 0.
    #[serde(default)]
    mode: Option<u32>,
    // None from agents before #566.
    #[serde(default)]
    is_link: Option<bool>,
    #[serde(default)]
    link_target: String,
}

#[derive(Serialize)]
struct ReadRangeArgs {
    path: String,
    offset: i64,
    length: i64,
    // The agent sends the range to the stream itself. Older ones do not
    // know this and return its first bytes.
    #[serde(skip_serializing_if = "is_false")]
    to_stream: bool,
}

fn is_false(b: &bool) -> bool {
    !b
}

#[derive(Deserialize, Default)]
struct ReadRangeResp {
    // How much the agent sent to the stream; None when it returns data.
    #[serde(default)]
    sent: Option<i64>,
    #[serde(default)]
    data: String, // base64
    #[serde(default)]
    eof: bool,
    #[serde(default)]
    size: i64,
    #[serde(default)]
    mode: u32,
}

#[cfg(target_arch = "wasm32")]
fn call_stat_full(path: &str) -> Result<StatRespFull, String> {
    let env: Envelope = unsafe { host_fs_stat(path.to_string()) }
        .map_err(|e| e.to_string())?
        .0;
    if !env.ok {
        return Err(env.error);
    }
    serde_json::from_value(env.data).map_err(|e| e.to_string())
}

// Missing is what a walk could not read, so that it never ends short
// without saying so.
#[derive(Default)]
struct Missing {
    count: usize,
    lines: Vec<String>,
}

const MAX_MISSING_LINES: usize = 1000;

impl Missing {
    fn add(&mut self, path: &str, why: &str) {
        self.count += 1;
        if self.lines.len() < MAX_MISSING_LINES {
            self.lines.push(format!("{}: {}", path.escape_debug(), why.escape_debug()));
        }
    }

    // summary is one line, empty when nothing is missing.
    fn summary(&self) -> String {
        match self.lines.first() {
            None => String::new(),
            Some(first) if self.count == 1 => format!("incomplete: {first}"),
            Some(first) => format!("incomplete: {first}, and {} more", self.count - 1),
        }
    }

    fn report(&self) -> String {
        let mut out = String::from("This archive is incomplete. Not in it, or only in part:\n\n");
        for l in &self.lines {
            out.push_str(l);
            out.push('\n');
        }
        if self.count > self.lines.len() {
            out.push_str(&format!("and {} more\n", self.count - self.lines.len()));
        }
        out
    }
}

// ---------- paginated directory listing ----------
//
// host_fs_listdir_page returns one page of a directory,
// {"entries": [...], "next_cursor": "...", "order": "..."}, with
// next_cursor empty on the last page. Walking a directory a page at a
// time keeps this plugin's memory bounded by the page size rather than
// by how many entries happen to be on disk.
//
// Walks ask for filesystem order (ORDER_FS): the agent keeps the
// directory open for the rest of this plugin call and pages straight
// from readdir, so a full walk reads each entry once instead of
// re-reading the directory for every page. An agent without it ignores
// the field and pages in name order; the cursor is opaque either way,
// so the same loop works against both.

// Pages are larger here than in the other system plugins: scan and
// archive walk whole trees, and on an agent without filesystem order
// every page re-reads the directory, so bigger pages mean fewer
// re-reads. 10,000 is the host's hard maximum and decodes to a few MiB
// against this plugin's 128 MiB budget.
const LISTDIR_PAGE_SIZE: usize = 10_000;

// LIST_DIR_MAX_ENTRIES caps one list_dir RPC response. A caller that
// sends no limit gets up to this many entries plus a next_cursor to
// continue from.
const LIST_DIR_MAX_ENTRIES: usize = 10_000;

// ORDER_FS is the "order" value asking for filesystem order; pages
// served that way carry it back.
const ORDER_FS: &str = "fs";

#[derive(Serialize)]
struct ListdirPageRequest<'a> {
    path: &'a str,
    #[serde(skip_serializing_if = "str::is_empty")]
    cursor: &'a str,
    limit: usize,
    #[serde(skip_serializing_if = "str::is_empty")]
    order: &'a str,
    // close releases the filesystem-order listing `cursor` names.
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    close: bool,
}

#[derive(Deserialize)]
struct ListdirPage<T> {
    // A named default fn, unlike a bare `default`, does not make serde
    // require T: Default.
    #[serde(default = "Vec::new")]
    entries: Vec<T>,
    #[serde(default)]
    next_cursor: String,
    // "fs" on filesystem-order pages; empty from agents that only page
    // in name order.
    #[serde(default)]
    order: String,
}

// walk_dir_pages runs the paging loop. `fetch(cursor, limit)` returns
// one page; `visit` sees each entry in the page's order and returns
// false to stop. At most `max_entries` entries are visited, and the
// last page asks only for what is left, so the returned cursor resumes
// right after the last visited entry ("" once the directory is
// exhausted or `visit` stopped the walk). A failed fetch returns its
// error; entries from earlier pages have already been visited by then.
//
// When a walk stops before the end of a filesystem-order listing,
// `fetch(cursor, 0)` releases the agent's open directory (a real page
// is never asked for with limit 0). The cursor returned then only
// means "there was more": a filesystem-order cursor dies with the
// plugin call anyway.
// Only the tests use the from-the-start form here; the plugin always
// passes the caller's cursor.
#[cfg(test)]
fn walk_dir_pages<T>(
    max_entries: usize,
    fetch: impl FnMut(&str, usize) -> Result<ListdirPage<T>, String>,
    visit: impl FnMut(T) -> bool,
) -> Result<String, String> {
    walk_dir_pages_from("", max_entries, fetch, visit)
}

// walk_dir_pages_from is walk_dir_pages resuming after `start`, a
// cursor from an earlier walk.
fn walk_dir_pages_from<T>(
    start: &str,
    max_entries: usize,
    mut fetch: impl FnMut(&str, usize) -> Result<ListdirPage<T>, String>,
    mut visit: impl FnMut(T) -> bool,
) -> Result<String, String> {
    let mut cursor = start.to_string();
    let mut streaming = false;
    let mut seen = 0usize;
    loop {
        let limit = LISTDIR_PAGE_SIZE.min(max_entries.saturating_sub(seen));
        if limit == 0 {
            release_listing(&mut fetch, &cursor, streaming);
            return Ok(cursor);
        }
        let page = fetch(&cursor, limit)?;
        streaming = page.order == ORDER_FS;
        let empty = page.entries.is_empty();
        for e in page.entries.into_iter().take(limit) {
            seen += 1;
            if !visit(e) {
                release_listing(&mut fetch, &page.next_cursor, streaming);
                return Ok(String::new());
            }
        }
        // Only an empty cursor means the end. In filesystem order it names
        // the open listing, and agents before the fix of this give every
        // page the same one; entries show that the listing goes on. A
        // listing that does not is an error, never a quiet end.
        if page.next_cursor.is_empty() {
            return Ok(String::new());
        }
        if page.next_cursor == cursor && (empty || !streaming) {
            release_listing(&mut fetch, &cursor, streaming);
            return Err("the listing stopped before its end".to_string());
        }
        cursor = page.next_cursor;
    }
}

// release_listing frees the agent-side handle of a filesystem-order
// listing that was not read to the end, so walks that stop early never
// pile up open directories. Best effort: the agent also closes it when
// the plugin call ends.
fn release_listing<T>(
    fetch: &mut impl FnMut(&str, usize) -> Result<ListdirPage<T>, String>,
    cursor: &str,
    streaming: bool,
) {
    if streaming && !cursor.is_empty() {
        let _ = fetch(cursor, 0);
    }
}

// #[host_fn] never frees what the host returns, so in one call some
// million entries filled max_memory_mb. This import is for a caller that frees.
#[cfg(target_arch = "wasm32")]
mod raw {
    #[link(wasm_import_module = "platypus")]
    extern "C" {
        pub fn host_fs_listdir_page(req: u64) -> u64;
    }
}

#[cfg(target_arch = "wasm32")]
fn fetch_listdir_page(
    path: &str,
    order: &str,
    cursor: &str,
    limit: usize,
) -> Result<ListdirPage<ListEntryFull>, String> {
    let req = serde_json::to_string(&ListdirPageRequest {
        path,
        cursor,
        limit,
        order,
        close: limit == 0,
    })
    .map_err(|e| e.to_string())?;
    let req = ManagedMemory::from(Memory::from_bytes(req).map_err(|e| e.to_string())?);
    let reply = ManagedMemory::from(Memory::from(unsafe {
        raw::host_fs_listdir_page(req.offset())
    }));
    let env: Envelope = serde_json::from_slice(&reply.as_ref().to_vec())
        .map_err(|e| format!("decode entries: {e}"))?;
    if !env.ok {
        return Err(env.error);
    }
    serde_json::from_value(env.data).map_err(|e| format!("decode entries: {e}"))
}

// for_each_dir_entry visits up to max_entries entries of path, a page
// at a time, starting after `cursor` ("" = from the start) and stopping
// early when visit returns false. `order` is "" for name order (the
// file browser's list_dir, whose cursor goes back to the caller) or
// ORDER_FS for walks that read whole directories inside this call.
// Returns the cursor to resume from ("" when the directory was read to
// the end) or the host's error.
#[cfg(target_arch = "wasm32")]
fn for_each_dir_entry(
    path: &str,
    order: &str,
    cursor: &str,
    max_entries: usize,
    visit: impl FnMut(ListEntryFull) -> bool,
) -> Result<String, String> {
    walk_dir_pages_from(
        cursor,
        max_entries,
        |c, l| fetch_listdir_page(path, order, c, l),
        visit,
    )
}

#[cfg(target_arch = "wasm32")]
fn call_read_range(path: &str, offset: i64, length: i64, to_stream: bool) -> Envelope {
    let args = ReadRangeArgs {
        path: path.to_string(),
        offset,
        length,
        to_stream,
    };
    let s = match serde_json::to_string(&args) {
        Ok(s) => s,
        Err(e) => {
            return Envelope {
                ok: false,
                data: serde_json::Value::Null,
                error: format!("marshal: {e}"),
            }
        }
    };
    match unsafe { host_fs_read_range(s) } {
        Ok(j) => j.0,
        Err(e) => Envelope {
            ok: false,
            data: serde_json::Value::Null,
            error: e.to_string(),
        },
    }
}

// join_child appends a directory entry's name to its parent path.
fn join_child(dir: &str, name: &str) -> String {
    if dir.ends_with('/') {
        format!("{dir}{name}")
    } else {
        format!("{dir}/{name}")
    }
}

// ============================================================
// list_dir + stat (RPCs)
// ============================================================
//
// JSON in / JSON out via extism's Json<T> wrapper. The agent's
// pluginbridge layer marshals the proto request to JSON, calls these
// exports, and unmarshals the JSON response back into the proto
// reply. See internal/agent/plugin/bridge/listdir.go + stat.go.

// ListDirRequest takes optional paging fields. `cursor` resumes a
// listing from an earlier response's next_cursor; `limit` caps the
// entries returned (0 or absent = LIST_DIR_MAX_ENTRIES, larger values
// are clamped to it). A caller that sends only `path`, like the
// current agent bridge, gets the first LIST_DIR_MAX_ENTRIES entries in
// name order.
//
// With `browse` set (#414) the request pages a browse snapshot the
// agent keeps across calls instead: `snapshot` (id from an earlier
// response, "" = build one), `offset`, `sort`, `desc`, `dirs_first`,
// `hide_hidden`, `filter`, and `fs_order` for directories too large to
// snapshot. `cursor` is ignored then. See browse_list_dir.
#[derive(Deserialize, Default)]
pub struct ListDirRequest {
    pub path: String,
    #[serde(default)]
    pub cursor: String,
    #[serde(default)]
    pub limit: usize,
    #[serde(default)]
    pub browse: bool,
    #[serde(default)]
    pub snapshot: String,
    #[serde(default)]
    pub offset: u64,
    #[serde(default)]
    pub sort: String,
    #[serde(default)]
    pub desc: bool,
    #[serde(default)]
    pub dirs_first: bool,
    #[serde(default)]
    pub hide_hidden: bool,
    #[serde(default)]
    pub filter: String,
    #[serde(default)]
    pub fs_order: bool,
}

#[derive(Serialize)]
pub struct FileEntry {
    pub name: String,
    // S_IFMT type bits | permission bits, as in st_mode. The permission
    // bits only mean something when mode_known is set.
    pub mode: u32,
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    pub mode_known: bool,
    pub size: i64,
    #[serde(rename = "mtime_unix_nano")]
    pub mtime_unix_nano: i64,
    #[serde(rename = "symlink_target", skip_serializing_if = "String::is_empty")]
    pub symlink_target: String,
}

#[derive(Serialize, Default)]
pub struct ListDirResponse {
    pub entries: Vec<FileEntry>,
    // next_cursor is set when the directory holds more entries than
    // were returned; pass it back as `cursor` to continue.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub next_cursor: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub error: String,
    // Browse-snapshot fields (#414), all omitted outside browse mode.
    // `browse` is true only when the agent served a snapshot page.
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    pub browse: bool,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub snapshot: String,
    #[serde(skip_serializing_if = "is_zero")]
    pub total: u64,
    #[serde(skip_serializing_if = "is_zero")]
    pub dir_total: u64,
    #[serde(skip_serializing_if = "is_zero")]
    pub offset: u64,
    #[serde(skip_serializing_if = "is_zero_i64")]
    pub taken_at_unix_nano: i64,
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    pub too_large: bool,
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    pub has_more: bool,
}

fn is_zero(n: &u64) -> bool {
    *n == 0
}

fn is_zero_i64(n: &i64) -> bool {
    *n == 0
}

// ORDER_SNAPSHOT asks host_fs_listdir_page for a browse-snapshot page;
// agents that serve one echo it back.
const ORDER_SNAPSHOT: &str = "snapshot";

#[derive(Serialize)]
struct SnapshotPageRequest<'a> {
    path: &'a str,
    order: &'a str,
    #[serde(skip_serializing_if = "str::is_empty")]
    snapshot: &'a str,
    offset: u64,
    limit: usize,
    #[serde(skip_serializing_if = "str::is_empty")]
    sort: &'a str,
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    desc: bool,
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    dirs_first: bool,
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    hide_hidden: bool,
    #[serde(skip_serializing_if = "str::is_empty")]
    filter: &'a str,
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    fs_order: bool,
}

fn snapshot_page_request(req: &ListDirRequest) -> SnapshotPageRequest<'_> {
    SnapshotPageRequest {
        path: &req.path,
        order: ORDER_SNAPSHOT,
        snapshot: &req.snapshot,
        offset: req.offset,
        limit: list_dir_limit(req.limit),
        sort: &req.sort,
        desc: req.desc,
        dirs_first: req.dirs_first,
        hide_hidden: req.hide_hidden,
        filter: &req.filter,
        fs_order: req.fs_order,
    }
}

// SnapshotPage is a host_fs_listdir_page answer to a snapshot request.
// An agent that does not know the order answers with a name-order page
// (no "order", a next_cursor), which maps to browse = false.
#[derive(Deserialize, Default)]
struct SnapshotPage {
    #[serde(default)]
    entries: Vec<ListEntryFull>,
    #[serde(default)]
    order: String,
    #[serde(default)]
    next_cursor: String,
    #[serde(default)]
    snapshot: String,
    #[serde(default)]
    total: u64,
    #[serde(default)]
    dir_total: u64,
    #[serde(default)]
    offset: u64,
    #[serde(default)]
    taken_at_unix_nano: i64,
    #[serde(default)]
    too_large: bool,
    #[serde(default)]
    has_more: bool,
}

fn browse_response(page: SnapshotPage) -> ListDirResponse {
    let entries = page
        .entries
        .into_iter()
        .map(list_entry_to_file_entry)
        .collect();
    if page.order != ORDER_SNAPSHOT {
        return ListDirResponse {
            entries,
            next_cursor: page.next_cursor,
            ..Default::default()
        };
    }
    ListDirResponse {
        entries,
        browse: true,
        snapshot: page.snapshot,
        total: page.total,
        dir_total: page.dir_total,
        offset: page.offset,
        taken_at_unix_nano: page.taken_at_unix_nano,
        too_large: page.too_large,
        has_more: page.has_more,
        ..Default::default()
    }
}

#[cfg(target_arch = "wasm32")]
fn browse_list_dir(req: &ListDirRequest) -> ListDirResponse {
    let fail = |error: String| ListDirResponse {
        error,
        ..Default::default()
    };
    let body = match serde_json::to_string(&snapshot_page_request(req)) {
        Ok(b) => b,
        Err(e) => return fail(format!("marshal: {e}")),
    };
    let env: Envelope = match unsafe { host_fs_listdir_page(body) } {
        Ok(j) => j.0,
        Err(e) => return fail(e.to_string()),
    };
    if !env.ok {
        return fail(env.error);
    }
    match serde_json::from_value::<SnapshotPage>(env.data) {
        Ok(page) => browse_response(page),
        Err(e) => fail(format!("decode entries: {e}")),
    }
}

fn list_dir_limit(requested: usize) -> usize {
    if requested == 0 {
        LIST_DIR_MAX_ENTRIES
    } else {
        requested.min(LIST_DIR_MAX_ENTRIES)
    }
}

// known_permissions is None when the agent did not tell. An agent that
// cannot mark links reports a link as a file with the link's own 0777,
// which says nothing about the file, so that counts as unknown too.
fn known_permissions(e: &ListEntryFull) -> Option<u32> {
    if e.is_link.is_none() && !e.is_dir && e.mode == Some(0o777) {
        return None;
    }
    e.mode.map(|m| m & 0o7777)
}

// The host returns mtime in seconds; the wire type wants nanoseconds.
// Converting here keeps the bridge wrapper schema-clean.
fn list_entry_to_file_entry(e: ListEntryFull) -> FileEntry {
    let file_type = if e.is_link == Some(true) {
        0o120000
    } else if e.is_dir {
        0o040000
    } else {
        0o100000
    };
    let permissions = known_permissions(&e);
    FileEntry {
        name: e.name,
        mode: file_type | permissions.unwrap_or(0),
        mode_known: permissions.is_some(),
        size: e.size,
        mtime_unix_nano: e.mtime_unix.saturating_mul(1_000_000_000),
        symlink_target: e.link_target,
    }
}

#[derive(Deserialize)]
pub struct StatRequest {
    pub path: String,
}

#[derive(Serialize, Default)]
pub struct StatResponse {
    #[serde(skip_serializing_if = "Option::is_none")]
    pub entry: Option<FileEntry>,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub error: String,
}

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn list_dir(req: Json<ListDirRequest>) -> FnResult<Json<ListDirResponse>> {
    let req = req.0;
    if req.browse {
        return Ok(Json(browse_list_dir(&req)));
    }
    let mut entries = Vec::new();
    let res = for_each_dir_entry(&req.path, "", &req.cursor, list_dir_limit(req.limit), |e| {
        entries.push(list_entry_to_file_entry(e));
        true
    });
    Ok(Json(match res {
        Ok(next_cursor) => ListDirResponse {
            entries,
            next_cursor,
            ..Default::default()
        },
        // Keep the old contract: an error means no entries.
        Err(error) => ListDirResponse {
            error,
            ..Default::default()
        },
    }))
}

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn stat(req: Json<StatRequest>) -> FnResult<Json<StatResponse>> {
    let env: Envelope = unsafe { host_fs_stat(req.0.path.clone())?.0 };
    if !env.ok {
        return Ok(Json(StatResponse {
            entry: None,
            error: env.error,
        }));
    }
    let raw: ListEntryFull = match serde_json::from_value(env.data) {
        Ok(v) => v,
        Err(e) => {
            return Ok(Json(StatResponse {
                entry: None,
                error: format!("decode entry: {}", e),
            }))
        }
    };
    Ok(Json(StatResponse {
        entry: Some(list_entry_to_file_entry(raw)),
        error: String::new(),
    }))
}

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn hash_files(req: Json<integrity::HashRequest>) -> FnResult<String> {
    let files = integrity::hash_files(&collector::wasm::WasmHost, &req.0).map_err(Error::msg)?;
    Ok(serde_json::to_string(&files)?)
}

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn file_contents(req: Json<integrity::ContentRequest>) -> FnResult<String> {
    let files = integrity::file_contents(&collector::wasm::WasmHost, &req.0);
    Ok(serde_json::to_string(&files)?)
}

#[cfg(target_arch = "wasm32")]
struct WasmFiles;

#[cfg(target_arch = "wasm32")]
impl newest::Files for WasmFiles {
    fn list(
        &self,
        dir: &str,
        max: usize,
        visit: &mut dyn FnMut(ListEntryFull),
    ) -> Result<bool, collector::host::HostError> {
        let listed = for_each_dir_entry(dir, ORDER_FS, "", max, |e| {
            visit(e);
            true
        });
        listed
            .map(|more| !more.is_empty())
            .map_err(|e| collector::host::HostError::classify(&e))
    }

    fn stat(&self, path: &str) -> Result<StatRespFull, collector::host::HostError> {
        call_stat_full(path).map_err(|e| collector::host::HostError::classify(&e))
    }

    fn host(&self) -> &dyn collector::host::Host {
        &collector::wasm::WasmHost
    }
}

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn newest_files(req: Json<newest::Request>) -> FnResult<String> {
    let found = newest::newest_files(&WasmFiles, &req.0).map_err(Error::msg)?;
    Ok(serde_json::to_string(&found)?)
}

// ============================================================
// read (stream)
// ============================================================
//
// Wire format: one length-prefixed FileReadResponse (header with
// size + mode, OR error then immediate close) followed by zero or
// more FileChunk frames; the last one carries eof=true.

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn read(input: Vec<u8>) -> FnResult<()> {
    let req = match parse_file_read_request(&input) {
        Ok(r) => r,
        Err(_) => {
            write_read_header(0, 0, "parse FileReadRequest")?;
            return Ok(());
        }
    };
    if req.path.is_empty() {
        write_read_header(0, 0, "empty path")?;
        return Ok(());
    }

    // Every range read reports size and mode, so one byte is enough to know
    // them, and whether the file can be read, before the header is sent.
    let probe = call_read_range(&req.path, 0, 1, false);
    if !probe.ok {
        write_read_header(0, 0, &probe.error)?;
        return Ok(());
    }
    let probe_resp: ReadRangeResp = serde_json::from_value(probe.data).unwrap_or_default();
    let total_size = probe_resp.size;
    let mode = probe_resp.mode;

    let mut offset = req.offset.max(0);
    if offset > total_size {
        offset = total_size;
    }
    let mut remaining = total_size - offset;
    if req.length > 0 && req.length < remaining {
        remaining = req.length;
    }

    write_read_header(total_size, mode, "")?;

    while remaining > 0 {
        // The agent sends all of it, the last chunk included. An older one
        // returns a piece, which is sent from here.
        let env = call_read_range(&req.path, offset, remaining, true);
        let resp: ReadRangeResp = serde_json::from_value(env.data).unwrap_or_default();
        if !env.ok {
            write_file_chunk(&[], true, &env.error, offset + resp.sent.unwrap_or(0))?;
            return Ok(());
        }
        if resp.sent.is_some() {
            return Ok(());
        }
        let bytes = STANDARD
            .decode(&resp.data)
            .map_err(|e| WithReturnCode::new(Error::msg(format!("base64: {e}")), 2))?;
        let n = bytes.len() as i64;
        offset += n;
        remaining -= n;
        let is_eof = remaining == 0 || resp.eof || n == 0;
        write_file_chunk(&bytes, is_eof, "", offset)?;
        if is_eof {
            return Ok(());
        }
    }
    write_file_chunk(&[], true, "", offset)?;
    Ok(())
}

#[derive(Default)]
struct FileReadRequestParsed {
    path: String,
    offset: i64,
    length: i64,
}

fn parse_file_read_request(buf: &[u8]) -> Result<FileReadRequestParsed, Error> {
    let mut req = FileReadRequestParsed::default();
    let mut i = 0;
    while i < buf.len() {
        let (tag, n) = read_varint(&buf[i..])?;
        i += n;
        let field_no = (tag >> 3) as u32;
        let wire_type = (tag & 0x7) as u32;
        match (field_no, wire_type) {
            (1, WIRE_LEN) => {
                let (len, m) = read_varint(&buf[i..])?;
                i += m;
                let end = i + len as usize;
                if end > buf.len() {
                    return Err(Error::msg("truncated string"));
                }
                req.path = String::from_utf8_lossy(&buf[i..end]).to_string();
                i = end;
            }
            (2, WIRE_VARINT) => {
                let (v, m) = read_varint(&buf[i..])?;
                i += m;
                req.offset = v as i64;
            }
            (3, WIRE_VARINT) => {
                let (v, m) = read_varint(&buf[i..])?;
                i += m;
                req.length = v as i64;
            }
            (_, WIRE_VARINT) => {
                let (_, m) = read_varint(&buf[i..])?;
                i += m;
            }
            (_, WIRE_LEN) => {
                let (len, m) = read_varint(&buf[i..])?;
                i += m;
                i += len as usize;
            }
            _ => return Err(Error::msg("unsupported wire type")),
        }
    }
    Ok(req)
}

#[cfg(target_arch = "wasm32")]
fn write_read_header(size: i64, mode: u32, error: &str) -> Result<(), Error> {
    let mut buf = Vec::with_capacity(32);
    if size != 0 {
        write_tag(&mut buf, 1, WIRE_VARINT);
        write_varint(&mut buf, size as u64);
    }
    if mode != 0 {
        write_tag(&mut buf, 2, WIRE_VARINT);
        write_varint(&mut buf, mode as u64);
    }
    if !error.is_empty() {
        write_tag(&mut buf, 3, WIRE_LEN);
        write_varint(&mut buf, error.len() as u64);
        buf.extend_from_slice(error.as_bytes());
    }
    write_frame(&buf)
}

// FileChunk frame writer shared between `read` and `archive`. The
// proto schema is identical (data=1:bytes, eof=2:bool, error=3:string,
// source_bytes_so_far=4:int64).
#[cfg(target_arch = "wasm32")]
fn write_file_chunk(data: &[u8], eof: bool, error: &str, source_bytes_so_far: i64) -> Result<(), Error> {
    write_frame(&file_chunk(data, eof, error, source_bytes_so_far))
}

// write_last_chunk ends an archive; incomplete=5:string says what is
// missing in it.
#[cfg(target_arch = "wasm32")]
fn write_last_chunk(error: &str, incomplete: &str, source_bytes_so_far: i64) -> Result<(), Error> {
    let mut buf = file_chunk(&[], true, error, source_bytes_so_far);
    if !incomplete.is_empty() {
        write_tag(&mut buf, 5, WIRE_LEN);
        write_varint(&mut buf, incomplete.len() as u64);
        buf.extend_from_slice(incomplete.as_bytes());
    }
    write_frame(&buf)
}

fn file_chunk(data: &[u8], eof: bool, error: &str, source_bytes_so_far: i64) -> Vec<u8> {
    let mut buf = Vec::with_capacity(data.len() + 32);
    if !data.is_empty() {
        write_tag(&mut buf, 1, WIRE_LEN);
        write_varint(&mut buf, data.len() as u64);
        buf.extend_from_slice(data);
    }
    if eof {
        write_tag(&mut buf, 2, WIRE_VARINT);
        write_varint(&mut buf, 1);
    }
    if !error.is_empty() {
        write_tag(&mut buf, 3, WIRE_LEN);
        write_varint(&mut buf, error.len() as u64);
        buf.extend_from_slice(error.as_bytes());
    }
    if source_bytes_so_far != 0 {
        write_tag(&mut buf, 4, WIRE_VARINT);
        write_varint(&mut buf, source_bytes_so_far as u64);
    }
    buf
}

// ============================================================
// scan (stream)
// ============================================================
//
// Walks the requested paths via host_fs_listdir_page + host_fs_stat
// (recurses into subdirectories), then emits a single
// FileScanResponse via host_stream_write matching the legacy
// handler's wire format.

#[derive(Default)]
struct ScanCounts {
    files: i64,
    dirs: i64,
    bytes: i64,
}

#[derive(Default, Serialize)]
struct ScanRequest {
    paths: Vec<String>,
    follow_symlinks: bool,
}

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn scan(input: Vec<u8>) -> FnResult<()> {
    let req = parse_scan_request(&input);
    if req.paths.is_empty() {
        write_scan_response(0, 0, 0, "no paths to scan")?;
        return Ok(());
    }

    let mut counts = ScanCounts::default();
    let mut missing = Missing::default();
    for root in &req.paths {
        let root_stat = match call_stat_full(root) {
            Ok(s) => s,
            Err(_) => {
                write_scan_response(0, 0, 0, &format!("stat {}: not found", root))?;
                return Ok(());
            }
        };
        if !root_stat.is_dir {
            counts.files += 1;
            counts.bytes += root_stat.size;
            continue;
        }
        counts.dirs += 1;
        scan_walk(root, &mut counts, &mut missing);
    }
    write_scan_response(counts.files, counts.dirs, counts.bytes, &missing.summary())?;
    Ok(())
}

// scan_walk is the iterative, stack-based directory walker. wasm has
// no stack-overflow protection beyond the linear memory cap, so a
// recursive impl on an adversarially-deep tree could OOM. Iterative
// + a Vec<String> queue stays safe.
#[cfg(target_arch = "wasm32")]
fn scan_walk(root: &str, counts: &mut ScanCounts, missing: &mut Missing) {
    let mut stack: Vec<String> = vec![root.to_string()];
    while let Some(dir) = stack.pop() {
        let listed = for_each_dir_entry(&dir, ORDER_FS, "", usize::MAX, |e| {
            if e.is_dir {
                counts.dirs += 1;
                stack.push(join_child(&dir, &e.name));
            } else {
                counts.files += 1;
                counts.bytes += e.size;
            }
            true
        });
        if let Err(why) = listed {
            missing.add(&dir, &why);
        }
    }
}

fn parse_scan_request(buf: &[u8]) -> ScanRequest {
    let mut req = ScanRequest::default();
    let mut i = 0;
    while i < buf.len() {
        let (tag, n) = match read_varint(&buf[i..]) {
            Ok(v) => v,
            Err(_) => break,
        };
        i += n;
        let field_no = (tag >> 3) as u32;
        let wire_type = (tag & 0x7) as u32;
        match (field_no, wire_type) {
            (1, WIRE_LEN) => {
                let (len, m) = match read_varint(&buf[i..]) {
                    Ok(v) => v,
                    Err(_) => break,
                };
                i += m;
                let end = i + len as usize;
                if end > buf.len() {
                    break;
                }
                req.paths.push(String::from_utf8_lossy(&buf[i..end]).to_string());
                i = end;
            }
            (2, WIRE_VARINT) => {
                let (v, m) = match read_varint(&buf[i..]) {
                    Ok(v) => v,
                    Err(_) => break,
                };
                i += m;
                req.follow_symlinks = v != 0;
            }
            (_, WIRE_VARINT) => {
                let (_, m) = match read_varint(&buf[i..]) {
                    Ok(v) => v,
                    Err(_) => break,
                };
                i += m;
            }
            (_, WIRE_LEN) => {
                let (len, m) = match read_varint(&buf[i..]) {
                    Ok(v) => v,
                    Err(_) => break,
                };
                i += m;
                i += len as usize;
            }
            _ => break,
        }
    }
    req
}

#[cfg(target_arch = "wasm32")]
fn write_scan_response(file_count: i64, dir_count: i64, total_bytes: i64, error: &str) -> Result<(), Error> {
    let mut buf = Vec::with_capacity(48);
    if file_count != 0 {
        write_tag(&mut buf, 1, WIRE_VARINT);
        write_varint(&mut buf, file_count as u64);
    }
    if dir_count != 0 {
        write_tag(&mut buf, 2, WIRE_VARINT);
        write_varint(&mut buf, dir_count as u64);
    }
    if total_bytes != 0 {
        write_tag(&mut buf, 3, WIRE_VARINT);
        write_varint(&mut buf, total_bytes as u64);
    }
    if !error.is_empty() {
        write_tag(&mut buf, 4, WIRE_LEN);
        write_varint(&mut buf, error.len() as u64);
        buf.extend_from_slice(error.as_bytes());
    }
    write_frame(&buf)
}

// ============================================================
// archive (stream)
// ============================================================
//
// Format support:
//   - ARCHIVE_FORMAT_TAR    — supported
//   - ARCHIVE_FORMAT_TAR_GZ — supported (flate2)
//   - ARCHIVE_FORMAT_ZIP    — NOT supported (parity gap; see
//                             sys-file-archive/plugin.yaml notes)

const ARCHIVE_FORMAT_UNSPECIFIED: u32 = 0;
const ARCHIVE_FORMAT_TAR: u32 = 1;
const ARCHIVE_FORMAT_TAR_GZ: u32 = 2;
const ARCHIVE_FORMAT_ZIP: u32 = 3;

const FLUSH_BYTES: usize = 256 * 1024;
const TAR_BLOCK: usize = 512;

#[derive(Default)]
struct FrameBuffer {
    buf: Vec<u8>,
    source_bytes_so_far: i64,
    failed: Option<String>,
}

#[cfg(target_arch = "wasm32")]
impl FrameBuffer {
    fn new() -> Self {
        Self {
            buf: Vec::with_capacity(FLUSH_BYTES + 4096),
            source_bytes_so_far: 0,
            failed: None,
        }
    }
    fn push_bytes(&mut self, b: &[u8]) -> Result<(), Error> {
        if self.failed.is_some() {
            return Ok(());
        }
        self.buf.extend_from_slice(b);
        while self.buf.len() >= FLUSH_BYTES {
            let take = FLUSH_BYTES;
            let chunk: Vec<u8> = self.buf.drain(..take).collect();
            write_file_chunk(&chunk, false, "", self.source_bytes_so_far)?;
        }
        Ok(())
    }
    fn flush_partial_and_terminate(&mut self, error: &str, incomplete: &str) -> Result<(), Error> {
        if !self.buf.is_empty() {
            let chunk: Vec<u8> = std::mem::take(&mut self.buf);
            write_file_chunk(&chunk, false, "", self.source_bytes_so_far)?;
        }
        write_last_chunk(error, incomplete, self.source_bytes_so_far)?;
        Ok(())
    }
}

#[cfg(target_arch = "wasm32")]
impl Write for FrameBuffer {
    fn write(&mut self, buf: &[u8]) -> std::io::Result<usize> {
        match self.push_bytes(buf) {
            Ok(()) => Ok(buf.len()),
            Err(e) => Err(std::io::Error::new(std::io::ErrorKind::Other, e.to_string())),
        }
    }
    fn flush(&mut self) -> std::io::Result<()> {
        Ok(())
    }
}

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn archive(input: Vec<u8>) -> FnResult<()> {
    let req = parse_archive_request(&input);
    if req.paths.is_empty() {
        write_archive_header("no paths to archive")?;
        write_file_chunk(&[], true, "", 0)?;
        return Ok(());
    }
    if req.format == ARCHIVE_FORMAT_UNSPECIFIED {
        write_archive_header("archive format not specified")?;
        write_file_chunk(&[], true, "", 0)?;
        return Ok(());
    }
    if req.format == ARCHIVE_FORMAT_ZIP {
        write_archive_header("zip format unsupported in this build — use TAR_GZ")?;
        write_file_chunk(&[], true, "", 0)?;
        return Ok(());
    }
    if req.format != ARCHIVE_FORMAT_TAR && req.format != ARCHIVE_FORMAT_TAR_GZ {
        write_archive_header(&format!("unsupported archive format: {}", req.format))?;
        write_file_chunk(&[], true, "", 0)?;
        return Ok(());
    }

    for p in &req.paths {
        if call_stat_full(p).is_err() {
            write_archive_header(&format!("stat {}: not found", p))?;
            write_file_chunk(&[], true, "", 0)?;
            return Ok(());
        }
    }

    write_archive_header("")?;

    let mut buf = FrameBuffer::new();
    let mut missing = Missing::default();
    let walk_err = match req.format {
        ARCHIVE_FORMAT_TAR => write_tar(&req.paths, &mut buf, &mut missing),
        ARCHIVE_FORMAT_TAR_GZ => {
            let level = clamp_gz_level(req.compression_level);
            let enc_buf = std::mem::take(&mut buf);
            let mut enc = GzEncoder::new(enc_buf, Compression::new(level));
            let r = write_tar(&req.paths, &mut enc, &mut missing);
            buf = match enc.finish() {
                Ok(b) => b,
                Err(e) => {
                    let msg = e.to_string();
                    write_file_chunk(&[], true, &msg, 0)?;
                    return Ok(());
                }
            };
            r
        }
        _ => unreachable!(),
    };

    let final_err = match walk_err {
        Ok(()) => String::new(),
        Err(e) => e.to_string(),
    };
    buf.flush_partial_and_terminate(&final_err, &missing.summary())?;
    Ok(())
}

fn clamp_gz_level(req_level: i32) -> u32 {
    if req_level <= 0 {
        6
    } else if req_level >= 9 {
        9
    } else {
        req_level as u32
    }
}

#[cfg(target_arch = "wasm32")]
fn write_tar<W: Write>(paths: &[String], out: &mut W, missing: &mut Missing) -> Result<(), Error> {
    for root in paths {
        let stat = match call_stat_full(root) {
            Ok(s) => s,
            Err(why) => {
                missing.add(root, &why);
                continue;
            }
        };
        let basename = path_basename(root);
        if !stat.is_dir {
            emit_tar_file(out, root, &basename, &stat, missing)?;
            continue;
        }
        emit_tar_dir(out, &basename, &stat)?;
        walk_tar_dir(out, root, &basename, missing)?;
    }
    if missing.count > 0 {
        let report = missing.report();
        let mut hdr = TarHeader::default();
        hdr.set_name(INCOMPLETE_FILE);
        hdr.size = report.len() as u64;
        hdr.mode = 0o644;
        hdr.typeflag = b'0';
        hdr.write(out)?;
        write_padded(out, report.as_bytes())?;
    }
    write_zeros(out, 2 * TAR_BLOCK as u64)
}

// INCOMPLETE_FILE lists what is missing in an archive, in the archive:
// whoever has only the archive sees it too.
const INCOMPLETE_FILE: &str = "PLATYPUS-INCOMPLETE.txt";

#[cfg(target_arch = "wasm32")]
fn walk_tar_dir<W: Write>(out: &mut W, abs_dir: &str, name_prefix: &str, missing: &mut Missing) -> Result<(), Error> {
    let mut stack: Vec<(String, String)> = vec![(abs_dir.to_string(), name_prefix.to_string())];
    while let Some((cur_abs, cur_prefix)) = stack.pop() {
        // Entries are written as each page arrives, so a huge
        // directory never sits in memory whole. A failed tar write
        // stops the walk.
        let mut write_err: Option<Error> = None;
        let listed = for_each_dir_entry(&cur_abs, ORDER_FS, "", usize::MAX, |e| {
            let abs_child = join_child(&cur_abs, &e.name);
            let arc_child = if cur_prefix.is_empty() {
                e.name.clone()
            } else {
                format!("{}/{}", cur_prefix, e.name)
            };
            let written = if e.is_dir {
                let stat = call_stat_full(&abs_child).unwrap_or(StatRespFull {
                    is_dir: true,
                    size: 0,
                    mode: 0o755,
                    mtime_unix: e.mtime_unix,
                    ..Default::default()
                });
                let written = emit_tar_dir(out, &arc_child, &stat);
                stack.push((abs_child, arc_child));
                written
            } else {
                match call_stat_full(&abs_child) {
                    // A link to a file is archived as the file, any other
                    // as the link.
                    Ok(stat) if !stat.is_dir && stat.link_target.is_empty() => {
                        emit_tar_file(out, &abs_child, &arc_child, &stat, missing)
                    }
                    _ if !e.link_target.is_empty() => emit_tar_link(out, &arc_child, &e),
                    Ok(_) => {
                        missing.add(&abs_child, "a link to a folder, or to nothing");
                        Ok(())
                    }
                    Err(why) => {
                        missing.add(&abs_child, &why);
                        Ok(())
                    }
                }
            };
            write_err = written.err();
            write_err.is_none()
        });
        if let Some(err) = write_err {
            return Err(err);
        }
        if let Err(why) = listed {
            missing.add(&cur_abs, &format!("not all of this folder could be listed: {why}"));
        }
    }
    Ok(())
}

fn emit_tar_dir<W: Write>(out: &mut W, name: &str, stat: &StatRespFull) -> Result<(), Error> {
    let mut hdr = TarHeader::default();
    hdr.set_name(&format!("{}/", name.trim_end_matches('/')));
    hdr.size = 0;
    hdr.mode = if stat.mode != 0 { stat.mode & 0o7777 } else { 0o755 };
    hdr.mtime = stat.mtime_unix;
    hdr.typeflag = b'5';
    hdr.write(out)
}

fn emit_tar_link<W: Write>(out: &mut W, name: &str, e: &ListEntryFull) -> Result<(), Error> {
    let mut hdr = TarHeader::default();
    hdr.set_name(name);
    hdr.link = e.link_target.clone();
    hdr.mode = 0o777;
    hdr.mtime = e.mtime_unix;
    hdr.typeflag = b'2';
    hdr.write(out)
}

#[cfg(target_arch = "wasm32")]
fn read_piece(path: &str, offset: u64, want: u64) -> Result<Vec<u8>, String> {
    let env = call_read_range(path, offset as i64, want as i64, false);
    if !env.ok {
        return Err(env.error);
    }
    let resp: ReadRangeResp = serde_json::from_value(env.data).map_err(|e| e.to_string())?;
    let mut bytes = STANDARD.decode(&resp.data).map_err(|e| format!("base64 decode: {e}"))?;
    bytes.truncate(want as usize);
    Ok(bytes)
}

// emit_tar_file writes a file of the size that stat gave: the header has
// it before the content is read. A file that cannot be read is left out,
// one that ends early is filled up with zeros; both are missing.
#[cfg(target_arch = "wasm32")]
fn emit_tar_file<W: Write>(
    out: &mut W,
    abs_path: &str,
    name: &str,
    stat: &StatRespFull,
    missing: &mut Missing,
) -> Result<(), Error> {
    let size = stat.size.max(0) as u64;
    let piece = |at: u64| read_piece(abs_path, at, (size - at).min(FLUSH_BYTES as u64));
    let mut next = if size > 0 { piece(0) } else { Ok(Vec::new()) };
    if let Err(why) = &next {
        missing.add(abs_path, why);
        return Ok(());
    }

    let mut hdr = TarHeader::default();
    hdr.set_name(name);
    hdr.size = size;
    hdr.mode = if stat.mode != 0 { stat.mode & 0o7777 } else { 0o644 };
    hdr.mtime = stat.mtime_unix;
    hdr.typeflag = b'0';
    hdr.write(out)?;

    let mut written: u64 = 0;
    while written < size {
        let why = match next {
            Ok(bytes) if !bytes.is_empty() => {
                out.write_all(&bytes).map_err(|e| Error::msg(format!("tar file data: {e}")))?;
                written += bytes.len() as u64;
                next = if written < size { piece(written) } else { Ok(Vec::new()) };
                continue;
            }
            Ok(_) => "it became shorter while it was read".to_string(),
            Err(why) => why,
        };
        missing.add(abs_path, &format!("only the first {written} of {size} bytes, then zeros: {why}"));
        write_zeros(out, size - written)?;
        break;
    }
    write_zeros(out, tar_padding(size))
}

fn tar_padding(size: u64) -> u64 {
    let block = TAR_BLOCK as u64;
    (block - size % block) % block
}

fn write_zeros<W: Write>(out: &mut W, mut n: u64) -> Result<(), Error> {
    let zeros = [0u8; 4096];
    while n > 0 {
        let now = n.min(zeros.len() as u64);
        out.write_all(&zeros[..now as usize]).map_err(|e| Error::msg(format!("tar padding: {e}")))?;
        n -= now;
    }
    Ok(())
}

fn write_padded<W: Write>(out: &mut W, data: &[u8]) -> Result<(), Error> {
    out.write_all(data).map_err(|e| Error::msg(format!("tar data: {e}")))?;
    write_zeros(out, tar_padding(data.len() as u64))
}

#[derive(Default)]
struct TarHeader {
    name: String,
    link: String,
    mode: u32,
    size: u64,
    mtime: i64,
    typeflag: u8,
}

// TAR_NAME is the space for a name in a header.
const TAR_NAME: usize = 100;

impl TarHeader {
    fn set_name(&mut self, n: &str) {
        self.name = n.to_string();
    }
    // write puts names that are too long for the header into entries before
    // it, as GNU tar does.
    fn write<W: Write>(&self, out: &mut W) -> Result<(), Error> {
        for (text, typeflag) in [(&self.link, b'K'), (&self.name, b'L')] {
            if text.len() < TAR_NAME {
                continue;
            }
            let data = [text.as_bytes(), b"\0"].concat();
            let long = TarHeader { name: "././@LongLink".to_string(), size: data.len() as u64, typeflag, ..Default::default() };
            out.write_all(&long.encode()).map_err(|e| Error::msg(format!("tar name: {e}")))?;
            write_padded(out, &data)?;
        }
        out.write_all(&self.encode()).map_err(|e| Error::msg(format!("tar header: {e}")))
    }
    fn encode(&self) -> [u8; 512] {
        let mut buf = [0u8; 512];
        write_tar_field(&mut buf[0..100], self.name.as_bytes());
        write_tar_octal(&mut buf[100..108], self.mode as u64, 7);
        write_tar_octal(&mut buf[108..116], 0, 7);
        write_tar_octal(&mut buf[116..124], 0, 7);
        if self.size >> 33 == 0 {
            write_tar_octal(&mut buf[124..136], self.size, 11);
        } else {
            // 8 GiB and more do not fit in 11 octal digits; GNU tar writes
            // them in binary.
            buf[124] = 0x80;
            buf[128..136].copy_from_slice(&self.size.to_be_bytes());
        }
        write_tar_octal(&mut buf[136..148], self.mtime.max(0) as u64, 11);
        for b in buf[148..156].iter_mut() {
            *b = b' ';
        }
        buf[156] = if self.typeflag == 0 { b'0' } else { self.typeflag };
        write_tar_field(&mut buf[157..257], self.link.as_bytes());
        buf[257..263].copy_from_slice(b"ustar\0");
        buf[263..265].copy_from_slice(b"00");
        let sum: u32 = buf.iter().map(|&b| b as u32).sum();
        let chk_str = format!("{:06o}\0 ", sum);
        let chk_bytes = chk_str.as_bytes();
        for (i, &b) in chk_bytes.iter().enumerate().take(8) {
            buf[148 + i] = b;
        }
        buf
    }
}

fn write_tar_field(dst: &mut [u8], src: &[u8]) {
    let n = src.len().min(dst.len() - 1);
    dst[..n].copy_from_slice(&src[..n]);
}

fn write_tar_octal(dst: &mut [u8], n: u64, digits: usize) {
    let s = format!("{:0width$o}", n, width = digits);
    let bytes = s.as_bytes();
    for (i, &b) in bytes.iter().enumerate().take(digits) {
        dst[i] = b;
    }
    dst[digits] = 0;
}

// path_basename also takes the paths of Windows ("C:\\Users"). Elsewhere a
// backslash is part of a name.
fn path_basename(p: &str) -> String {
    let drive = p.as_bytes().get(1) == Some(&b':') && p.as_bytes()[0].is_ascii_alphabetic();
    let windows = drive || p.starts_with(r"\\");
    let sep = |c: char| c == '/' || (windows && c == '\\');
    let p = if drive { &p[2..] } else { p };
    p.trim_end_matches(sep)
        .rsplit(sep)
        .next()
        .unwrap_or(p)
        .to_string()
}

#[derive(Default)]
struct ArchiveRequest {
    paths: Vec<String>,
    format: u32,
    follow_symlinks: bool,
    compression_level: i32,
}

fn parse_archive_request(buf: &[u8]) -> ArchiveRequest {
    let mut req = ArchiveRequest::default();
    let mut i = 0;
    while i < buf.len() {
        let (tag, n) = match read_varint(&buf[i..]) {
            Ok(v) => v,
            Err(_) => break,
        };
        i += n;
        let field = (tag >> 3) as u32;
        let wire = (tag & 0x7) as u32;
        match (field, wire) {
            (1, WIRE_LEN) => {
                let (len, m) = match read_varint(&buf[i..]) {
                    Ok(v) => v,
                    Err(_) => break,
                };
                i += m;
                let end = i + len as usize;
                if end > buf.len() {
                    break;
                }
                req.paths.push(String::from_utf8_lossy(&buf[i..end]).to_string());
                i = end;
            }
            (2, WIRE_VARINT) => {
                let (v, m) = match read_varint(&buf[i..]) {
                    Ok(v) => v,
                    Err(_) => break,
                };
                i += m;
                req.format = v as u32;
            }
            (3, WIRE_VARINT) => {
                let (v, m) = match read_varint(&buf[i..]) {
                    Ok(v) => v,
                    Err(_) => break,
                };
                i += m;
                req.follow_symlinks = v != 0;
            }
            (4, WIRE_VARINT) => {
                let (v, m) = match read_varint(&buf[i..]) {
                    Ok(v) => v,
                    Err(_) => break,
                };
                i += m;
                req.compression_level = v as i32;
            }
            (_, WIRE_VARINT) => {
                let (_, m) = match read_varint(&buf[i..]) {
                    Ok(v) => v,
                    Err(_) => break,
                };
                i += m;
            }
            (_, WIRE_LEN) => {
                let (len, m) = match read_varint(&buf[i..]) {
                    Ok(v) => v,
                    Err(_) => break,
                };
                i += m;
                i += len as usize;
            }
            _ => break,
        }
    }
    req
}

#[cfg(target_arch = "wasm32")]
fn write_archive_header(error: &str) -> Result<(), Error> {
    let mut buf = Vec::with_capacity(error.len() + 8);
    if !error.is_empty() {
        write_tag(&mut buf, 1, WIRE_LEN);
        write_varint(&mut buf, error.len() as u64);
        buf.extend_from_slice(error.as_bytes());
    }
    write_frame(&buf)
}

// ============================================================
// Pure-function unit tests (host build, not wasm)
// ============================================================
//
// These exercise the proto-wire helpers, tar header encoder, path
// utilities, and request parsers — every function whose behaviour
// can be observed without crossing the wasm boundary. The wasm-only
// glue (host_fn declarations, plugin_fn entries, frame writers) is
// covered end-to-end by internal/agent/plugin/files_read_integration_test.go.
//
// Run with `cargo test --lib` from this crate's directory. Tests are
// compiled for the host triple, so the #[cfg(target_arch="wasm32")]
// glue above is excluded automatically.
#[cfg(test)]
mod tests {
    use super::*;

    // ---- varint encode / decode round-trip --------------------

    #[test]
    fn varint_zero_one_byte() {
        let mut buf = Vec::new();
        write_varint(&mut buf, 0);
        assert_eq!(buf, vec![0x00]);
        let (v, n) = read_varint(&buf).unwrap();
        assert_eq!((v, n), (0, 1));
    }

    #[test]
    fn varint_127_one_byte_boundary() {
        let mut buf = Vec::new();
        write_varint(&mut buf, 127);
        assert_eq!(buf, vec![0x7f]);
    }

    #[test]
    fn varint_128_two_bytes() {
        let mut buf = Vec::new();
        write_varint(&mut buf, 128);
        // 128 = 0b1000_0000 → low 7 bits = 0, continuation = 1
        // upper 7 bits = 1
        assert_eq!(buf, vec![0x80, 0x01]);
        let (v, n) = read_varint(&buf).unwrap();
        assert_eq!((v, n), (128, 2));
    }

    #[test]
    fn varint_round_trip_powers_of_two() {
        for shift in 0..63 {
            let n: u64 = 1 << shift;
            let mut buf = Vec::new();
            write_varint(&mut buf, n);
            let (got, _) = read_varint(&buf).unwrap();
            assert_eq!(got, n, "round-trip 1<<{} failed", shift);
        }
    }

    #[test]
    fn read_varint_truncated_returns_err() {
        // 0xFF has the continuation bit set but no follow-up byte.
        assert!(read_varint(&[0xFF]).is_err());
    }

    #[test]
    fn read_varint_overflow_after_64_bits() {
        // Ten consecutive 0x80 bytes is the worst case — varints are
        // capped at 10 bytes (9 * 7 + 1 = 64 bits). The 10th byte's
        // continuation bit pushes shift past 64 and must error.
        let bad = vec![0xFF; 11];
        assert!(read_varint(&bad).is_err());
    }

    // ---- write_tag composes (field<<3)|wire_type --------------

    #[test]
    fn write_tag_packs_field_and_wire_type() {
        let mut buf = Vec::new();
        write_tag(&mut buf, 1, WIRE_LEN); // (1<<3)|2 = 10 = 0x0a
        assert_eq!(buf, vec![0x0a]);
        buf.clear();
        write_tag(&mut buf, 4, WIRE_VARINT); // (4<<3)|0 = 32 = 0x20
        assert_eq!(buf, vec![0x20]);
    }

    // ---- parse_file_read_request ------------------------------

    #[test]
    fn parse_file_read_request_path_only() {
        // {path: "/tmp/x"} encoded by hand: tag(1, LEN) varint(6) bytes
        let mut buf = Vec::new();
        write_tag(&mut buf, 1, WIRE_LEN);
        write_varint(&mut buf, 6);
        buf.extend_from_slice(b"/tmp/x");
        let req = parse_file_read_request(&buf).unwrap();
        assert_eq!(req.path, "/tmp/x");
        assert_eq!(req.offset, 0);
        assert_eq!(req.length, 0);
    }

    #[test]
    fn parse_file_read_request_path_offset_length() {
        // {path: "f", offset: 100, length: 50}
        let mut buf = Vec::new();
        write_tag(&mut buf, 1, WIRE_LEN);
        write_varint(&mut buf, 1);
        buf.push(b'f');
        write_tag(&mut buf, 2, WIRE_VARINT);
        write_varint(&mut buf, 100);
        write_tag(&mut buf, 3, WIRE_VARINT);
        write_varint(&mut buf, 50);
        let req = parse_file_read_request(&buf).unwrap();
        assert_eq!(req.path, "f");
        assert_eq!(req.offset, 100);
        assert_eq!(req.length, 50);
    }

    #[test]
    fn parse_file_read_request_skips_unknown_fields() {
        // unknown varint field (99) + path
        let mut buf = Vec::new();
        write_tag(&mut buf, 99, WIRE_VARINT);
        write_varint(&mut buf, 42);
        write_tag(&mut buf, 1, WIRE_LEN);
        write_varint(&mut buf, 1);
        buf.push(b'g');
        let req = parse_file_read_request(&buf).unwrap();
        assert_eq!(req.path, "g");
    }

    #[test]
    fn parse_file_read_request_truncated_string_errors() {
        // Tag(1,LEN) + len(10) but only 3 bytes follow.
        let mut buf = Vec::new();
        write_tag(&mut buf, 1, WIRE_LEN);
        write_varint(&mut buf, 10);
        buf.extend_from_slice(b"abc");
        assert!(parse_file_read_request(&buf).is_err());
    }

    // ---- parse_archive_request --------------------------------

    #[test]
    fn parse_archive_request_paths_and_format() {
        // ArchiveRequest{paths: ["/a","/b"], format: 2 (TAR_GZ)}
        let mut buf = Vec::new();
        for p in ["/a", "/b"] {
            write_tag(&mut buf, 1, WIRE_LEN);
            write_varint(&mut buf, p.len() as u64);
            buf.extend_from_slice(p.as_bytes());
        }
        write_tag(&mut buf, 2, WIRE_VARINT);
        write_varint(&mut buf, ARCHIVE_FORMAT_TAR_GZ as u64);
        let req = parse_archive_request(&buf);
        assert_eq!(req.paths, vec!["/a".to_string(), "/b".to_string()]);
        assert_eq!(req.format, ARCHIVE_FORMAT_TAR_GZ);
    }

    // ---- TarHeader.encode ------------------------------------

    #[test]
    fn tar_header_basic_file() {
        let mut hdr = TarHeader::default();
        hdr.set_name("hello.txt");
        hdr.size = 11;
        hdr.mode = 0o644;
        hdr.mtime = 1700000000;
        hdr.typeflag = b'0';
        let block = hdr.encode();
        assert_eq!(block.len(), 512);
        // Name in the first 100 bytes.
        assert_eq!(&block[..9], b"hello.txt");
        assert_eq!(block[9], 0u8); // null terminator
        // ustar magic at 257..263.
        assert_eq!(&block[257..263], b"ustar\0");
        assert_eq!(&block[263..265], b"00");
        // Typeflag at 156.
        assert_eq!(block[156], b'0');
    }

    #[test]
    fn tar_header_directory_typeflag() {
        let mut hdr = TarHeader::default();
        hdr.set_name("dir/");
        hdr.typeflag = b'5';
        let block = hdr.encode();
        assert_eq!(block[156], b'5');
    }

    #[test]
    fn tar_header_truncates_long_name() {
        let mut hdr = TarHeader::default();
        let long_name: String = "x".repeat(150);
        hdr.set_name(&long_name);
        // write_tar_field writes only dst.len() - 1 = 99 bytes into the
        // 100-byte slot, leaving byte 99 as a null terminator; write puts
        // the whole name before the header.
        let block = hdr.encode();
        for (i, b) in block[..99].iter().enumerate() {
            assert_eq!(*b, b'x', "byte {} = {}", i, b);
        }
        assert_eq!(block[99], 0u8, "byte 99 must be null terminator");
    }

    #[test]
    fn tar_header_of_8_gib_and_more_is_binary() {
        let hdr = TarHeader { size: 1 << 33, ..Default::default() };
        assert_eq!(&hdr.encode()[124..136], &[0x80, 0, 0, 0, 0, 0, 0, 2, 0, 0, 0, 0]);
        let hdr = TarHeader { size: (1 << 33) - 1, ..Default::default() };
        assert_eq!(&hdr.encode()[124..136], b"77777777777\0");
    }

    #[test]
    fn tar_header_checksum_is_octal_string() {
        let mut hdr = TarHeader::default();
        hdr.set_name("f");
        hdr.size = 5;
        hdr.mode = 0o644;
        hdr.typeflag = b'0';
        let block = hdr.encode();
        let chk = &block[148..156];
        // Format: "NNNNNN\0 " — six octal digits, a NUL, a space.
        assert_eq!(chk[6], 0u8);
        assert_eq!(chk[7], b' ');
        for b in &chk[..6] {
            assert!(b.is_ascii_digit() && *b < b'8',
                "checksum digit out of octal range: {}", b);
        }
    }

    // ---- path_basename ---------------------------------------

    #[test]
    fn basename_drops_trailing_slash() {
        assert_eq!(path_basename("/var/log/"), "log");
        assert_eq!(path_basename("/var/log"), "log");
        assert_eq!(path_basename("foo"), "foo");
    }

    #[test]
    fn basename_of_a_windows_path() {
        assert_eq!(path_basename(r"C:\data\空 格 dir\"), "空 格 dir");
        assert_eq!(path_basename(r"C:\data/file.txt"), "file.txt");
        assert_eq!(path_basename(r"\\server\share"), "share");
        assert_eq!(path_basename(r"C:\"), "");
        assert_eq!(path_basename(r"/tmp/a\b"), r"a\b");
    }

    #[test]
    fn basename_root_returns_empty() {
        // p = "/" → trim_end_matches('/') → "" → rsplit('/').next() → ""
        assert_eq!(path_basename("/"), "");
    }

    // ---- clamp_gz_level --------------------------------------

    #[test]
    fn clamp_gz_level_default_when_zero() {
        assert_eq!(clamp_gz_level(0), 6);
        assert_eq!(clamp_gz_level(-3), 6);
    }

    #[test]
    fn clamp_gz_level_caps_at_nine() {
        assert_eq!(clamp_gz_level(9), 9);
        assert_eq!(clamp_gz_level(50), 9);
    }

    #[test]
    fn clamp_gz_level_passes_in_range() {
        for level in 1..=8 {
            assert_eq!(clamp_gz_level(level), level as u32);
        }
    }
}

#[cfg(test)]
mod listdir_page_tests {
    use super::*;

    // fake_dir serves pages over a sorted name list, using the last
    // name of a page as its cursor, like the host does.
    fn fake_dir(
        names: &[&str],
        calls: &mut Vec<usize>,
        cursor: &str,
        limit: usize,
    ) -> Result<ListdirPage<String>, String> {
        calls.push(limit);
        let rest: Vec<String> = names
            .iter()
            .filter(|n| cursor.is_empty() || **n > cursor)
            .map(|n| n.to_string())
            .collect();
        let more = rest.len() > limit;
        let entries: Vec<String> = rest.into_iter().take(limit).collect();
        let next_cursor = if more {
            entries.last().cloned().unwrap_or_default()
        } else {
            String::new()
        };
        Ok(ListdirPage {
            entries,
            next_cursor,
            order: String::new(),
        })
    }

    fn names(n: usize) -> Vec<String> {
        (0..n).map(|i| format!("n{i:05}")).collect()
    }

    // fake_stream serves `names` in filesystem order (here: reversed,
    // so not name order) with index cursors, like an agent with
    // listdir_stream. Every call is recorded as (cursor, limit); limit
    // 0 is a release.
    fn fake_stream(
        names: &[String],
        calls: &mut Vec<(String, usize)>,
        cursor: &str,
        limit: usize,
    ) -> Result<ListdirPage<String>, String> {
        calls.push((cursor.to_string(), limit));
        if limit == 0 {
            return Ok(ListdirPage { entries: Vec::new(), next_cursor: String::new(), order: ORDER_FS.to_string() });
        }
        let start: usize = if cursor.is_empty() { 0 } else { cursor.trim_start_matches("h:").parse().unwrap() };
        let rev: Vec<String> = names.iter().rev().cloned().collect();
        let end = (start + limit).min(rev.len());
        let next_cursor = if end < rev.len() { format!("h:{end}") } else { String::new() };
        Ok(ListdirPage { entries: rev[start..end].to_vec(), next_cursor, order: ORDER_FS.to_string() })
    }

    #[test]
    fn fs_order_walk_sees_every_entry_once() {
        let all = names(LISTDIR_PAGE_SIZE * 2 + 5);
        let mut calls = Vec::new();
        let mut got = Vec::new();
        let cursor = walk_dir_pages(
            usize::MAX,
            |c, l| fake_stream(&all, &mut calls, c, l),
            |e| {
                got.push(e);
                true
            },
        )
        .unwrap();
        assert_eq!(cursor, "");
        assert_eq!(calls.len(), 3);
        assert!(calls.iter().all(|(_, l)| *l > 0), "no release after a full walk");
        got.sort();
        assert_eq!(got, all);
    }

    #[test]
    fn fs_order_early_stop_releases_listing() {
        let all = names(LISTDIR_PAGE_SIZE * 2);
        let mut calls = Vec::new();
        let mut seen = 0;
        walk_dir_pages(
            usize::MAX,
            |c, l| fake_stream(&all, &mut calls, c, l),
            |_| {
                seen += 1;
                seen < 3
            },
        )
        .unwrap();
        assert_eq!(calls.last().unwrap(), &(format!("h:{LISTDIR_PAGE_SIZE}"), 0));
    }

    #[test]
    fn fs_order_max_entries_releases_listing() {
        let all = names(LISTDIR_PAGE_SIZE + 50);
        let mut calls = Vec::new();
        let cursor = walk_dir_pages(LISTDIR_PAGE_SIZE, |c, l| fake_stream(&all, &mut calls, c, l), |_| true).unwrap();
        assert!(!cursor.is_empty(), "a cut listing still reports more");
        assert_eq!(calls, vec![(String::new(), LISTDIR_PAGE_SIZE), (cursor, 0)]);
    }

    #[test]
    fn name_order_never_sends_release() {
        let all = names(LISTDIR_PAGE_SIZE * 2);
        let refs: Vec<&str> = all.iter().map(|s| s.as_str()).collect();
        let mut calls = Vec::new();
        let mut seen = 0;
        walk_dir_pages(
            LISTDIR_PAGE_SIZE + 1,
            |c, l| fake_dir(&refs, &mut calls, c, l),
            |_| {
                seen += 1;
                seen < 5
            },
        )
        .unwrap();
        assert_eq!(calls, vec![LISTDIR_PAGE_SIZE]);
    }

    #[test]
    fn walks_every_page_in_order() {
        let all = names(LISTDIR_PAGE_SIZE * 2 + 5);
        let refs: Vec<&str> = all.iter().map(|s| s.as_str()).collect();
        let mut calls = Vec::new();
        let mut got = Vec::new();
        let cursor = walk_dir_pages(
            usize::MAX,
            |c, l| fake_dir(&refs, &mut calls, c, l),
            |e| {
                got.push(e);
                true
            },
        )
        .unwrap();
        assert_eq!(got, all);
        assert_eq!(cursor, "");
        assert_eq!(calls.len(), 3);
    }

    #[test]
    fn stops_at_max_entries_with_resumable_cursor() {
        let all = names(LISTDIR_PAGE_SIZE + 50);
        let refs: Vec<&str> = all.iter().map(|s| s.as_str()).collect();
        let max = LISTDIR_PAGE_SIZE + 10;
        let mut calls = Vec::new();
        let mut got = Vec::new();
        let cursor = walk_dir_pages(
            max,
            |c, l| fake_dir(&refs, &mut calls, c, l),
            |e| {
                got.push(e);
                true
            },
        )
        .unwrap();
        assert_eq!(got.len(), max);
        assert_eq!(calls, vec![LISTDIR_PAGE_SIZE, 10]);
        assert_eq!(cursor, all[max - 1]);
    }

    #[test]
    fn visit_can_stop_early() {
        let all = names(LISTDIR_PAGE_SIZE * 3);
        let refs: Vec<&str> = all.iter().map(|s| s.as_str()).collect();
        let mut calls = Vec::new();
        let mut seen = 0;
        let cursor = walk_dir_pages(
            usize::MAX,
            |c, l| fake_dir(&refs, &mut calls, c, l),
            |_| {
                seen += 1;
                seen < 3
            },
        )
        .unwrap();
        assert_eq!(seen, 3);
        assert_eq!(calls.len(), 1);
        assert_eq!(cursor, "");
    }

    #[test]
    fn fetch_error_is_returned() {
        let mut visited = 0;
        let mut first = true;
        let err = walk_dir_pages(
            usize::MAX,
            |_, l| {
                if first {
                    first = false;
                    Ok(ListdirPage {
                        entries: (0..l).map(|i| i.to_string()).collect(),
                        next_cursor: "c".to_string(),
                        order: String::new(),
                    })
                } else {
                    Err("readdir: boom".to_string())
                }
            },
            |_| {
                visited += 1;
                true
            },
        )
        .unwrap_err();
        assert_eq!(err, "readdir: boom");
        assert_eq!(visited, LISTDIR_PAGE_SIZE);
    }

    #[test]
    fn a_stuck_cursor_is_an_error() {
        // The host sends the same cursor for ever, with entries and without.
        for (order, entries) in [("", 1), ("", 0), (ORDER_FS, 0)] {
            let mut calls = 0;
            let walked = walk_dir_pages(
                usize::MAX,
                |_, l| {
                    calls += usize::from(l > 0);
                    Ok(ListdirPage {
                        entries: vec!["x"; entries],
                        next_cursor: "same".to_string(),
                        order: order.to_string(),
                    })
                },
                |_| true,
            );
            assert!(walked.is_err());
            assert_eq!(calls, 2);
        }
    }

    // Agents before the fix give every page of a listing the same cursor.
    #[test]
    fn fs_order_goes_on_with_the_same_cursor() {
        let mut left = 5;
        let mut seen = 0;
        walk_dir_pages(
            usize::MAX,
            |_, _| {
                left -= 1;
                Ok(ListdirPage {
                    entries: vec!["x"; 10],
                    next_cursor: if left > 0 { "same".to_string() } else { String::new() },
                    order: ORDER_FS.to_string(),
                })
            },
            |_| {
                seen += 1;
                true
            },
        )
        .unwrap();
        assert_eq!(seen, 50);
    }

    #[test]
    fn missing_is_one_line_and_a_list() {
        let mut m = Missing::default();
        assert_eq!(m.summary(), "");
        m.add("/a\nb", "permission denied");
        assert_eq!(m.summary(), "incomplete: /a\\nb: permission denied");
        for i in 0..MAX_MISSING_LINES + 4 {
            m.add(&format!("/{i}"), "gone");
        }
        assert_eq!(m.summary(), format!("incomplete: /a\\nb: permission denied, and {} more", MAX_MISSING_LINES + 4));
        assert!(m.report().ends_with("and 5 more\n"));
    }

    #[test]
    fn page_json_shape() {
        let req = serde_json::to_string(&ListdirPageRequest {
            path: "/etc",
            cursor: "",
            limit: 7,
            order: "",
            close: false,
        })
        .unwrap();
        assert_eq!(req, r#"{"path":"/etc","limit":7}"#);
        let req = serde_json::to_string(&ListdirPageRequest {
            path: "/etc",
            cursor: "c",
            limit: 0,
            order: ORDER_FS,
            close: true,
        })
        .unwrap();
        assert_eq!(req, r#"{"path":"/etc","cursor":"c","limit":0,"order":"fs","close":true}"#);
        let page: ListdirPage<String> =
            serde_json::from_str(r#"{"entries":["a"],"next_cursor":"x"}"#).unwrap();
        assert_eq!(page.entries, vec!["a".to_string()]);
        assert_eq!(page.next_cursor, "x");
    }
}

#[cfg(test)]
mod list_dir_paging_tests {
    use super::*;

    #[test]
    fn list_dir_limit_defaults_and_clamps() {
        assert_eq!(list_dir_limit(0), LIST_DIR_MAX_ENTRIES);
        assert_eq!(list_dir_limit(5), 5);
        assert_eq!(
            list_dir_limit(LIST_DIR_MAX_ENTRIES + 1),
            LIST_DIR_MAX_ENTRIES
        );
    }

    #[test]
    fn walk_resumes_after_start_cursor() {
        let all: Vec<String> = (0..30).map(|i| format!("n{i:02}")).collect();
        let mut got = Vec::new();
        let mut cursors = Vec::new();
        let next = walk_dir_pages_from(
            "n09",
            10,
            |c, l| {
                cursors.push(c.to_string());
                let rest: Vec<String> = all.iter().filter(|n| n.as_str() > c).cloned().collect();
                let more = rest.len() > l;
                let entries: Vec<String> = rest.into_iter().take(l).collect();
                let next_cursor = if more {
                    entries.last().cloned().unwrap()
                } else {
                    String::new()
                };
                Ok(ListdirPage {
                    entries,
                    next_cursor,
                    order: String::new(),
                })
            },
            |e| {
                got.push(e);
                true
            },
        )
        .unwrap();
        assert_eq!(cursors, vec!["n09".to_string()]);
        assert_eq!(got, all[10..20].to_vec());
        assert_eq!(next, "n19");
    }

    #[test]
    fn list_dir_response_omits_empty_cursor() {
        let resp = ListDirResponse::default();
        assert_eq!(serde_json::to_string(&resp).unwrap(), r#"{"entries":[]}"#);
        let req: ListDirRequest = serde_json::from_str(r#"{"path":"/"}"#).unwrap();
        assert_eq!((req.cursor.as_str(), req.limit), ("", 0));
    }
}

#[cfg(test)]
mod browse_tests {
    use super::*;

    #[test]
    fn snapshot_request_carries_browse_fields() {
        let req: ListDirRequest = serde_json::from_str(
            r#"{"path":"/var","browse":true,"snapshot":"b1.x","offset":200,"limit":100,
                "sort":"size","desc":true,"dirs_first":true,"hide_hidden":true,"filter":"log"}"#,
        )
        .unwrap();
        let body = serde_json::to_string(&snapshot_page_request(&req)).unwrap();
        assert_eq!(
            body,
            r#"{"path":"/var","order":"snapshot","snapshot":"b1.x","offset":200,"limit":100,"sort":"size","desc":true,"dirs_first":true,"hide_hidden":true,"filter":"log"}"#
        );
        let first: ListDirRequest =
            serde_json::from_str(r#"{"path":"/","browse":true,"fs_order":true}"#).unwrap();
        assert_eq!(
            serde_json::to_string(&snapshot_page_request(&first)).unwrap(),
            r#"{"path":"/","order":"snapshot","offset":0,"limit":10000,"fs_order":true}"#
        );
    }

    #[test]
    fn entries_carry_real_modes_and_links() {
        let entry = |json: &str| list_entry_to_file_entry(serde_json::from_str(json).unwrap());
        for (json, mode, known) in [
            (r#"{"name":"f","mode":420,"is_link":false}"#, 0o100644, true),
            (r#"{"name":"suid","mode":2541,"is_link":false}"#, 0o104755, true),
            (r#"{"name":"d","is_dir":true,"mode":1023,"is_link":false}"#, 0o041777, true),
            (r#"{"name":"none","mode":0,"is_link":false}"#, 0o100000, true),
            (r#"{"name":"open","mode":511,"is_link":false}"#, 0o100777, true),
            // Agents before #566: no is_link, and mode left out when 0.
            (r#"{"name":"old","mode":420}"#, 0o100644, true),
            (r#"{"name":"old-dir","is_dir":true,"mode":511}"#, 0o040777, true),
            (r#"{"name":"old-none"}"#, 0o100000, false),
            (r#"{"name":"old-maybe-link","mode":511}"#, 0o100000, false),
        ] {
            let e = entry(json);
            assert_eq!((e.mode, e.mode_known), (mode, known), "{json}");
        }
        let link = entry(r#"{"name":"l","mode":511,"is_link":true,"link_target":"../x"}"#);
        assert_eq!((link.mode, link.mode_known), (0o120777, true));
        assert_eq!(link.symlink_target, "../x");
    }

    #[test]
    fn range_is_sent_by_the_agent_or_returned() {
        let args = |to_stream| ReadRangeArgs { path: "/a".into(), offset: 0, length: 9, to_stream };
        assert_eq!(serde_json::to_string(&args(false)).unwrap(), r#"{"path":"/a","offset":0,"length":9}"#);
        assert!(serde_json::to_string(&args(true)).unwrap().contains(r#""to_stream":true"#));
        let sent = |json| serde_json::from_str::<ReadRangeResp>(json).unwrap().sent;
        assert_eq!(sent(r#"{"sent":0}"#), Some(0));
        assert_eq!(sent(r#"{"data":"YQ==","eof":true,"size":1,"mode":420}"#), None);
    }

    #[test]
    fn browse_response_maps_snapshot_page() {
        let page: SnapshotPage = serde_json::from_str(
            r#"{"entries":[{"name":"a","is_dir":true,"size":4096,"mtime_unix":2}],"order":"snapshot",
                "snapshot":"b1.x","total":300,"dir_total":301,"offset":100,
                "taken_at_unix_nano":5,"has_more":true}"#,
        )
        .unwrap();
        let resp = browse_response(page);
        assert!(resp.browse && resp.has_more && !resp.too_large);
        assert_eq!((resp.total, resp.dir_total, resp.offset), (300, 301, 100));
        assert_eq!(resp.entries[0].mode, 0o040000);
        assert_eq!(resp.entries[0].mtime_unix_nano, 2_000_000_000);
        let json = serde_json::to_string(&resp).unwrap();
        assert!(json.contains(r#""browse":true"#) && json.contains(r#""snapshot":"b1.x""#));
        assert!(!json.contains("next_cursor") && !json.contains("too_large"));
    }

    #[test]
    fn browse_response_from_an_agent_without_snapshots() {
        // Such an agent ignores "order" and answers in name order.
        let page: SnapshotPage =
            serde_json::from_str(r#"{"entries":[{"name":"a"}],"next_cursor":"c1"}"#).unwrap();
        let resp = browse_response(page);
        assert!(!resp.browse);
        assert_eq!(resp.next_cursor, "c1");
        assert_eq!(
            serde_json::to_string(&resp).unwrap(),
            r#"{"entries":[{"name":"a","mode":32768,"size":0,"mtime_unix_nano":0}],"next_cursor":"c1"}"#
        );
    }

    #[test]
    fn too_large_page_keeps_its_flag() {
        let page: SnapshotPage = serde_json::from_str(
            r#"{"entries":[],"order":"snapshot","too_large":true,"has_more":true,"offset":10}"#,
        )
        .unwrap();
        let resp = browse_response(page);
        assert!(resp.browse && resp.too_large && resp.has_more);
        assert!(resp.snapshot.is_empty());
        assert_eq!(resp.offset, 10);
    }
}
