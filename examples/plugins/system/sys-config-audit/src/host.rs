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
}

/// Stat result: only what the plugin uses.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct StatInfo {
    pub is_dir: bool,
    pub size: i64,
}

pub trait Host {
    /// Whole-file read. Err carries the host's error string.
    fn read(&mut self, path: &str) -> Result<String, String>;
    fn stat(&mut self, path: &str) -> Result<StatInfo, String>;
    /// A symlink's target as readlink(2) returns it, not followed
    /// (host_fs_readlink). Err carries the host's error string.
    fn readlink(&mut self, path: &str) -> Result<String, String>;
    /// One page of a directory listing (host_fs_listdir_page).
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
// host_fs_listdir_page returns one page of a directory in sorted name
// order, {"entries": [...], "next_cursor": "..."}, with next_cursor
// empty on the last page. Walking a directory a page at a time keeps
// this plugin's memory bounded by the page size rather than by how
// many entries happen to be on disk.

pub const LISTDIR_PAGE_SIZE: usize = 1000;

#[derive(Serialize)]
pub struct ListdirPageRequest<'a> {
    pub path: &'a str,
    #[serde(skip_serializing_if = "str::is_empty")]
    pub cursor: &'a str,
    pub limit: usize,
}

// walk_dir_pages runs the paging loop. `fetch(cursor, limit)` returns
// one page; `visit` sees each entry in name order and returns false to
// stop. At most `max_entries` entries are visited, and the last page
// asks only for what is left, so the returned cursor resumes right
// after the last visited entry ("" once the directory is exhausted or
// `visit` stopped the walk). A failed fetch returns its error; entries
// from earlier pages have already been visited by then.
pub fn walk_dir_pages<T>(
    max_entries: usize,
    mut fetch: impl FnMut(&str, usize) -> Result<ListdirPage<T>, String>,
    mut visit: impl FnMut(T) -> bool,
) -> Result<String, String> {
    let mut cursor = String::new();
    let mut seen = 0usize;
    loop {
        let limit = LISTDIR_PAGE_SIZE.min(max_entries.saturating_sub(seen));
        if limit == 0 {
            return Ok(cursor);
        }
        let page = fetch(&cursor, limit)?;
        for e in page.entries.into_iter().take(limit) {
            seen += 1;
            if !visit(e) {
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

/// list_dir collects up to max_entries entries. The bool reports a
/// listing cut at max_entries. A failure after the first page keeps
/// what was read.
pub fn list_dir(
    h: &mut dyn Host,
    path: &str,
    max_entries: usize,
) -> Result<(Vec<DirEntryJSON>, bool), String> {
    let mut out = Vec::new();
    match for_each_dir_entry(h, path, max_entries, |e| {
        out.push(e);
        true
    }) {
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

    #[host_fn("platypus")]
    extern "ExtismHost" {
        fn host_fs_read(path: String) -> Json<Envelope>;
        fn host_fs_listdir_page(req: String) -> Json<Envelope>;
        fn host_fs_stat(path: String) -> Json<Envelope>;
        fn host_fs_readlink(path: String) -> Json<Envelope>;
        fn host_kv_get(key: String) -> Json<Envelope>;
        fn host_kv_put(key: String, val: String) -> Json<Envelope>;
    }

    // host_log is the agent's plugin log (shown per plugin in the UI).
    // It takes (level: i32, msg offset: i64), which #[host_fn] cannot
    // express (it passes every argument as a memory offset), so it is
    // declared as a raw import.
    #[link(wasm_import_module = "platypus")]
    extern "C" {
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

    fn call(r: Result<Json<Envelope>, Error>) -> Result<serde_json::Value, String> {
        let env = r.map_err(|e| e.to_string())?.0;
        if env.ok {
            Ok(env.data)
        } else {
            Err(env.error)
        }
    }

    impl Host for WasmHost {
        fn read(&mut self, path: &str) -> Result<String, String> {
            let v = call(unsafe { host_fs_read(path.to_string()) })?;
            v.as_str().map(|s| s.to_string()).ok_or_else(|| "fs_read: not a string".to_string())
        }

        fn stat(&mut self, path: &str) -> Result<StatInfo, String> {
            let v = call(unsafe { host_fs_stat(path.to_string()) })?;
            Ok(StatInfo {
                is_dir: v.get("is_dir").and_then(|x| x.as_bool()).unwrap_or(false),
                size: v.get("size").and_then(|x| x.as_i64()).unwrap_or(0),
            })
        }

        fn readlink(&mut self, path: &str) -> Result<String, String> {
            let v = call(unsafe { host_fs_readlink(path.to_string()) })?;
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
            let req = serde_json::to_string(&ListdirPageRequest { path, cursor, limit })
                .map_err(|e| e.to_string())?;
            let v = call(unsafe { host_fs_listdir_page(req) })?;
            serde_json::from_value(v).map_err(|e| format!("decode: {e}"))
        }

        fn kv_get(&mut self, key: &str) -> Result<Option<String>, String> {
            let v = call(unsafe { host_kv_get(key.to_string()) })?;
            Ok(v.as_str().map(|s| s.to_string()))
        }

        fn kv_put(&mut self, key: &str, val: &str) -> Result<(), String> {
            call(unsafe { host_kv_put(key.to_string(), val.to_string()) }).map(|_| ())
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
    }

    impl FakeHost {
        pub fn new() -> Self {
            let mut h = FakeHost::default();
            h.dirs.insert("/".to_string());
            h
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
            if self.dirs.contains(path) {
                return Ok(StatInfo { is_dir: true, size: 0 });
            }
            match self.files.get(path) {
                Some(b) => Ok(StatInfo { is_dir: false, size: b.len() as i64 }),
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
            let rest: Vec<DirEntryJSON> = self
                .children(path)
                .into_iter()
                .filter(|e| cursor.is_empty() || e.name.as_str() > cursor)
                .collect();
            let more = rest.len() > limit;
            let entries: Vec<DirEntryJSON> = rest.into_iter().take(limit).collect();
            let next_cursor = if more { entries.last().map(|e| e.name.clone()).unwrap_or_default() } else { String::new() };
            Ok(ListdirPage { entries, next_cursor })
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
        let mut h = fake::FakeHost::new();
        for i in 0..5 {
            h.add_file(&format!("/d/f{i}"), "");
        }
        let (v, t) = list_dir(&mut h, "/d", 3).unwrap();
        assert_eq!(v.len(), 3);
        assert!(t);
        let (v, t) = list_dir(&mut h, "/d", 5).unwrap();
        assert_eq!(v.len(), 5);
        assert!(!t);
    }
}
