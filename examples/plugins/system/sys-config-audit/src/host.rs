// Host access behind a trait, so the auditors, the walk and the
// resume logic run unchanged against the agent (wasm32) and against an
// in-memory fake in native unit tests.

use serde::{Deserialize, Serialize};

#[derive(Deserialize, Serialize, Default, Clone, Debug)]
pub struct DirEntryJSON {
    pub name: String,
    #[serde(default)]
    pub is_dir: bool,
    // Mode is the POSIX mode bits per host_fs.go's posixMode helper:
    // low 9 = rwx perms, plus SUID (0o4000), SGID (0o2000), sticky
    // (0o1000). Mask `& 0o004` for "world-readable", which the
    // auditors flag on credential files.
    #[serde(default)]
    pub mode: u32,
}

#[derive(Deserialize, Debug)]
pub struct ListdirPage<T> {
    // A named default fn, unlike a bare `default`, does not make serde
    // require T: Default.
    #[serde(default = "Vec::new")]
    pub entries: Vec<T>,
    #[serde(default)]
    pub next_cursor: String,
    /// "fs" on filesystem-order pages; empty from agents that only page
    /// in name order.
    #[serde(default)]
    pub order: String,
}

/// Stat result: only what the plugin uses.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct StatInfo {
    pub is_dir: bool,
    pub size: i64,
    /// POSIX mode bits, as in DirEntryJSON.mode.
    pub mode: u32,
}

pub trait Host {
    /// Whole-file read. Err carries the host's error string.
    fn read(&mut self, path: &str) -> Result<String, String>;
    fn stat(&mut self, path: &str) -> Result<StatInfo, String>;
    /// A symlink's target as readlink(2) returns it, not followed
    /// (host_fs_readlink). Err carries the host's error string.
    fn readlink(&mut self, path: &str) -> Result<String, String>;
    /// One page of a directory listing (host_fs_listdir_page), asked
    /// for in filesystem order. limit 0 releases the listing `cursor`
    /// names (see walk_dir_pages).
    fn list_page(
        &mut self,
        path: &str,
        cursor: &str,
        limit: usize,
    ) -> Result<ListdirPage<DirEntryJSON>, String>;
    /// None when the key does not exist.
    fn kv_get(&mut self, key: &str) -> Result<Option<String>, String>;
    fn kv_put(&mut self, key: &str, val: &str) -> Result<(), String>;
    /// Warn-level plugin log line. Implementations dedupe.
    fn log_warn(&mut self, _msg: &str) {}
}

/// is_not_found: a missing path is a normal answer for the optional
/// paths this plugin probes (and for processes that exit mid-walk).
pub fn is_not_found(err: &str) -> bool {
    err.contains("no such file or directory")
        || err.contains("not a directory")
        || err.contains("no such process")
}

pub fn is_denied(err: &str) -> bool {
    err.contains("capability_denied") || err.contains("permission denied")
}

/// read_opt reads a file and logs why it could not, except when the
/// file is simply absent.
pub fn read_opt(h: &mut dyn Host, path: &str) -> Option<String> {
    match h.read(path) {
        Ok(s) => Some(s),
        Err(e) => {
            if !is_not_found(&e) {
                h.log_warn(&format!("fs_read {path}: {e}"));
            }
            None
        }
    }
}

/// read_quiet reads a file without logging: used for evidence probes
/// where a denial is expected (e.g. a unit symlinked out of /etc).
pub fn read_quiet(h: &mut dyn Host, path: &str) -> Option<String> {
    h.read(path).ok()
}

/// now_ms reads a monotonic millisecond clock. wasm32-unknown-unknown
/// has no clock and the host exposes none, so the plugin uses
/// /proc/uptime (seconds since boot, 10 ms resolution). None off Linux;
/// the segment budget then falls back to counting entries only.
pub fn now_ms(h: &mut dyn Host) -> Option<u64> {
    let s = h.read("/proc/uptime").ok()?;
    parse_uptime_ms(&s)
}

pub fn parse_uptime_ms(s: &str) -> Option<u64> {
    let first = s.split_whitespace().next()?;
    let (secs, frac) = match first.split_once('.') {
        Some((a, b)) => (a, b),
        None => (first, ""),
    };
    let secs: u64 = secs.parse().ok()?;
    let mut ms = 0u64;
    let mut scale = 100u64;
    for c in frac.chars().take(3) {
        ms += c.to_digit(10)? as u64 * scale;
        scale /= 10;
    }
    Some(secs * 1000 + ms)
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

pub const LISTDIR_PAGE_SIZE: usize = 1000;

/// ORDER_FS is the "order" value asking for filesystem order; pages
/// served that way carry it back.
pub const ORDER_FS: &str = "fs";

#[derive(Serialize)]
pub struct ListdirPageRequest<'a> {
    pub path: &'a str,
    #[serde(skip_serializing_if = "str::is_empty")]
    pub cursor: &'a str,
    pub limit: usize,
    #[serde(skip_serializing_if = "str::is_empty")]
    pub order: &'a str,
    /// close releases the filesystem-order listing `cursor` names.
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    pub close: bool,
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
pub fn walk_dir_pages<T>(
    max_entries: usize,
    mut fetch: impl FnMut(&str, usize) -> Result<ListdirPage<T>, String>,
    mut visit: impl FnMut(T) -> bool,
) -> Result<String, String> {
    let mut cursor = String::new();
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
        for e in page.entries.into_iter().take(limit) {
            seen += 1;
            if !visit(e) {
                release_listing(&mut fetch, &page.next_cursor, streaming);
                return Ok(String::new());
            }
        }
        // An empty or unchanged cursor ends the walk; the second guards
        // against looping forever on a cursor that does not advance.
        if page.next_cursor.is_empty() || page.next_cursor == cursor {
            return Ok(String::new());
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

/// for_each_dir_entry visits up to max_entries entries of path. Ok(true)
/// means the listing was cut at max_entries (more entries exist).
pub fn for_each_dir_entry(
    h: &mut dyn Host,
    path: &str,
    max_entries: usize,
    visit: impl FnMut(DirEntryJSON) -> bool,
) -> Result<bool, String> {
    let cursor = walk_dir_pages(max_entries, |c, l| h.list_page(path, c, l), visit)?;
    Ok(!cursor.is_empty())
}

/// list_dir collects up to max_entries entries, in name order whatever
/// order the agent listed them in, so walks and reports do not depend
/// on directory order. The bool reports a listing cut at max_entries
/// (which entries made the cut follows the listing order). A failure
/// after the first page keeps what was read.
pub fn list_dir(
    h: &mut dyn Host,
    path: &str,
    max_entries: usize,
) -> Result<(Vec<DirEntryJSON>, bool), String> {
    let mut out = Vec::new();
    let res = for_each_dir_entry(h, path, max_entries, |e| {
        out.push(e);
        true
    });
    out.sort_by(|a, b| a.name.cmp(&b.name));
    match res {
        Ok(truncated) => Ok((out, truncated)),
        Err(e) if out.is_empty() => Err(e),
        Err(_) => Ok((out, true)),
    }
}

/// list_dir_opt is list_dir for optional directories: None (after
/// logging anything but "absent") when it cannot be read.
pub fn list_dir_opt(h: &mut dyn Host, path: &str, max_entries: usize) -> Option<Vec<DirEntryJSON>> {
    match list_dir(h, path, max_entries) {
        Ok((v, _)) => Some(v),
        Err(e) => {
            if !is_not_found(&e) {
                h.log_warn(&format!("fs_listdir_page {path}: {e}"));
            }
            None
        }
    }
}

// ---------- the agent ----------

#[cfg(target_arch = "wasm32")]
pub use wasm::WasmHost;

#[cfg(target_arch = "wasm32")]
mod wasm {
    use super::*;
    use extism_pdk::*;
    use std::collections::HashSet;

    // Plain imports, not #[host_fn]: that one never frees what the host
    // returns, and extism goes through all blocks on each call, so many
    // calls would take quadratic time.
    #[link(wasm_import_module = "platypus")]
    extern "C" {
        fn host_fs_read(path: u64) -> u64;
        fn host_fs_listdir_page(req: u64) -> u64;
        fn host_fs_stat(path: u64) -> u64;
        fn host_fs_readlink(path: u64) -> u64;
        fn host_kv_get(key: u64) -> u64;
        fn host_kv_put(key: u64, val: u64) -> u64;
        // host_log is the agent's plugin log (shown per plugin in the UI).
        fn host_log(level: i32, msg: u64) -> i32;
    }

    const LOG_LEVEL_WARN: i32 = 2;

    #[derive(Deserialize, Default)]
    struct Envelope {
        ok: bool,
        #[serde(default)]
        data: serde_json::Value,
        #[serde(default)]
        error: String,
    }

    /// WasmHost calls the agent's host functions. Each distinct log
    /// message is written once per instance, up to 256 messages, so
    /// walking /proc cannot flood the log.
    #[derive(Default)]
    pub struct WasmHost {
        logged: HashSet<String>,
    }

    fn arg(s: &str) -> Result<ManagedMemory, String> {
        Memory::new(&s).map(ManagedMemory::new).map_err(|e| e.to_string())
    }

    fn call(f: unsafe extern "C" fn(u64) -> u64, s: &str) -> Result<serde_json::Value, String> {
        let s = arg(s)?;
        reply(unsafe { f(s.offset()) })
    }

    fn reply(at: u64) -> Result<serde_json::Value, String> {
        let mem = ManagedMemory::new(Memory::from(at));
        let env: Envelope = serde_json::from_slice(&mem.0.to_vec()).map_err(|e| e.to_string())?;
        if env.ok {
            Ok(env.data)
        } else {
            Err(env.error)
        }
    }

    impl Host for WasmHost {
        fn read(&mut self, path: &str) -> Result<String, String> {
            let v = call(host_fs_read, path)?;
            v.as_str().map(|s| s.to_string()).ok_or_else(|| "fs_read: not a string".to_string())
        }

        fn stat(&mut self, path: &str) -> Result<StatInfo, String> {
            let v = call(host_fs_stat, path)?;
            Ok(StatInfo {
                is_dir: v.get("is_dir").and_then(|x| x.as_bool()).unwrap_or(false),
                size: v.get("size").and_then(|x| x.as_i64()).unwrap_or(0),
                mode: v.get("mode").and_then(|x| x.as_u64()).unwrap_or(0) as u32,
            })
        }

        fn readlink(&mut self, path: &str) -> Result<String, String> {
            let v = call(host_fs_readlink, path)?;
            v.get("target")
                .and_then(|t| t.as_str())
                .map(|s| s.to_string())
                .ok_or_else(|| "fs_readlink: no target".to_string())
        }

        fn list_page(
            &mut self,
            path: &str,
            cursor: &str,
            limit: usize,
        ) -> Result<ListdirPage<DirEntryJSON>, String> {
            let req = serde_json::to_string(&ListdirPageRequest { path, cursor, limit, order: ORDER_FS, close: limit == 0 })
                .map_err(|e| e.to_string())?;
            let v = call(host_fs_listdir_page, &req)?;
            serde_json::from_value(v).map_err(|e| format!("decode: {e}"))
        }

        fn kv_get(&mut self, key: &str) -> Result<Option<String>, String> {
            let v = call(host_kv_get, key)?;
            Ok(v.as_str().map(|s| s.to_string()))
        }

        fn kv_put(&mut self, key: &str, val: &str) -> Result<(), String> {
            let (key, val) = (arg(key)?, arg(val)?);
            reply(unsafe { host_kv_put(key.offset(), val.offset()) }).map(|_| ())
        }

        fn log_warn(&mut self, msg: &str) {
            if self.logged.len() >= 256 || !self.logged.insert(msg.to_string()) {
                return;
            }
            if let Ok(mem) = Memory::from_bytes(msg.as_bytes()) {
                unsafe {
                    host_log(LOG_LEVEL_WARN, mem.offset());
                }
                mem.free();
            }
        }
    }
}

// ---------- in-memory fake for native tests ----------

#[cfg(test)]
pub mod fake {
    use super::*;
    use std::collections::{BTreeMap, BTreeSet};

    thread_local! {
        static FS_ORDER: std::cell::Cell<bool> = const { std::cell::Cell::new(false) };
    }

    /// FakeHost serves an in-memory tree. Every host call advances the
    /// clock by `tick_ms`, so time budgets can be exercised.
    #[derive(Default)]
    pub struct FakeHost {
        pub files: BTreeMap<String, String>,
        pub dirs: BTreeSet<String>,
        pub modes: BTreeMap<String, u32>,
        pub denied: BTreeSet<String>,
        /// Symlinks: path -> raw target, as host_fs_readlink returns it.
        pub links: BTreeMap<String, String>,
        /// Paths whose readlink fails as for another user's process.
        pub readlink_denied: BTreeSet<String>,
        /// Fail every readlink like an agent without host_fs_readlink.
        pub no_readlink: bool,
        pub kv: BTreeMap<String, String>,
        pub kv_fail: bool,
        pub clock_ms: u64,
        pub tick_ms: u64,
        pub no_clock: bool,
        pub calls: u64,
        pub list_calls: Vec<String>,
        /// fs_order serves listings like an agent with listdir_stream:
        /// reverse name order, opaque cursors valid while the listing
        /// is open, "order": "fs". Off: name order with name cursors,
        /// like an older agent.
        pub fs_order: bool,
        /// Filesystem-order listings opened and not yet finished or
        /// released; a walk must leave none behind.
        pub open_streams: BTreeSet<String>,
        stream_seq: u64,
    }

    impl FakeHost {
        /// new builds an empty tree; it serves filesystem-order
        /// listings inside in_both_orders' second run.
        pub fn new() -> Self {
            let mut h = FakeHost { fs_order: FS_ORDER.with(|c| c.get()), ..FakeHost::default() };
            h.dirs.insert("/".to_string());
            h
        }
        /// in_both_orders runs a test body twice: with hosts that page
        /// in name order (an older agent), then with hosts that stream
        /// in filesystem order.
        pub fn in_both_orders(f: impl Fn()) {
            for fs in [false, true] {
                FS_ORDER.with(|c| c.set(fs));
                f();
            }
            FS_ORDER.with(|c| c.set(false));
        }
        pub fn add_dir(&mut self, p: &str) {
            let mut cur = String::new();
            for c in p.trim_matches('/').split('/') {
                if c.is_empty() {
                    continue;
                }
                cur.push('/');
                cur.push_str(c);
                self.dirs.insert(cur.clone());
            }
        }
        pub fn add_file(&mut self, p: &str, body: &str) {
            if let Some(i) = p.rfind('/') {
                if i > 0 {
                    self.add_dir(&p[..i]);
                }
            }
            self.files.insert(p.to_string(), body.to_string());
        }
        fn tick(&mut self) {
            self.calls += 1;
            self.clock_ms += self.tick_ms;
        }
        fn check(&self, path: &str) -> Result<(), String> {
            for d in &self.denied {
                if path == d || path.starts_with(&format!("{d}/")) {
                    return Err("capability_denied: path_not_in_allowlist".to_string());
                }
            }
            Ok(())
        }
        fn children(&self, dir: &str) -> Vec<DirEntryJSON> {
            let prefix = if dir == "/" { "/".to_string() } else { format!("{dir}/") };
            let mut names: BTreeMap<String, bool> = BTreeMap::new();
            for d in &self.dirs {
                if let Some(rest) = d.strip_prefix(&prefix) {
                    if !rest.is_empty() && !rest.contains('/') {
                        names.insert(rest.to_string(), true);
                    }
                }
            }
            for f in self.files.keys() {
                if let Some(rest) = f.strip_prefix(&prefix) {
                    if !rest.is_empty() && !rest.contains('/') {
                        names.insert(rest.to_string(), false);
                    }
                }
            }
            names
                .into_iter()
                .map(|(name, is_dir)| {
                    let full = format!("{prefix}{name}");
                    DirEntryJSON {
                        mode: *self.modes.get(&full).unwrap_or(&0o640),
                        name,
                        is_dir,
                    }
                })
                .collect()
        }
    }

    impl FakeHost {
        /// stream_page serves one filesystem-order page. The cursor is
        /// "<listing id>:<offset>" and only valid while the listing is
        /// open; limit 0 releases it.
        fn stream_page(&mut self, path: &str, cursor: &str, limit: usize) -> Result<ListdirPage<DirEntryJSON>, String> {
            let (id, start) = if cursor.is_empty() {
                self.stream_seq += 1;
                (self.stream_seq.to_string(), 0)
            } else {
                let (id, off) = cursor.split_once(':').ok_or("invalid_cursor")?;
                if !self.open_streams.remove(id) {
                    return Err("invalid_cursor: listing closed".into());
                }
                (id.to_string(), off.parse::<usize>().map_err(|e| e.to_string())?)
            };
            let fs_order: Vec<DirEntryJSON> = self.children(path).into_iter().rev().collect();
            let end = (start + limit).min(fs_order.len());
            let mut next_cursor = String::new();
            if limit > 0 && end < fs_order.len() {
                next_cursor = format!("{id}:{end}");
                self.open_streams.insert(id);
            }
            let entries = if limit == 0 { Vec::new() } else { fs_order[start..end].to_vec() };
            Ok(ListdirPage { entries, next_cursor, order: ORDER_FS.to_string() })
        }
    }

    impl Host for FakeHost {
        fn read(&mut self, path: &str) -> Result<String, String> {
            if path == "/proc/uptime" {
                self.clock_ms += self.tick_ms;
                if self.no_clock {
                    return Err("open: no such file or directory".into());
                }
                return Ok(format!("{}.{:02} 0.00\n", self.clock_ms / 1000, (self.clock_ms % 1000) / 10));
            }
            self.tick();
            self.check(path)?;
            self.files
                .get(path)
                .cloned()
                .ok_or_else(|| "open: no such file or directory".to_string())
        }
        fn stat(&mut self, path: &str) -> Result<StatInfo, String> {
            self.tick();
            self.check(path)?;
            let mode = *self.modes.get(path).unwrap_or(&0o640);
            if self.dirs.contains(path) {
                return Ok(StatInfo { is_dir: true, size: 0, mode });
            }
            match self.files.get(path) {
                Some(b) => Ok(StatInfo { is_dir: false, size: b.len() as i64, mode }),
                None => Err("stat: no such file or directory".into()),
            }
        }
        fn readlink(&mut self, path: &str) -> Result<String, String> {
            self.tick();
            if self.no_readlink {
                return Err("fs_readlink: unavailable".into());
            }
            self.check(path)?;
            if self.readlink_denied.contains(path) {
                return Err(format!("readlink: readlink {path}: permission denied"));
            }
            if let Some(t) = self.links.get(path) {
                return Ok(t.clone());
            }
            if self.dirs.contains(path) || self.files.contains_key(path) {
                return Err("not_a_symlink".into());
            }
            Err(format!("readlink: lstat {path}: no such file or directory"))
        }
        fn list_page(
            &mut self,
            path: &str,
            cursor: &str,
            limit: usize,
        ) -> Result<ListdirPage<DirEntryJSON>, String> {
            self.tick();
            self.list_calls.push(path.to_string());
            self.check(path)?;
            if !self.dirs.contains(path) {
                return Err("readdir: open: no such file or directory".into());
            }
            if self.fs_order {
                return self.stream_page(path, cursor, limit);
            }
            let rest: Vec<DirEntryJSON> = self
                .children(path)
                .into_iter()
                .filter(|e| cursor.is_empty() || e.name.as_str() > cursor)
                .collect();
            let more = rest.len() > limit;
            let entries: Vec<DirEntryJSON> = rest.into_iter().take(limit).collect();
            let next_cursor = if more { entries.last().map(|e| e.name.clone()).unwrap_or_default() } else { String::new() };
            Ok(ListdirPage { entries, next_cursor, order: String::new() })
        }
        fn kv_get(&mut self, key: &str) -> Result<Option<String>, String> {
            self.tick();
            Ok(self.kv.get(key).cloned())
        }
        fn kv_put(&mut self, key: &str, val: &str) -> Result<(), String> {
            self.tick();
            if self.kv_fail {
                return Err("capability_denied: kv".into());
            }
            if val.len() > 256 * 1024 {
                return Err("value_too_large".into());
            }
            self.kv.insert(key.to_string(), val.to_string());
            Ok(())
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn uptime_parses() {
        assert_eq!(parse_uptime_ms("12345.67 999.00\n"), Some(12_345_670));
        assert_eq!(parse_uptime_ms("5 1"), Some(5000));
        assert_eq!(parse_uptime_ms("x"), None);
    }

    #[test]
    fn list_dir_reports_truncation() {
        fake::FakeHost::in_both_orders(|| {
            let mut h = fake::FakeHost::new();
            for i in 0..5 {
                h.add_file(&format!("/d/f{i}"), "");
            }
            let (v, t) = list_dir(&mut h, "/d", 3).unwrap();
            assert_eq!(v.len(), 3);
            assert!(t);
            assert!(h.open_streams.is_empty(), "a cut listing is released");
            let (v, t) = list_dir(&mut h, "/d", 5).unwrap();
            let names: Vec<&str> = v.iter().map(|e| e.name.as_str()).collect();
            assert_eq!(names, vec!["f0", "f1", "f2", "f3", "f4"], "name order either way");
            assert!(!t);
        });
    }

    #[test]
    fn large_listing_pages_in_both_orders() {
        fake::FakeHost::in_both_orders(|| {
            let mut h = fake::FakeHost::new();
            let n = LISTDIR_PAGE_SIZE * 2 + 7;
            for i in 0..n {
                h.add_file(&format!("/big/f{i:05}"), "");
            }
            let mut seen = std::collections::HashSet::new();
            let cut = for_each_dir_entry(&mut h, "/big", usize::MAX, |e| {
                assert!(seen.insert(e.name), "an entry was returned twice");
                true
            })
            .unwrap();
            assert!(!cut);
            assert_eq!(seen.len(), n);
            assert!(h.open_streams.is_empty());
            // Stopping early releases the agent's listing.
            let mut k = 0;
            for_each_dir_entry(&mut h, "/big", usize::MAX, |_| {
                k += 1;
                k < 10
            })
            .unwrap();
            assert!(h.open_streams.is_empty());
        });
    }

    #[test]
    fn page_request_json() {
        let r = serde_json::to_string(&ListdirPageRequest { path: "/p", cursor: "", limit: 5, order: ORDER_FS, close: false }).unwrap();
        assert_eq!(r, r#"{"path":"/p","limit":5,"order":"fs"}"#);
        let r = serde_json::to_string(&ListdirPageRequest { path: "/p", cursor: "c", limit: 0, order: ORDER_FS, close: true }).unwrap();
        assert_eq!(r, r#"{"path":"/p","cursor":"c","limit":0,"order":"fs","close":true}"#);
    }
}
