// webapp.config scope (#405): configuration, exclude rules, the
// segment budget and the resumable, prioritised directory walk.
//
// Walk order, one queue per round:
//   tier 0  app directories derived from evidence (derive.rs), plus any
//           found later in docker-compose files
//   tier 1  webapp.extra_roots from the plugin config
//   tier 2  /var/www, /srv, /opt                    (webapp.broad_walk)
//   tier 3  /root, /home/*                          (webapp.broad_walk)
// Each root is walked depth-first up to webapp.max_depth. Excluded
// directories are skipped; outside tier 0 a directory holding a .git
// checkout is scanned but not descended (developer checkouts). The
// pending queue lives in the round state, so a segment that runs out
// of budget stops between directories and the next one carries on.

use crate::derive::{self, compose_volume_sources, is_home_root, is_system_path, COMPOSE_FILES};
use crate::host::{is_not_found, list_dir, now_ms, read_opt, Host};
use crate::{scan_webapp_file, ConfigLeak, Coverage};
use serde::{Deserialize, Serialize};
use std::collections::HashSet;

// ============================================================
// configuration
// ============================================================

pub const DEFAULT_SEGMENT_MAX_MS: u64 = 30_000;
pub const DEFAULT_SEGMENT_MAX_ENTRIES: u64 = 50_000;
pub const DEFAULT_MAX_DEPTH: u32 = 6;
pub const DEFAULT_MAX_DIR_ENTRIES: u32 = 10_000;

pub const STANDARD_ROOTS: &[&str] = &["/var/www", "/srv", "/opt"];

/// Directory names never descended into, anywhere.
pub const DEFAULT_EXCLUDE_NAMES: &[&str] = &[
    "node_modules", "vendor", "bower_components", "jspm_packages",
    ".git", ".hg", ".svn",
    ".cache", "cache", "dist", "build", "coverage", ".next", ".nuxt",
    "__pycache__", ".venv", "venv", ".tox", "site-packages",
    ".npm", ".yarn", ".pnpm-store", ".gradle", ".m2", ".cargo", ".rustup",
    ".local", ".mozilla", ".vscode-server", ".Trash", "snap",
    "log", "logs", "tmp",
];

/// Absolute paths never walked: data, log, cache and pseudo-fs trees.
pub const DEFAULT_EXCLUDE_PATHS: &[&str] = &[
    "/proc", "/sys", "/dev", "/run", "/tmp",
    "/var/log", "/var/cache", "/var/tmp", "/var/spool",
    "/var/lib/docker", "/var/lib/containerd", "/var/lib/kubelet",
    "/var/lib/mysql", "/var/lib/postgresql", "/var/lib/pgsql", "/var/lib/mongodb",
    "/var/lib/redis", "/var/lib/elasticsearch",
];

#[derive(Debug, Clone, Default)]
pub struct Excludes {
    names: Vec<String>,
    paths: Vec<String>,
}

impl Excludes {
    pub fn defaults() -> Self {
        let mut e = Excludes::default();
        for n in DEFAULT_EXCLUDE_NAMES {
            e.add(n);
        }
        for p in DEFAULT_EXCLUDE_PATHS {
            e.add(p);
        }
        e
    }

    /// add takes a bare name (matched against any directory name, "*"
    /// wildcards allowed) or an absolute path (that directory and
    /// everything below it).
    pub fn add(&mut self, s: &str) -> bool {
        let s = s.trim();
        if s.is_empty() {
            return false;
        }
        if s.starts_with('/') {
            match derive::clean_path(s) {
                Some(p) => {
                    if !self.paths.contains(&p) {
                        self.paths.push(p);
                    }
                    true
                }
                None => false,
            }
        } else if s.contains('/') {
            false
        } else {
            if !self.names.iter().any(|n| n == s) {
                self.names.push(s.to_string());
            }
            true
        }
    }

    pub fn name_excluded(&self, name: &str) -> bool {
        self.names.iter().any(|n| glob_match(n, name))
    }

    /// path_excluded checks the path prefixes and every component name.
    pub fn path_excluded(&self, path: &str) -> bool {
        if self.paths.iter().any(|p| path == p || (path.starts_with(p.as_str()) && path.as_bytes().get(p.len()) == Some(&b'/'))) {
            return true;
        }
        path.split('/').filter(|c| !c.is_empty()).any(|c| self.name_excluded(c))
    }

    /// excluded is the per-entry check used by the walk: the child's
    /// name plus the path prefixes.
    pub fn excluded(&self, path: &str, name: &str) -> bool {
        self.name_excluded(name)
            || self.paths.iter().any(|p| path == p || (path.starts_with(p.as_str()) && path.as_bytes().get(p.len()) == Some(&b'/')))
    }
}

/// glob_match supports "*" (any run of characters) only.
pub fn glob_match(pattern: &str, s: &str) -> bool {
    if !pattern.contains('*') {
        return pattern == s;
    }
    let parts: Vec<&str> = pattern.split('*').collect();
    let mut rest = s;
    for (i, part) in parts.iter().enumerate() {
        if i == 0 {
            match rest.strip_prefix(part) {
                Some(r) => rest = r,
                None => return false,
            }
        } else if i == parts.len() - 1 {
            return rest.ends_with(part);
        } else {
            match rest.find(part) {
                Some(j) => rest = &rest[j + part.len()..],
                None => return false,
            }
        }
    }
    true
}

/// AuditConfig is the resolved platypus_config (see plugin.yaml).
#[derive(Debug, Clone)]
pub struct AuditConfig {
    pub extra_roots: Vec<String>,
    pub excludes: Excludes,
    pub broad_walk: bool,
    pub max_depth: u32,
    pub max_dir_entries: u32,
    pub segment_max_ms: u64,
    pub segment_max_entries: u64,
    /// Problems with the supplied config (reported in coverage notes).
    pub notes: Vec<String>,
}

impl Default for AuditConfig {
    fn default() -> Self {
        AuditConfig {
            extra_roots: Vec::new(),
            excludes: Excludes::defaults(),
            broad_walk: true,
            max_depth: DEFAULT_MAX_DEPTH,
            max_dir_entries: DEFAULT_MAX_DIR_ENTRIES,
            segment_max_ms: DEFAULT_SEGMENT_MAX_MS,
            segment_max_entries: DEFAULT_SEGMENT_MAX_ENTRIES,
            notes: Vec::new(),
        }
    }
}

#[derive(Deserialize, Default)]
#[serde(default)]
struct RawConfig {
    webapp: RawWebapp,
    segment: RawSegment,
}

#[derive(Deserialize, Default)]
#[serde(default)]
struct RawWebapp {
    extra_roots: Vec<String>,
    exclude: Vec<String>,
    exclude_mode: String,
    broad_walk: Option<bool>,
    max_depth: Option<u32>,
    max_dir_entries: Option<u32>,
}

#[derive(Deserialize, Default)]
#[serde(default)]
struct RawSegment {
    max_ms: Option<u64>,
    max_entries: Option<u64>,
}

fn clamp<T: PartialOrd + Copy + std::fmt::Display>(v: T, lo: T, hi: T, key: &str, notes: &mut Vec<String>) -> T {
    if v < lo {
        notes.push(format!("config {key}={v} below minimum, using {lo}"));
        lo
    } else if v > hi {
        notes.push(format!("config {key}={v} above maximum, using {hi}"));
        hi
    } else {
        v
    }
}

/// parse_config resolves the operator's platypus_config. Missing keys
/// take their defaults; invalid values are clamped or dropped with a
/// note rather than failing the audit.
pub fn parse_config(raw: Option<&str>) -> AuditConfig {
    let mut cfg = AuditConfig::default();
    let raw = match raw.map(str::trim) {
        Some(r) if !r.is_empty() => r,
        _ => return cfg,
    };
    let rc: RawConfig = match serde_json::from_str(raw) {
        Ok(v) => v,
        Err(e) => {
            cfg.notes.push(format!("config ignored (invalid JSON: {e}); using defaults"));
            return cfg;
        }
    };
    let mut notes = Vec::new();
    match rc.webapp.exclude_mode.as_str() {
        "" | "append" => {}
        "replace" => cfg.excludes = Excludes::default(),
        other => notes.push(format!("config webapp.exclude_mode={other:?} unknown, using append")),
    }
    for e in &rc.webapp.exclude {
        if !cfg.excludes.add(e) {
            notes.push(format!("config webapp.exclude entry {e:?} ignored (want a name or an absolute path)"));
        }
    }
    for r in &rc.webapp.extra_roots {
        match derive::clean_path(r) {
            Some(p) if !cfg.extra_roots.contains(&p) => cfg.extra_roots.push(p),
            Some(_) => {}
            None => notes.push(format!("config webapp.extra_roots entry {r:?} ignored (want an absolute path)")),
        }
    }
    if let Some(b) = rc.webapp.broad_walk {
        cfg.broad_walk = b;
    }
    if let Some(d) = rc.webapp.max_depth {
        cfg.max_depth = clamp(d, 1, 32, "webapp.max_depth", &mut notes);
    }
    if let Some(d) = rc.webapp.max_dir_entries {
        cfg.max_dir_entries = clamp(d, 100, 1_000_000, "webapp.max_dir_entries", &mut notes);
    }
    if let Some(v) = rc.segment.max_ms {
        // Stay well inside the manifest's 120 s max_invocation_ms.
        cfg.segment_max_ms = clamp(v, 1_000, 90_000, "segment.max_ms", &mut notes);
    }
    if let Some(v) = rc.segment.max_entries {
        cfg.segment_max_entries = clamp(v, 1_000, 10_000_000, "segment.max_entries", &mut notes);
    }
    cfg.notes = notes;
    cfg
}

// ============================================================
// segment budget
// ============================================================

/// Budget bounds one segment: max_ms of wall time or max_entries
/// directory entries / evidence reads, whichever comes first. It is
/// checked between directories (and between processes), so a segment
/// can overshoot by at most one directory listing.
#[derive(Debug, Clone)]
pub struct Budget {
    max_ms: u64,
    max_entries: u64,
    start_ms: Option<u64>,
    clock_started: bool,
    pub entries: u64,
    checks: u32,
    exhausted: bool,
}

impl Budget {
    pub fn new(max_ms: u64, max_entries: u64) -> Self {
        Budget { max_ms, max_entries, start_ms: None, clock_started: false, entries: 0, checks: 0, exhausted: false }
    }

    #[cfg(test)]
    pub fn unlimited() -> Self {
        Budget::new(u64::MAX, u64::MAX)
    }

    pub fn from_config(cfg: &AuditConfig) -> Self {
        Budget::new(cfg.segment_max_ms, cfg.segment_max_entries)
    }

    pub fn start(&mut self, h: &mut dyn Host) {
        if !self.clock_started && self.max_ms != u64::MAX {
            self.start_ms = now_ms(h);
        }
        self.clock_started = true;
    }

    pub fn charge(&mut self, n: u64) {
        self.entries = self.entries.saturating_add(n);
    }

    /// exhausted reports whether the segment is over budget. The clock
    /// (a host read) is consulted on every 8th check.
    pub fn exhausted(&mut self, h: &mut dyn Host) -> bool {
        if self.exhausted {
            return true;
        }
        self.start(h);
        if self.entries >= self.max_entries {
            self.exhausted = true;
            return true;
        }
        self.checks += 1;
        if let Some(start) = self.start_ms {
            if self.checks % 8 == 0 {
                if let Some(now) = now_ms(h) {
                    if now.saturating_sub(start) >= self.max_ms {
                        self.exhausted = true;
                    }
                }
            }
        }
        self.exhausted
    }
}

// ============================================================
// walk state
// ============================================================

/// Cap on pending directories kept in the queue (and in host_kv).
pub const MAX_PENDING_DIRS: usize = 20_000;
/// Candidate config files above this size are skipped unread.
const WEBAPP_MAX_FILE_BYTES: i64 = 1024 * 1024;

#[derive(Serialize, Deserialize, Clone, Debug, PartialEq)]
pub struct Root {
    pub path: String,
    pub tier: u8,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub source: String,
}

#[derive(Serialize, Deserialize, Default, Clone, Debug)]
#[serde(default)]
pub struct WebState {
    pub roots: Vec<Root>,
    /// Index of the root being walked (or the next one).
    pub next_root: usize,
    pub in_root: bool,
    pub root_ok: bool,
    /// Pending directories of the current root: (path, depth).
    pub stack: Vec<(String, u32)>,
    pub cov: Coverage,
    /// Something was cut short: per-directory limit, queue cap,
    /// derived-dir cap or the one-shot budget.
    pub cut: bool,
    pub derived_missing: u32,
}

pub fn tier_name(t: u8) -> &'static str {
    match t {
        0 => "derived",
        1 => "configured",
        2 => "standard",
        _ => "home",
    }
}

/// build_roots lays out the round's queue in priority order, dropping
/// duplicates.
pub fn build_roots(derived: &[derive::Derived], cfg: &AuditConfig, homes: &[String]) -> Vec<Root> {
    let mut roots: Vec<Root> = Vec::new();
    let push = |path: &str, tier: u8, source: &str, roots: &mut Vec<Root>| {
        if !roots.iter().any(|r| r.path == path) {
            roots.push(Root { path: path.to_string(), tier, source: source.to_string() });
        }
    };
    for d in derived {
        push(&d.path, 0, d.source, &mut roots);
    }
    for r in &cfg.extra_roots {
        push(r, 1, "", &mut roots);
    }
    if cfg.broad_walk {
        for r in STANDARD_ROOTS {
            push(r, 2, "", &mut roots);
        }
        for h in homes {
            push(h, 3, "", &mut roots);
        }
    }
    roots
}

/// home_roots lists /root and /home/<user>.
pub fn home_roots(h: &mut dyn Host, budget: &mut Budget) -> Vec<String> {
    let mut out = vec!["/root".to_string()];
    if let Ok((homes, _)) = list_dir(h, "/home", 10_000) {
        budget.charge(homes.len() as u64);
        for e in homes.into_iter().filter(|e| e.is_dir) {
            out.push(format!("/home/{}", e.name));
        }
    }
    out
}

/// init_web derives app directories and lays out the round's queue.
pub fn init_web(h: &mut dyn Host, cfg: &AuditConfig, budget: &mut Budget) -> WebState {
    let rep = derive::gather(h, &cfg.excludes, budget);
    let homes = if cfg.broad_walk { home_roots(h, budget) } else { Vec::new() };
    let mut ws = WebState { roots: build_roots(&rep.dirs, cfg, &homes), ..Default::default() };
    ws.cov.derived_dirs_found = rep.dirs.len() as u32 + rep.overflow;
    ws.cov.dirs_excluded += rep.excluded;
    ws.derived_missing = rep.missing;
    if rep.overflow > 0 {
        ws.cut = true;
        ws.cov.note(format!("{} derived app dirs over the cap of {} were not walked", rep.overflow, derive::MAX_DERIVED));
    }
    for n in rep.notes {
        ws.cov.note(n);
    }
    if !cfg.broad_walk {
        ws.cov.note("broad walk disabled: only derived and configured roots".to_string());
    }
    ws.cov.roots_total = ws.roots.len() as u32;
    ws
}

pub enum Step {
    Done,
    /// Out of budget in a segmented round: call again next segment.
    Yield,
}

/// web_step advances the walk until the queue is done or the budget is
/// spent. In a segmented round it yields; in a one-shot audit it stops
/// and records the rest as not covered.
pub fn web_step(
    h: &mut dyn Host,
    ws: &mut WebState,
    cfg: &AuditConfig,
    budget: &mut Budget,
    segmented: bool,
    out: &mut Vec<ConfigLeak>,
) -> Step {
    // Every root is walked as its own unit; subdirectories that are
    // also roots are left to their own turn.
    let mut root_set: HashSet<String> = ws.roots.iter().map(|r| r.path.clone()).collect();
    // At least one directory per call, so every segment makes progress.
    let mut walked = 0u32;
    loop {
        if ws.in_root && ws.stack.is_empty() {
            finish_root(ws);
        }
        if !ws.in_root {
            if ws.next_root >= ws.roots.len() {
                return Step::Done;
            }
            let root = ws.roots[ws.next_root].clone();
            if cfg.excludes.path_excluded(&root.path) {
                ws.cov.dirs_excluded += 1;
                ws.next_root += 1;
                ws.cov.roots_scanned += 1;
                continue;
            }
            ws.in_root = true;
            ws.root_ok = false;
            ws.stack.push((root.path.clone(), 0));
        }
        if walked > 0 && budget.exhausted(h) {
            if segmented {
                return Step::Yield;
            }
            let pending = ws.stack.len() + ws.roots.len().saturating_sub(ws.next_root + 1);
            ws.cut = true;
            ws.cov.note(format!(
                "one-shot budget spent ({} entries): {} roots and {} pending dirs not walked; run it as a resumable job for full coverage",
                budget.entries,
                ws.roots.len().saturating_sub(ws.next_root),
                pending
            ));
            return Step::Done;
        }
        let (dir, depth) = ws.stack.pop().expect("stack not empty");
        let tier = ws.roots[ws.next_root].tier;
        walk_dir(h, ws, cfg, budget, &dir, depth, tier, &mut root_set, out);
        walked += 1;
    }
}

fn finish_root(ws: &mut WebState) {
    // Every finished root counts as done, including one that does not
    // exist; an unreadable one is counted in dirs_unreadable.
    ws.cov.roots_scanned += 1;
    if ws.root_ok && ws.roots[ws.next_root].tier == 0 {
        ws.cov.derived_dirs_scanned += 1;
    }
    ws.in_root = false;
    ws.next_root += 1;
}

#[allow(clippy::too_many_arguments)]
fn walk_dir(
    h: &mut dyn Host,
    ws: &mut WebState,
    cfg: &AuditConfig,
    budget: &mut Budget,
    dir: &str,
    depth: u32,
    tier: u8,
    root_set: &mut HashSet<String>,
    out: &mut Vec<ConfigLeak>,
) {
    let (entries, truncated) = match list_dir(h, dir, cfg.max_dir_entries as usize) {
        Ok(v) => v,
        Err(e) => {
            budget.charge(1);
            if depth == 0 {
                if is_not_found(&e) {
                    if tier == 0 {
                        ws.derived_missing += 1;
                    }
                } else {
                    ws.cov.dirs_unreadable += 1;
                    if tier == 0 {
                        ws.cov.derived_dirs_unreadable += 1;
                        ws.cut = true;
                        ws.cov.note(format!("derived app dir {dir} not readable: {e}"));
                    }
                }
            } else if !is_not_found(&e) {
                ws.cov.dirs_unreadable += 1;
            }
            return;
        }
    };
    if depth == 0 {
        ws.root_ok = true;
    }
    budget.charge(entries.len() as u64);
    ws.cov.entries_seen += entries.len() as u64;
    ws.cov.dirs_scanned += 1;
    if truncated {
        ws.cov.dirs_truncated += 1;
        ws.cut = true;
        ws.cov.note(format!(
            "directories over {} entries were listed only in part (webapp.max_dir_entries)",
            cfg.max_dir_entries
        ));
    }
    let git_stop = tier != 0 && entries.iter().any(|e| e.is_dir && e.name == ".git");
    if git_stop {
        ws.cov.dirs_git_stopped += 1;
    }
    let mut subdirs: Vec<String> = Vec::new();
    let mut queue_full = false;
    for e in entries {
        let path = if dir == "/" { format!("/{}", e.name) } else { format!("{dir}/{}", e.name) };
        if e.is_dir {
            if cfg.excludes.excluded(&path, &e.name) {
                ws.cov.dirs_excluded += 1;
                continue;
            }
            if root_set.contains(&path) || git_stop {
                continue;
            }
            if depth + 1 > cfg.max_depth {
                ws.cov.dirs_depth_limited += 1;
                continue;
            }
            if ws.stack.len() + subdirs.len() >= MAX_PENDING_DIRS {
                queue_full = true;
                continue;
            }
            subdirs.push(path);
            continue;
        }
        if COMPOSE_FILES.contains(&e.name.as_str()) {
            add_compose_roots(h, ws, cfg, &path, dir, root_set);
        }
        if !crate::is_webapp_config_file(&e.name) {
            continue;
        }
        if h.stat(&path).is_ok_and(|st| st.size > WEBAPP_MAX_FILE_BYTES) {
            continue;
        }
        let raw = match read_opt(h, &path) {
            Some(v) => v,
            None => continue,
        };
        budget.charge(1);
        if raw.len() as i64 > WEBAPP_MAX_FILE_BYTES {
            continue;
        }
        ws.cov.files_scanned += 1;
        out.extend(scan_webapp_file(&path, &raw, e.mode));
    }
    if queue_full {
        ws.cut = true;
        ws.cov.dirs_truncated += 1;
        ws.cov.note(format!("pending directory queue reached its cap of {MAX_PENDING_DIRS}; some subdirectories were not walked"));
    }
    // Pop in name order.
    for p in subdirs.into_iter().rev() {
        ws.stack.push((p, depth + 1));
    }
}

/// add_compose_roots queues the bind-mount sources of a compose file as
/// derived roots, right after the current one.
fn add_compose_roots(
    h: &mut dyn Host,
    ws: &mut WebState,
    cfg: &AuditConfig,
    path: &str,
    dir: &str,
    root_set: &mut HashSet<String>,
) {
    let body = match h.read(path) {
        Ok(b) if b.len() <= 256 * 1024 => b,
        _ => return,
    };
    let current = ws.roots[ws.next_root].path.clone();
    let derived_now = ws.roots.iter().filter(|r| r.tier == 0).count();
    let mut insert_at = ws.next_root + 1;
    for p in compose_volume_sources(&body, dir) {
        if is_system_path(&p) || is_home_root(&p) || root_set.contains(&p) {
            continue;
        }
        // Already covered by the root being walked.
        if p.starts_with(&format!("{current}/")) {
            continue;
        }
        if cfg.excludes.path_excluded(&p) {
            ws.cov.dirs_excluded += 1;
            continue;
        }
        ws.cov.derived_dirs_found += 1;
        if derived_now + (insert_at - ws.next_root - 1) >= derive::MAX_DERIVED {
            ws.cut = true;
            ws.cov.note(format!("derived app dir cap of {} reached", derive::MAX_DERIVED));
            continue;
        }
        root_set.insert(p.clone());
        ws.roots.insert(insert_at, Root { path: p, tier: 0, source: "compose".to_string() });
        insert_at += 1;
        ws.cov.roots_total += 1;
    }
}

// ============================================================
// tests
// ============================================================

#[cfg(test)]
mod tests {
    use super::*;
    use crate::host::fake::FakeHost;

    #[test]
    fn excludes_match_names_paths_and_globs() {
        let mut e = Excludes::defaults();
        assert!(e.excluded("/srv/app/node_modules", "node_modules"));
        assert!(e.excluded("/var/log", "log"));
        assert!(e.excluded("/var/lib/docker/overlay2", "overlay2"));
        assert!(!e.excluded("/var/lib/dockerx", "dockerx"));
        assert!(!e.excluded("/srv/app/config", "config"));
        assert!(e.path_excluded("/home/u/proj/node_modules/pkg"));
        assert!(!e.path_excluded("/srv/app"));
        assert!(e.add("*.bak"));
        assert!(e.excluded("/srv/old.bak", "old.bak"));
        assert!(e.add("/srv/big/"));
        assert!(e.excluded("/srv/big", "big"));
        assert!(e.excluded("/srv/big/x", "x"));
        assert!(!e.add("rel/path"));
        assert!(glob_match("a*c*e", "abcde"));
        assert!(!glob_match("a*c", "abd"));
    }

    #[test]
    fn config_append_replace_and_clamp() {
        let c = parse_config(None);
        assert!(c.broad_walk);
        assert_eq!(c.segment_max_ms, 30_000);
        assert_eq!(c.segment_max_entries, 50_000);
        assert!(c.excludes.name_excluded("node_modules"));

        let c = parse_config(Some(r#"{"webapp":{"exclude":["fixtures","/srv/data"],"extra_roots":["/data/apps","nope"],"broad_walk":false,"max_depth":99},"segment":{"max_ms":500,"max_entries":20000}}"#));
        assert!(c.excludes.name_excluded("node_modules"));
        assert!(c.excludes.name_excluded("fixtures"));
        assert!(c.excludes.path_excluded("/srv/data/x"));
        assert_eq!(c.extra_roots, vec!["/data/apps"]);
        assert!(!c.broad_walk);
        assert_eq!(c.max_depth, 32);
        assert_eq!(c.segment_max_ms, 1_000);
        assert_eq!(c.segment_max_entries, 20_000);
        assert_eq!(c.notes.len(), 3, "{:?}", c.notes);

        let c = parse_config(Some(r#"{"webapp":{"exclude_mode":"replace","exclude":["tmp"]}}"#));
        assert!(!c.excludes.name_excluded("node_modules"));
        assert!(c.excludes.name_excluded("tmp"));

        let c = parse_config(Some("{not json"));
        assert_eq!(c.notes.len(), 1);
        assert!(c.excludes.name_excluded("node_modules"));
    }

    #[test]
    fn roots_in_priority_order() {
        let cfg = parse_config(Some(r#"{"webapp":{"extra_roots":["/data/apps","/srv"]}}"#));
        let derived = vec![
            derive::Derived { path: "/srv/api".into(), source: "systemd" },
            derive::Derived { path: "/opt/app".into(), source: "process" },
        ];
        let homes = vec!["/root".to_string(), "/home/a".to_string()];
        let roots = build_roots(&derived, &cfg, &homes);
        let got: Vec<(&str, u8)> = roots.iter().map(|r| (r.path.as_str(), r.tier)).collect();
        assert_eq!(
            got,
            vec![
                ("/srv/api", 0),
                ("/opt/app", 0),
                ("/data/apps", 1),
                ("/srv", 1),
                ("/var/www", 2),
                ("/opt", 2),
                ("/root", 3),
                ("/home/a", 3),
            ]
        );
        let cfg = parse_config(Some(r#"{"webapp":{"broad_walk":false}}"#));
        assert_eq!(build_roots(&derived, &cfg, &homes).len(), 2);
    }

    fn tree() -> FakeHost {
        let mut h = FakeHost::new();
        h.add_file("/srv/api/.env", "DB_PASSWORD=x\n");
        h.add_file("/srv/other/app/settings.py", "x=1\n");
        h.add_file("/srv/other/node_modules/pkg/.env", "nope\n");
        h.add_file("/home/dev/proj/.git/HEAD", "ref\n");
        h.add_file("/home/dev/proj/.env", "A=1\n");
        h.add_file("/home/dev/proj/sub/.env", "deep\n");
        h.add_file("/var/www/html/wp-config.php", "<?php\n");
        h
    }

    fn walk_all(h: &mut FakeHost, ws: &mut WebState, cfg: &AuditConfig, budget_entries: u64) -> (u32, Vec<ConfigLeak>) {
        let mut segments = 0;
        let mut leaks = Vec::new();
        loop {
            segments += 1;
            let mut b = Budget::new(u64::MAX, budget_entries);
            match web_step(h, ws, cfg, &mut b, true, &mut leaks) {
                Step::Done => return (segments, leaks),
                Step::Yield => assert!(segments < 1000),
            }
        }
    }

    #[test]
    fn walk_order_excludes_and_git_stop() {
        FakeHost::in_both_orders(|| {
            let mut h = tree();
            let cfg = AuditConfig::default();
            let derived = vec![derive::Derived { path: "/srv/api".into(), source: "systemd" }];
            let mut ws = WebState {
                roots: build_roots(&derived, &cfg, &["/home/dev".to_string()]),
                ..Default::default()
            };
            ws.cov.roots_total = ws.roots.len() as u32;
            let (_, _) = walk_all(&mut h, &mut ws, &cfg, u64::MAX);
            // Derived root first; /srv later skips /srv/api; node_modules
            // excluded; proj has .git so sub/ is not descended.
            let listed: Vec<&str> = h.list_calls.iter().map(|s| s.as_str()).collect();
            assert_eq!(listed[0], "/srv/api");
            assert!(!listed.contains(&"/srv/other/node_modules"));
            assert!(listed.contains(&"/home/dev/proj"));
            assert!(!listed.contains(&"/home/dev/proj/sub"));
            assert_eq!(listed.iter().filter(|p| **p == "/srv/api").count(), 1);
            assert_eq!(ws.cov.files_scanned, 4); // api/.env, settings.py, wp-config.php, proj/.env
            assert_eq!(ws.cov.dirs_git_stopped, 1);
            assert!(ws.cov.dirs_excluded >= 2); // node_modules + .git
            assert_eq!(ws.cov.derived_dirs_scanned, 1);
            assert_eq!(ws.cov.roots_scanned, ws.cov.roots_total);
            assert!(!ws.cut);
        });
    }

    #[test]
    fn budget_cuts_segments_and_resume_covers_everything() {
        FakeHost::in_both_orders(|| {
            let cfg = AuditConfig::default();
            let roots = build_roots(&[], &cfg, &["/home/dev".to_string()]);

            let mut h1 = tree();
            let mut ws1 = WebState { roots: roots.clone(), ..Default::default() };
            let (one, _) = walk_all(&mut h1, &mut ws1, &cfg, u64::MAX);
            assert_eq!(one, 1);

            // A tiny entry budget forces many segments, with the state
            // round-tripped through JSON between them, as host_kv does.
            let mut h2 = tree();
            let mut ws2 = WebState { roots, ..Default::default() };
            let mut segments = 0;
            let mut leaks = Vec::new();
            loop {
                segments += 1;
                let mut b = Budget::new(u64::MAX, 2);
                let step = web_step(&mut h2, &mut ws2, &cfg, &mut b, true, &mut leaks);
                ws2 = serde_json::from_str(&serde_json::to_string(&ws2).unwrap()).unwrap();
                if let Step::Done = step {
                    break;
                }
            }
            assert!(segments > 3, "segments={segments}");
            assert_eq!(ws2.cov.files_scanned, ws1.cov.files_scanned);
            assert_eq!(ws2.cov.dirs_scanned, ws1.cov.dirs_scanned);
            let mut a = h1.list_calls.clone();
            let mut b = h2.list_calls.clone();
            a.sort();
            b.sort();
            assert_eq!(a, b, "every directory listed exactly once across segments");
        });
    }

    #[test]
    fn time_budget_cuts_segment() {
        FakeHost::in_both_orders(|| {
            let mut h = tree();
            h.tick_ms = 1_000;
            let cfg = AuditConfig::default();
            let mut ws = WebState { roots: build_roots(&[], &cfg, &["/home/dev".to_string()]), ..Default::default() };
            let mut b = Budget::new(5_000, u64::MAX);
            let mut leaks = Vec::new();
            assert!(matches!(web_step(&mut h, &mut ws, &cfg, &mut b, true, &mut leaks), Step::Yield));
            // Without a clock the entry budget alone applies.
            let mut h = tree();
            h.no_clock = true;
            h.tick_ms = 1_000;
            let mut ws = WebState { roots: build_roots(&[], &cfg, &["/home/dev".to_string()]), ..Default::default() };
            let mut b = Budget::new(5_000, u64::MAX);
            assert!(matches!(web_step(&mut h, &mut ws, &cfg, &mut b, true, &mut leaks), Step::Done));
        });
    }

    #[test]
    fn one_shot_budget_marks_cut() {
        FakeHost::in_both_orders(|| {
            let mut h = tree();
            let cfg = AuditConfig::default();
            let mut ws = WebState { roots: build_roots(&[], &cfg, &["/home/dev".to_string()]), ..Default::default() };
            let mut b = Budget::new(u64::MAX, 2);
            let mut leaks = Vec::new();
            assert!(matches!(web_step(&mut h, &mut ws, &cfg, &mut b, false, &mut leaks), Step::Done));
            assert!(ws.cut);
            assert!(ws.cov.notes.iter().any(|n| n.contains("one-shot budget")));
        });
    }

    #[test]
    fn per_dir_limit_and_unreadable_derived() {
        FakeHost::in_both_orders(|| {
            let mut h = FakeHost::new();
            for i in 0..150 {
                h.add_file(&format!("/srv/big/f{i:03}"), "");
            }
            h.add_dir("/data/app");
            h.denied.insert("/data".into());
            let mut cfg = AuditConfig::default();
            cfg.max_dir_entries = 100;
            cfg.broad_walk = false;
            cfg.extra_roots = vec!["/srv/big".into()];
            let derived = vec![derive::Derived { path: "/data/app".into(), source: "docker" }];
            let mut ws = WebState { roots: build_roots(&derived, &cfg, &[]), ..Default::default() };
            walk_all(&mut h, &mut ws, &cfg, u64::MAX);
            assert_eq!(ws.cov.dirs_truncated, 1);
            assert_eq!(ws.cov.derived_dirs_unreadable, 1);
            assert_eq!(ws.cov.derived_dirs_scanned, 0);
            assert!(ws.cut);
        });
    }

    #[test]
    fn compose_file_adds_derived_roots() {
        FakeHost::in_both_orders(|| {
            let mut h = FakeHost::new();
            h.add_file("/srv/stack/docker-compose.yml", "services:\n  a:\n    volumes:\n      - /opt/shared:/s\n      - ./web:/w\n");
            h.add_file("/opt/shared/.env", "K=v\n");
            h.add_dir("/srv/stack/web");
            let mut cfg = AuditConfig::default();
            cfg.broad_walk = false;
            cfg.extra_roots = vec!["/srv/stack".into()];
            let mut ws = WebState { roots: build_roots(&[], &cfg, &[]), ..Default::default() };
            walk_all(&mut h, &mut ws, &cfg, u64::MAX);
            let paths: Vec<&str> = ws.roots.iter().map(|r| r.path.as_str()).collect();
            assert_eq!(paths, vec!["/srv/stack", "/opt/shared"]);
            assert_eq!(ws.cov.derived_dirs_found, 1);
            assert_eq!(ws.cov.files_scanned, 1);
        });
    }
}
