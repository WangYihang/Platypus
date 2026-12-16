// Evidence-driven application directories (#405). Instead of finding
// apps by walking everything, derive where they live from what serves
// or runs them: web server roots, service units, running processes,
// container bind mounts and cron jobs. The walk scans these first, so
// a deployed app is never lost to budget exhaustion.
//
// The parsers are pure functions over file text; gather() does the
// host I/O. Every candidate goes through the same filter: system
// paths, home roots and excluded paths are dropped, a file becomes
// its directory (a trailing bin/ or sbin/ is stripped), nested
// candidates collapse into their outermost directory.

use crate::host::{is_denied, is_not_found, list_dir, read_quiet, Host};
use crate::walk::{Budget, Excludes};
use std::collections::{BTreeMap, HashSet};

/// Cap on derived directories per round; more are reported, not walked.
pub const MAX_DERIVED: usize = 256;
/// Cap on evidence files read per source directory (sites-enabled, cron.d, ...).
const MAX_SOURCE_FILES: usize = 200;
/// Cap on processes inspected for evidence.
pub const MAX_DERIVE_PIDS: usize = 8192;
/// Cap on docker containers inspected.
const MAX_CONTAINERS: usize = 500;
/// Evidence files above this size are skipped.
const MAX_EVIDENCE_BYTES: i64 = 1024 * 1024;

#[derive(Debug, Clone, PartialEq)]
pub struct Derived {
    pub path: String,
    pub source: &'static str,
}

#[derive(Debug, Default)]
pub struct DeriveReport {
    pub dirs: Vec<Derived>,
    /// Candidates dropped because the cap was reached.
    pub overflow: u32,
    /// Candidates that no longer exist.
    pub missing: u32,
    /// Candidates dropped by exclude rules.
    pub excluded: u32,
    pub notes: Vec<String>,
}

// ============================================================
// path helpers
// ============================================================

/// clean_path lexically normalises an absolute path: collapses "//",
/// drops "." and resolves "..". None for relative paths, paths with
/// shell variables or globs, and for "/".
pub fn clean_path(p: &str) -> Option<String> {
    let p = p.trim();
    if !p.starts_with('/') {
        return None;
    }
    if p.contains(['$', '*', '?', '{', '`', '\0']) {
        return None;
    }
    let mut parts: Vec<&str> = Vec::new();
    for c in p.split('/') {
        match c {
            "" | "." => {}
            ".." => {
                parts.pop();
            }
            c => parts.push(c),
        }
    }
    if parts.is_empty() {
        return None;
    }
    Some(format!("/{}", parts.join("/")))
}

/// join_clean resolves rel against base (a directory).
pub fn join_clean(base: &str, rel: &str) -> Option<String> {
    if rel.starts_with('/') {
        return clean_path(rel);
    }
    clean_path(&format!("{base}/{rel}"))
}

fn under(p: &str, prefix: &str) -> bool {
    p == prefix || (p.starts_with(prefix) && p.as_bytes().get(prefix.len()) == Some(&b'/'))
}

// Temp, log and cache trees (/tmp, /var/log, ...) are not listed: they
// are default excludes, so an operator who replaces the excludes
// decides about them.
const SYSTEM_PREFIXES: &[&str] = &[
    "/bin", "/sbin", "/lib", "/lib32", "/lib64", "/libx32", "/etc", "/proc", "/sys", "/dev",
    "/run", "/boot", "/snap", "/nix", "/media", "/mnt", "/lost+found", "/var/lib", "/var/run",
    "/var/lock", "/var/empty", "/var/mail", "/var/backups",
];

// /usr/local/<name> is an application directory unless <name> is one of
// the standard hierarchy or a well-known toolchain.
const USR_LOCAL_SYSTEM: &[&str] = &[
    "bin", "sbin", "lib", "lib32", "lib64", "libexec", "include", "share", "etc", "man", "src",
    "games", "go", "cuda", "node", "nvm", "cargo", "rustup", "aws-cli",
];

/// is_system_path: OS, package-manager, runtime and data trees that
/// are never an application's own directory.
pub fn is_system_path(p: &str) -> bool {
    if p == "/" || p == "/usr" || p == "/var" || p == "/usr/local" {
        return true;
    }
    if SYSTEM_PREFIXES.iter().any(|s| under(p, s)) {
        return true;
    }
    if let Some(rest) = p.strip_prefix("/usr/local/") {
        let first = rest.split('/').next().unwrap_or("");
        return USR_LOCAL_SYSTEM.contains(&first);
    }
    under(p, "/usr")
}

/// is_home_root: "/root", "/home", "/home/<user>". These are walked in
/// the home tier anyway; deriving them would only move a whole home
/// directory to the front of the queue.
pub fn is_home_root(p: &str) -> bool {
    if p == "/root" || p == "/home" {
        return true;
    }
    match p.strip_prefix("/home/") {
        Some(rest) => !rest.contains('/'),
        None => false,
    }
}

/// strip_bin turns ".../app/bin" or ".../app/sbin" into ".../app".
pub fn strip_bin(dir: &str) -> String {
    for suffix in ["/bin", "/sbin"] {
        if let Some(parent) = dir.strip_suffix(suffix) {
            if !parent.is_empty() {
                return parent.to_string();
            }
        }
    }
    dir.to_string()
}

pub fn parent_dir(p: &str) -> Option<String> {
    let i = p.rfind('/')?;
    if i == 0 {
        return None;
    }
    Some(p[..i].to_string())
}

/// abs_paths_in_command pulls absolute paths out of a shell-ish command
/// line: tokens are split on whitespace, shell operators, quotes and
/// "=" (so --chdir=/srv/app and KEY=/path count).
pub fn abs_paths_in_command(cmd: &str) -> Vec<String> {
    let mut out = Vec::new();
    for tok in cmd.split(|c: char| {
        c.is_whitespace() || matches!(c, ';' | '|' | '&' | '<' | '>' | '(' | ')' | '\'' | '"' | '=' | ',')
    }) {
        let tok = tok.trim_end_matches(':');
        if !tok.starts_with('/') {
            continue;
        }
        if let Some(p) = clean_path(tok) {
            if !out.contains(&p) {
                out.push(p);
            }
        }
    }
    out
}

// ============================================================
// parsers (pure)
// ============================================================

fn strip_quotes(s: &str) -> &str {
    let s = s.trim();
    for q in ['"', '\''] {
        if s.len() >= 2 && s.starts_with(q) && s.ends_with(q) {
            return &s[1..s.len() - 1];
        }
    }
    s
}

/// nginx_paths returns the targets of `root` and `alias` directives.
/// Paths containing variables are skipped.
pub fn nginx_paths(text: &str) -> Vec<String> {
    // Tokenise: comments stripped, quotes respected, ; { } as tokens.
    let mut tokens: Vec<String> = Vec::new();
    for line in text.lines() {
        let mut cur = String::new();
        let mut quote: Option<char> = None;
        for c in line.chars() {
            match quote {
                Some(q) => {
                    if c == q {
                        quote = None;
                    } else {
                        cur.push(c);
                    }
                }
                None => match c {
                    '#' => break,
                    '"' | '\'' => quote = Some(c),
                    ';' | '{' | '}' => {
                        if !cur.is_empty() {
                            tokens.push(std::mem::take(&mut cur));
                        }
                        tokens.push(c.to_string());
                    }
                    c if c.is_whitespace() => {
                        if !cur.is_empty() {
                            tokens.push(std::mem::take(&mut cur));
                        }
                    }
                    c => cur.push(c),
                },
            }
        }
        if !cur.is_empty() {
            tokens.push(cur);
        }
    }
    let mut out = Vec::new();
    let mut stmt_start = true;
    let mut i = 0;
    while i < tokens.len() {
        let t = tokens[i].as_str();
        if t == ";" || t == "{" || t == "}" {
            stmt_start = true;
            i += 1;
            continue;
        }
        if stmt_start && (t == "root" || t == "alias") {
            if let Some(v) = tokens.get(i + 1) {
                if let Some(p) = clean_path(v) {
                    if !out.contains(&p) {
                        out.push(p);
                    }
                }
            }
        }
        stmt_start = false;
        i += 1;
    }
    out
}

/// apache_paths returns DocumentRoot targets.
pub fn apache_paths(text: &str) -> Vec<String> {
    let mut out = Vec::new();
    for line in text.lines() {
        let t = line.trim();
        if t.starts_with('#') {
            continue;
        }
        let mut it = t.splitn(2, char::is_whitespace);
        let key = it.next().unwrap_or("");
        if !key.eq_ignore_ascii_case("DocumentRoot") {
            continue;
        }
        let val = strip_quotes(it.next().unwrap_or(""));
        if let Some(p) = clean_path(val) {
            if !out.contains(&p) {
                out.push(p);
            }
        }
    }
    out
}

/// systemd_paths returns WorkingDirectory= targets and the absolute
/// paths of ExecStart= command lines (executable first).
pub fn systemd_paths(text: &str) -> Vec<String> {
    let mut out = Vec::new();
    let push = |p: String, out: &mut Vec<String>| {
        if !out.contains(&p) {
            out.push(p);
        }
    };
    for line in text.lines() {
        let t = line.trim();
        if t.starts_with('#') || t.starts_with(';') {
            continue;
        }
        let (key, val) = match t.split_once('=') {
            Some((k, v)) => (k.trim(), v.trim()),
            None => continue,
        };
        match key {
            "WorkingDirectory" => {
                let v = strip_quotes(val.trim_start_matches('-'));
                if let Some(p) = clean_path(v) {
                    push(p, &mut out);
                }
            }
            "ExecStart" => {
                // Prefixes: @ - : + ! (and !!) modify how the command runs.
                let v = val.trim_start_matches(['@', '-', ':', '+', '!']);
                for p in abs_paths_in_command(v) {
                    push(p, &mut out);
                }
            }
            _ => {}
        }
    }
    out
}

/// cron_paths returns absolute paths referenced by crontab entries
/// (system crontabs with a user field and user crontabs alike: the
/// schedule and user fields never start with "/").
pub fn cron_paths(text: &str) -> Vec<String> {
    let mut out = Vec::new();
    for line in text.lines() {
        let t = line.trim();
        if t.is_empty() || t.starts_with('#') {
            continue;
        }
        // Environment assignment: NAME=value before any whitespace.
        let first = t.split_whitespace().next().unwrap_or("");
        if first.contains('=') && !first.starts_with('/') {
            continue;
        }
        for p in abs_paths_in_command(t) {
            if !out.contains(&p) {
                out.push(p);
            }
        }
    }
    out
}

/// docker_hostconfig_paths returns bind-mount sources from a container's
/// hostconfig.json ("Binds": ["/src:/dst:ro"], "Mounts": [{Type, Source}]).
pub fn docker_hostconfig_paths(json: &str) -> Vec<String> {
    let v: serde_json::Value = match serde_json::from_str(json) {
        Ok(v) => v,
        Err(_) => return Vec::new(),
    };
    let mut out = Vec::new();
    if let Some(binds) = v.get("Binds").and_then(|b| b.as_array()) {
        for b in binds.iter().filter_map(|b| b.as_str()) {
            let src = b.split(':').next().unwrap_or("");
            if let Some(p) = clean_path(src) {
                if !out.contains(&p) {
                    out.push(p);
                }
            }
        }
    }
    if let Some(mounts) = v.get("Mounts").and_then(|m| m.as_array()) {
        for m in mounts {
            if m.get("Type").and_then(|t| t.as_str()) != Some("bind") {
                continue;
            }
            if let Some(p) = m.get("Source").and_then(|s| s.as_str()).and_then(clean_path) {
                if !out.contains(&p) {
                    out.push(p);
                }
            }
        }
    }
    out
}

/// docker_config_v2_paths returns bind-mount sources from a container's
/// config.v2.json ("MountPoints": {dst: {"Source", "Type"}}).
pub fn docker_config_v2_paths(json: &str) -> Vec<String> {
    let v: serde_json::Value = match serde_json::from_str(json) {
        Ok(v) => v,
        Err(_) => return Vec::new(),
    };
    let mut out = Vec::new();
    if let Some(mps) = v.get("MountPoints").and_then(|m| m.as_object()) {
        for mp in mps.values() {
            let ty = mp.get("Type").and_then(|t| t.as_str()).unwrap_or("");
            let named = mp.get("Name").and_then(|t| t.as_str()).unwrap_or("");
            if ty != "bind" && !(ty.is_empty() && named.is_empty()) {
                continue;
            }
            if let Some(p) = mp.get("Source").and_then(|s| s.as_str()).and_then(clean_path) {
                if !out.contains(&p) {
                    out.push(p);
                }
            }
        }
    }
    out
}

pub const COMPOSE_FILES: &[&str] = &[
    "docker-compose.yml",
    "docker-compose.yaml",
    "compose.yml",
    "compose.yaml",
];

/// compose_volume_sources returns host paths of bind mounts in a
/// docker-compose file, resolved against its directory. Short syntax
/// ("- ./app:/srv/app:ro", "- /data:/data") and long syntax
/// ("source: ./app") are recognised; named volumes and ports are not
/// paths and are ignored.
pub fn compose_volume_sources(text: &str, compose_dir: &str) -> Vec<String> {
    let mut out = Vec::new();
    for line in text.lines() {
        let t = line.trim();
        if t.starts_with('#') {
            continue;
        }
        let raw = if let Some(item) = t.strip_prefix("- ") {
            let item = strip_quotes(item);
            match item.split_once(':') {
                Some((host, _)) => host,
                None => continue,
            }
        } else if let Some(v) = t.strip_prefix("source:") {
            strip_quotes(v)
        } else {
            continue;
        };
        let raw = raw.trim();
        if !(raw.starts_with('/') || raw.starts_with("./") || raw.starts_with("../") || raw == ".") {
            continue;
        }
        if let Some(p) = join_clean(compose_dir, raw) {
            if !out.contains(&p) {
                out.push(p);
            }
        }
    }
    out
}

const SCRIPT_EXTS: &[&str] = &[
    ".js", ".mjs", ".cjs", ".ts", ".py", ".rb", ".php", ".jar", ".war", ".pl", ".ru",
];

/// CmdlineEvidence is what one process's argv says about where its app
/// lives.
#[derive(Debug, Default, PartialEq)]
pub struct CmdlineEvidence {
    /// argv[0] when absolute: the fallback for /proc/<pid>/exe.
    pub argv0: Option<String>,
    /// Absolute path-valued arguments (argv[1..]).
    pub abs: Vec<String>,
    /// Relative paths that need the cwd: script arguments (app.py,
    /// ./server.js) and a relative argv[0] with a directory (./bin/app).
    pub relative_scripts: Vec<String>,
}

/// parse_cmdline reads a NUL-separated /proc/<pid>/cmdline.
pub fn parse_cmdline(raw: &str) -> CmdlineEvidence {
    let mut ev = CmdlineEvidence::default();
    for (i, arg) in raw.split('\0').filter(|a| !a.is_empty()).enumerate() {
        if i == 0 {
            if arg.starts_with('/') {
                ev.argv0 = clean_path(arg);
            } else if arg.contains('/') && !arg.contains(char::is_whitespace) {
                ev.relative_scripts.push(arg.to_string());
            }
            continue;
        }
        for p in abs_paths_in_command(arg) {
            if !ev.abs.contains(&p) {
                ev.abs.push(p);
            }
        }
        if !arg.starts_with('/') && !arg.starts_with('-') && !arg.contains('=') {
            let lower = arg.to_ascii_lowercase();
            if SCRIPT_EXTS.iter().any(|e| lower.ends_with(e)) && !ev.relative_scripts.contains(&arg.to_string()) {
                ev.relative_scripts.push(arg.to_string());
            }
        }
    }
    ev
}

/// env_pwd returns PWD= from a NUL-separated environ.
pub fn env_pwd(environ: &str) -> Option<String> {
    environ
        .split('\0')
        .find_map(|kv| kv.strip_prefix("PWD="))
        .and_then(clean_path)
}

/// LinkPath is a /proc/<pid>/{exe,cwd} target read with readlink.
#[derive(Debug, PartialEq)]
pub struct LinkPath {
    pub path: String,
    /// Linux appends " (deleted)" to the target once the file or
    /// directory has been unlinked (e.g. a binary replaced by a deploy).
    pub deleted: bool,
}

/// parse_proc_link cleans a /proc/<pid>/{exe,cwd} readlink result.
/// None for anything that is not an absolute path (anon inodes,
/// "/" itself, paths with shell metacharacters).
pub fn parse_proc_link(target: &str) -> Option<LinkPath> {
    let (raw, deleted) = match target.strip_suffix(" (deleted)") {
        Some(p) => (p, true),
        None => (target, false),
    };
    clean_path(raw).map(|path| LinkPath { path, deleted })
}

/// exe_candidate turns a process's executable into an evidence path. A
/// deleted executable contributes its directory instead: the file is
/// gone (often replaced in place, often not), but the app directory
/// usually still exists.
pub fn exe_candidate(exe: &LinkPath) -> Option<String> {
    if exe.deleted {
        parent_dir(&exe.path).map(|d| strip_bin(&d))
    } else {
        Some(exe.path.clone())
    }
}

/// in_container: a /proc/<pid>/cgroup naming a container runtime. Paths
/// in such a process's argv are inside the container's filesystem;
/// its host-side directories come from the docker mounts instead.
pub fn in_container(cgroup: &str) -> bool {
    ["docker", "containerd", "kubepods", "libpod", "lxc", "crio-", "machine.slice"]
        .iter()
        .any(|m| cgroup.contains(m))
}

// ============================================================
// candidate set
// ============================================================

/// Candidates accumulates raw evidence paths per source, in order.
/// A path seen twice keeps its first source.
#[derive(Default)]
pub struct Candidates {
    items: Vec<(String, &'static str)>,
    seen: HashSet<String>,
}

impl Candidates {
    pub fn add(&mut self, p: String, source: &'static str) {
        if self.seen.insert(p.clone()) {
            self.items.push((p, source));
        }
    }
    pub fn add_all(&mut self, ps: Vec<String>, source: &'static str) {
        for p in ps {
            self.add(p, source);
        }
    }
}

/// resolve turns raw candidates into application directories: drops
/// system paths, home roots and excluded paths, makes files into their
/// directory (stripping a trailing bin/), drops paths that do not
/// exist, collapses nested directories and caps the result.
/// Candidates the plugin may not read are kept (the walk reports them
/// as unreadable).
pub fn resolve(h: &mut dyn Host, cands: Candidates, excludes: &Excludes, budget: &mut Budget) -> DeriveReport {
    let mut rep = DeriveReport::default();
    let mut dirs: Vec<Derived> = Vec::new();
    let mut seen: HashSet<String> = HashSet::new();
    for (raw, source) in cands.items {
        if is_system_path(&raw) {
            continue;
        }
        budget.charge(1);
        let dir = match h.stat(&raw) {
            Ok(st) if st.is_dir => raw,
            Ok(_) => match parent_dir(&raw) {
                Some(p) => strip_bin(&p),
                None => continue,
            },
            Err(e) if is_not_found(&e) => {
                rep.missing += 1;
                continue;
            }
            // Denied: keep the path as-is (we cannot tell file from
            // directory); the walk reports it as unreadable.
            Err(_) => raw,
        };
        if is_system_path(&dir) || is_home_root(&dir) {
            continue;
        }
        if excludes.path_excluded(&dir) {
            rep.excluded += 1;
            continue;
        }
        if seen.insert(dir.clone()) {
            dirs.push(Derived { path: dir, source });
        }
    }
    // Nested candidates collapse into the outermost directory, which
    // keeps its own (first-seen) source.
    let outer: HashSet<String> = outermost(dirs.iter().map(|d| d.path.as_str())).into_iter().map(str::to_string).collect();
    dirs.retain(|d| outer.contains(&d.path));
    if dirs.len() > MAX_DERIVED {
        rep.overflow = (dirs.len() - MAX_DERIVED) as u32;
        dirs.truncate(MAX_DERIVED);
    }
    let mut by_source: BTreeMap<&str, u32> = BTreeMap::new();
    for d in &dirs {
        *by_source.entry(d.source).or_default() += 1;
    }
    if !by_source.is_empty() {
        let parts: Vec<String> = by_source.iter().map(|(s, n)| format!("{s} {n}")).collect();
        rep.notes.push(format!("derived app dirs by source: {}", parts.join(", ")));
    }
    rep.dirs = dirs;
    rep
}

/// outermost returns the paths (distinct) that are not under another
/// one. Sorting by path components puts every directory right before
/// the paths under it ("/a" < "/a/b" < "/a-b", unlike a byte sort), so
/// one sweep comparing each path with the last one kept finds them:
/// O(D log D) instead of comparing every pair.
fn outermost<'a>(paths: impl Iterator<Item = &'a str>) -> HashSet<&'a str> {
    let mut sorted: Vec<&str> = paths.collect();
    sorted.sort_by(|a, b| a.split('/').cmp(b.split('/')));
    let mut keep: HashSet<&str> = HashSet::new();
    let mut last: Option<&str> = None;
    for p in sorted {
        if last.is_some_and(|l| under(p, l)) {
            continue;
        }
        keep.insert(p);
        last = Some(p);
    }
    keep
}

// ============================================================
// gather (host I/O)
// ============================================================

/// read_evidence reads one evidence file quietly (denials are normal:
/// e.g. unit files symlinked out of the fs.read grant).
fn read_evidence(h: &mut dyn Host, path: &str, budget: &mut Budget) -> Option<String> {
    budget.charge(1);
    let s = read_quiet(h, path)?;
    if s.len() as i64 > MAX_EVIDENCE_BYTES {
        return None;
    }
    Some(s)
}

/// read_dir_files reads the regular files of dir (one level) whose
/// names pass `want`.
fn read_dir_files(
    h: &mut dyn Host,
    dir: &str,
    want: impl Fn(&str) -> bool,
    budget: &mut Budget,
) -> Vec<(String, String)> {
    let entries = match list_dir(h, dir, MAX_SOURCE_FILES) {
        Ok((v, _)) => v,
        Err(_) => return Vec::new(),
    };
    budget.charge(entries.len() as u64);
    let mut out = Vec::new();
    for e in entries {
        if e.is_dir || !want(&e.name) {
            continue;
        }
        let path = format!("{dir}/{}", e.name);
        if let Some(body) = read_evidence(h, &path, budget) {
            out.push((path, body));
        }
    }
    out
}

const NGINX_FILES: &[&str] = &["/etc/nginx/nginx.conf", "/usr/local/etc/nginx/nginx.conf"];
const NGINX_DIRS: &[&str] = &[
    "/etc/nginx/conf.d",
    "/etc/nginx/sites-enabled",
    "/usr/local/etc/nginx/conf.d",
    "/usr/local/etc/nginx/servers",
    "/usr/local/etc/nginx/sites-enabled",
];
const APACHE_FILES: &[&str] = &[
    "/etc/apache2/apache2.conf",
    "/etc/httpd/conf/httpd.conf",
    "/usr/local/etc/apache24/httpd.conf",
    "/usr/local/etc/httpd/httpd.conf",
];
const APACHE_DIRS: &[&str] = &[
    "/etc/apache2/sites-enabled",
    "/etc/apache2/conf-enabled",
    "/etc/httpd/conf.d",
    "/usr/local/etc/apache24/Includes",
    "/usr/local/etc/apache24/extra",
];
const SYSTEMD_DIRS: &[&str] = &["/etc/systemd/system"];
const CRON_FILES: &[&str] = &["/etc/crontab"];
const CRON_DIRS: &[&str] = &["/etc/cron.d", "/var/spool/cron/crontabs", "/var/spool/cron"];
const DOCKER_CONTAINERS: &str = "/var/lib/docker/containers";

/// gather collects evidence from every source and resolves it.
pub fn gather(h: &mut dyn Host, excludes: &Excludes, budget: &mut Budget) -> DeriveReport {
    let mut c = Candidates::default();
    gather_web_servers(h, budget, &mut c);
    gather_systemd(h, budget, &mut c);
    gather_cron(h, budget, &mut c);
    gather_docker(h, budget, &mut c);
    let notes = gather_processes(h, budget, &mut c);
    let mut rep = resolve(h, c, excludes, budget);
    rep.notes.extend(notes);
    rep
}

/// add_from_files parses each readable file of `files` for paths.
fn add_from_files(
    h: &mut dyn Host,
    budget: &mut Budget,
    c: &mut Candidates,
    files: &[&str],
    parse: fn(&str) -> Vec<String>,
    source: &'static str,
) {
    for f in files {
        if let Some(s) = read_evidence(h, f, budget) {
            c.add_all(parse(&s), source);
        }
    }
}

/// add_from_dirs parses the files of each of `dirs` whose names pass
/// `want` for paths.
fn add_from_dirs(
    h: &mut dyn Host,
    budget: &mut Budget,
    c: &mut Candidates,
    dirs: &[&str],
    want: fn(&str) -> bool,
    parse: fn(&str) -> Vec<String>,
    source: &'static str,
) {
    for d in dirs {
        for (_, s) in read_dir_files(h, d, want, budget) {
            c.add_all(parse(&s), source);
        }
    }
}

/// gather_web_servers: nginx and apache roots and aliases.
fn gather_web_servers(h: &mut dyn Host, budget: &mut Budget, c: &mut Candidates) {
    add_from_files(h, budget, c, NGINX_FILES, nginx_paths, "nginx");
    add_from_dirs(h, budget, c, NGINX_DIRS, |_| true, nginx_paths, "nginx");
    add_from_files(h, budget, c, APACHE_FILES, apache_paths, "apache");
    add_from_dirs(h, budget, c, APACHE_DIRS, |n| n.ends_with(".conf"), apache_paths, "apache");
}

/// gather_systemd: units written by the admin (vendor units under /lib
/// are distro packages, not applications).
fn gather_systemd(h: &mut dyn Host, budget: &mut Budget, c: &mut Candidates) {
    add_from_dirs(h, budget, c, SYSTEMD_DIRS, |n| n.ends_with(".service"), systemd_paths, "systemd");
}

/// gather_cron: system crontab, cron.d and per-user crontabs.
fn gather_cron(h: &mut dyn Host, budget: &mut Budget, c: &mut Candidates) {
    add_from_files(h, budget, c, CRON_FILES, cron_paths, "cron");
    add_from_dirs(h, budget, c, CRON_DIRS, |n| !n.starts_with('.'), cron_paths, "cron");
}

/// gather_docker: bind mounts of the containers docker knows about.
fn gather_docker(h: &mut dyn Host, budget: &mut Budget, c: &mut Candidates) {
    let ids = match list_dir(h, DOCKER_CONTAINERS, MAX_CONTAINERS) {
        Ok((ids, _)) => ids,
        Err(_) => return,
    };
    budget.charge(ids.len() as u64);
    for id in ids.into_iter().filter(|e| e.is_dir) {
        let base = format!("{DOCKER_CONTAINERS}/{}", id.name);
        if let Some(s) = read_evidence(h, &format!("{base}/hostconfig.json"), budget) {
            c.add_all(docker_hostconfig_paths(&s), "docker");
        }
        if let Some(s) = read_evidence(h, &format!("{base}/config.v2.json"), budget) {
            c.add_all(docker_config_v2_paths(&s), "docker");
        }
    }
}

/// gather_processes adds the paths running processes point at and
/// returns notes on what could not be read exactly.
fn gather_processes(h: &mut dyn Host, budget: &mut Budget, c: &mut Candidates) -> Vec<String> {
    let mut notes = Vec::new();
    let pids = derive_pids(h, budget, &mut notes);
    // The agent's own mount namespace: a process in another one (a
    // container) sees a different filesystem, so its paths are not
    // paths on this host.
    let own_mnt = h.readlink("/proc/self/ns/mnt").ok();
    let (mut via_readlink, mut approximated) = (0u32, 0u32);
    for pid in pids {
        match process_evidence(h, budget, c, own_mnt.as_deref(), pid) {
            Some(true) => approximated += 1,
            Some(false) => via_readlink += 1,
            None => {}
        }
    }
    if approximated > 0 {
        notes.push(format!(
            "process evidence: {approximated} of {} processes could not be read via /proc/<pid>/exe or cwd; \
             their paths were approximated from the command line and PWD",
            approximated + via_readlink
        ));
    }
    notes
}

/// derive_pids lists /proc, in pid order, capped at MAX_DERIVE_PIDS.
fn derive_pids(h: &mut dyn Host, budget: &mut Budget, notes: &mut Vec<String>) -> Vec<u32> {
    let mut pids: Vec<u32> = match list_dir(h, "/proc", 200_000) {
        Ok((entries, _)) => {
            budget.charge(entries.len() as u64);
            entries
                .into_iter()
                .filter(|e| e.is_dir)
                .filter_map(|e| e.name.parse::<u32>().ok())
                .filter(|p| *p > 0)
                .collect()
        }
        Err(e) => {
            if is_denied(&e) || !is_not_found(&e) {
                notes.push(format!("process evidence unavailable: {e}"));
            }
            Vec::new()
        }
    };
    pids.sort_unstable();
    if pids.len() > MAX_DERIVE_PIDS {
        notes.push(format!(
            "process evidence: inspected the first {MAX_DERIVE_PIDS} of {} processes",
            pids.len()
        ));
        pids.truncate(MAX_DERIVE_PIDS);
    }
    pids
}

/// process_evidence adds one process's paths. None when the process was
/// skipped (kernel thread, exited, unreadable, only system paths, or in
/// a container); otherwise whether its paths were approximated.
fn process_evidence(
    h: &mut dyn Host,
    budget: &mut Budget,
    c: &mut Candidates,
    own_mnt: Option<&str>,
    pid: u32,
) -> Option<bool> {
    let raw = read_evidence(h, &format!("/proc/{pid}/cmdline"), budget).filter(|s| !s.is_empty())?;
    let ev = parse_cmdline(&raw);
    budget.charge(1);
    let exe = h.readlink(&format!("/proc/{pid}/exe")).ok().and_then(|t| parse_proc_link(&t));
    if !process_useful(exe.as_ref(), &ev) || foreign_mount_ns(h, own_mnt, pid, budget) {
        return None;
    }
    let mut approx = add_exe(c, exe.as_ref(), ev.argv0);
    for p in ev.abs {
        c.add(p, "process");
    }
    if !ev.relative_scripts.is_empty() {
        approx |= add_relative_scripts(h, budget, c, pid, &ev.relative_scripts);
    }
    Some(approx)
}

/// process_useful: the process points at something outside the system
/// paths.
fn process_useful(exe: Option<&LinkPath>, ev: &CmdlineEvidence) -> bool {
    exe.is_some_and(|e| !is_system_path(&e.path))
        || ev.argv0.as_ref().is_some_and(|p| !is_system_path(p))
        || ev.abs.iter().any(|p| !is_system_path(p))
        || !ev.relative_scripts.is_empty()
}

/// add_exe adds the binary's directory: /proc/<pid>/exe when the agent
/// may read it (same user, or root), argv[0] otherwise. Returns whether
/// it had to fall back.
fn add_exe(c: &mut Candidates, exe: Option<&LinkPath>, argv0: Option<String>) -> bool {
    if let Some(p) = exe.and_then(exe_candidate) {
        c.add(p, "process");
        return false;
    }
    if let Some(p) = argv0 {
        c.add(p, "process");
    }
    true
}

/// add_relative_scripts resolves relative script arguments against
/// /proc/<pid>/cwd when readable, otherwise the PWD the process was
/// started with (which misses a later chdir). Returns whether it had to
/// fall back.
fn add_relative_scripts(h: &mut dyn Host, budget: &mut Budget, c: &mut Candidates, pid: u32, scripts: &[String]) -> bool {
    budget.charge(1);
    let cwd = h
        .readlink(&format!("/proc/{pid}/cwd"))
        .ok()
        .and_then(|t| parse_proc_link(&t))
        .filter(|l| !l.deleted)
        .map(|l| l.path);
    let approx = cwd.is_none();
    let base = match cwd {
        Some(d) => Some(d),
        None => read_evidence(h, &format!("/proc/{pid}/environ"), budget).and_then(|e| env_pwd(&e)),
    };
    if let Some(base) = base {
        for s in scripts {
            if let Some(p) = join_clean(&base, s) {
                c.add(p, "process");
            }
        }
    }
    approx
}

/// foreign_mount_ns: pid runs in another mount namespace than the
/// agent. Compares the /proc/<pid>/ns/mnt links; when either cannot be
/// read (another user's process under an unprivileged agent, or an
/// agent without host_fs_readlink) it falls back to the cgroup naming
/// a container runtime.
fn foreign_mount_ns(h: &mut dyn Host, own_mnt: Option<&str>, pid: u32, budget: &mut Budget) -> bool {
    if let Some(own) = own_mnt {
        budget.charge(1);
        if let Ok(ns) = h.readlink(&format!("/proc/{pid}/ns/mnt")) {
            return ns != own;
        }
    }
    read_evidence(h, &format!("/proc/{pid}/cgroup"), budget).is_some_and(|cg| in_container(&cg))
}

// ============================================================
// tests
// ============================================================

#[cfg(test)]
mod tests {
    use super::*;
    use crate::host::fake::FakeHost;
    use crate::walk::{Budget, Excludes};

    #[test]
    fn clean_path_normalises() {
        assert_eq!(clean_path("/srv//app/./x/../y/"), Some("/srv/app/y".into()));
        assert_eq!(clean_path("relative/x"), None);
        assert_eq!(clean_path("/srv/$host/www"), None);
        assert_eq!(clean_path("/"), None);
        assert_eq!(join_clean("/srv/app", "./data"), Some("/srv/app/data".into()));
        assert_eq!(join_clean("/srv/app", "../shared"), Some("/srv/shared".into()));
    }

    #[test]
    fn system_paths() {
        for p in ["/", "/usr/bin", "/usr/share/nginx/html", "/etc/nginx", "/var/lib/docker/x", "/usr/local/bin", "/run/user/0"] {
            assert!(is_system_path(p), "{p}");
        }
        for p in ["/srv/app", "/var/www/html", "/opt/app", "/home/u/app", "/usr/local/myapp", "/data/app"] {
            assert!(!is_system_path(p), "{p}");
        }
        assert!(is_home_root("/home/alice"));
        assert!(is_home_root("/root"));
        assert!(!is_home_root("/home/alice/app"));
        assert_eq!(strip_bin("/opt/app/bin"), "/opt/app");
        assert_eq!(strip_bin("/opt/app/sbin"), "/opt/app");
        assert_eq!(strip_bin("/opt/app/lib"), "/opt/app/lib");
    }

    #[test]
    fn nginx_root_and_alias() {
        let conf = r#"
# root /commented/out;
server {
    listen 80;
    server_name example.com;
    root /var/www/example/public;
    location /static/ { alias "/srv/static/"; }
    location /x { root /srv/$host; }   # variable: skipped
    access_log /var/log/nginx/x.log;
    set $root_dir /not/a/root;
}
"#;
        assert_eq!(nginx_paths(conf), vec!["/var/www/example/public", "/srv/static"]);
    }

    #[test]
    fn apache_document_root() {
        let conf = "<VirtualHost *:80>\n  DocumentRoot \"/var/www/site one\"\n  documentroot /srv/b\n  # DocumentRoot /nope\n</VirtualHost>\n";
        assert_eq!(apache_paths(conf), vec!["/var/www/site one", "/srv/b"]);
    }

    #[test]
    fn systemd_working_dir_and_exec() {
        let unit = "[Unit]\nDescription=x\n[Service]\nWorkingDirectory=-/srv/api\nExecStart=/usr/bin/node /srv/api/server.js --config=/etc/api.json\nExecStartPre=/opt/pre/bin/check\n# ExecStart=/nope\n";
        assert_eq!(
            systemd_paths(unit),
            vec!["/srv/api", "/usr/bin/node", "/srv/api/server.js", "/etc/api.json"]
        );
        let unit2 = "[Service]\nExecStart=-!/opt/app/bin/app serve\nWorkingDirectory=~\n";
        assert_eq!(systemd_paths(unit2), vec!["/opt/app/bin/app"]);
    }

    #[test]
    fn cron_entries() {
        let tab = "SHELL=/bin/sh\nPATH=/usr/bin\n# m h dom mon dow user command\n*/5 * * * * www-data cd /var/www/app && php artisan schedule:run >> /dev/null 2>&1\n@daily /opt/backup/bin/run.sh --target=/srv/backups\n";
        assert_eq!(
            cron_paths(tab),
            vec!["/var/www/app", "/dev/null", "/opt/backup/bin/run.sh", "/srv/backups"]
        );
    }

    #[test]
    fn docker_mounts() {
        let hc = r#"{"Binds":["/srv/app:/app:ro","named:/data"],"Mounts":[{"Type":"bind","Source":"/opt/conf"},{"Type":"volume","Source":"/var/lib/docker/volumes/x"}]}"#;
        assert_eq!(docker_hostconfig_paths(hc), vec!["/srv/app", "/opt/conf"]);
        let v2 = r#"{"MountPoints":{"/app":{"Source":"/srv/app2","Type":"bind"},"/data":{"Source":"/var/lib/docker/volumes/d/_data","Type":"volume","Name":"d"}}}"#;
        assert_eq!(docker_config_v2_paths(v2), vec!["/srv/app2"]);
        assert!(docker_hostconfig_paths("not json").is_empty());
    }

    #[test]
    fn compose_volumes() {
        let yml = "services:\n  web:\n    ports:\n      - \"8080:80\"\n    volumes:\n      - ./src:/app\n      - \"/srv/shared:/shared:ro\"\n      - data:/var/lib/data\n      - type: bind\n        source: ../config\n        target: /config\nvolumes:\n  data:\n";
        assert_eq!(
            compose_volume_sources(yml, "/srv/stack"),
            vec!["/srv/stack/src", "/srv/shared", "/srv/config"]
        );
    }

    #[test]
    fn cmdline_and_pwd() {
        let ev = parse_cmdline("/usr/bin/python3\0manage.py\0runserver\0--settings=/srv/proj/settings.py\0");
        assert_eq!(ev.argv0.as_deref(), Some("/usr/bin/python3"));
        assert_eq!(ev.abs, vec!["/srv/proj/settings.py"]);
        assert_eq!(ev.relative_scripts, vec!["manage.py"]);
        let ev = parse_cmdline("./bin/server\0--port\08080\0");
        assert_eq!(ev.argv0, None);
        assert_eq!(ev.relative_scripts, vec!["./bin/server"]);
        // A rewritten process title is not a path.
        assert_eq!(parse_cmdline("nginx: master process /usr/sbin/nginx").relative_scripts, Vec::<String>::new());
        assert_eq!(env_pwd("HOME=/root\0PWD=/srv/proj\0X=1"), Some("/srv/proj".into()));
        assert!(in_container("0::/system.slice/docker-abc.scope"));
        assert!(!in_container("0::/system.slice/nginx.service"));
    }

    #[test]
    fn outermost_collapses_nested_dirs() {
        let paths = ["/srv/api/public", "/srv/api-x", "/srv/api", "/opt/a/b/c", "/opt/a", "/opt/ab", "/srv/api/public/x"];
        let got = outermost(paths.iter().copied());
        let mut got: Vec<&str> = got.into_iter().collect();
        got.sort();
        assert_eq!(got, vec!["/opt/a", "/opt/ab", "/srv/api", "/srv/api-x"]);
        // Same answer as comparing every pair.
        let pairwise: Vec<&str> = paths.iter().copied().filter(|p| !paths.iter().any(|o| o != p && under(p, o))).collect();
        let mut pairwise = pairwise;
        pairwise.sort();
        assert_eq!(got, pairwise);
    }

    #[test]
    fn candidates_dedupe_keeps_first_source() {
        let mut c = Candidates::default();
        c.add("/a".into(), "nginx");
        c.add("/b".into(), "cron");
        c.add("/a".into(), "process");
        assert_eq!(c.items, vec![("/a".to_string(), "nginx"), ("/b".to_string(), "cron")]);
    }

    #[test]
    fn resolve_filters_and_collapses() {
        FakeHost::in_both_orders(|| {
            let mut h = FakeHost::new();
            h.add_file("/srv/api/server.js", "x");
            h.add_dir("/srv/api/public");
            h.add_file("/opt/app/bin/app", "x");
            h.add_dir("/home/u/proj/node_modules/x");
            h.denied.insert("/data".into());
            let mut c = Candidates::default();
            c.add("/srv/api/public".into(), "nginx");
            c.add("/srv/api/server.js".into(), "systemd");
            c.add("/opt/app/bin/app".into(), "process");
            c.add("/usr/bin/node".into(), "process");
            c.add("/home/u/proj/node_modules/x".into(), "process");
            c.add("/srv/gone".into(), "nginx");
            c.add("/data/app".into(), "docker");
            c.add("/home/u".into(), "process");
            let ex = Excludes::defaults();
            let mut b = Budget::unlimited();
            let rep = resolve(&mut h, c, &ex, &mut b);
            let got: Vec<(&str, &str)> = rep.dirs.iter().map(|d| (d.path.as_str(), d.source)).collect();
            assert_eq!(got, vec![("/srv/api", "systemd"), ("/opt/app", "process"), ("/data/app", "docker")]);
            assert_eq!(rep.missing, 1);
            assert_eq!(rep.excluded, 1);
        });
    }

    #[test]
    fn gather_end_to_end() {
        FakeHost::in_both_orders(|| {
            let mut h = FakeHost::new();
            h.add_file("/etc/nginx/sites-enabled/site", "server { root /var/www/site; }");
            h.add_dir("/var/www/site");
            h.add_file("/etc/apache2/sites-enabled/a.conf", "DocumentRoot /srv/legacy\n");
            h.add_dir("/srv/legacy");
            h.add_file("/etc/systemd/system/api.service", "[Service]\nWorkingDirectory=/srv/api\n");
            h.add_dir("/srv/api");
            h.add_file("/etc/cron.d/job", "0 * * * * root /opt/jobs/run.sh\n");
            h.add_file("/opt/jobs/run.sh", "#!/bin/sh");
            h.add_file("/var/lib/docker/containers/abc/hostconfig.json", r#"{"Binds":["/srv/mounted:/m"]}"#);
            h.add_dir("/srv/mounted");
            h.add_file("/proc/42/cmdline", "node\0app.js\0");
            h.add_file("/proc/42/cgroup", "0::/user.slice");
            h.add_file("/proc/42/environ", "PWD=/home/u/web\0");
            h.add_file("/home/u/web/app.js", "x");
            h.add_file("/proc/43/cmdline", "/app/server\0");
            h.add_file("/proc/43/cgroup", "0::/system.slice/docker-1.scope");
            let mut b = Budget::unlimited();
            let rep = gather(&mut h, &Excludes::defaults(), &mut b);
            let got: Vec<(&str, &str)> = rep.dirs.iter().map(|d| (d.path.as_str(), d.source)).collect();
            assert_eq!(
                got,
                vec![
                    ("/var/www/site", "nginx"),
                    ("/srv/legacy", "apache"),
                    ("/srv/api", "systemd"),
                    ("/opt/jobs", "cron"),
                    ("/srv/mounted", "docker"),
                    ("/home/u/web", "process"),
                ]
            );
        });
    }

    #[test]
    fn proc_links() {
        assert_eq!(parse_proc_link("/srv/app/server"), Some(LinkPath { path: "/srv/app/server".into(), deleted: false }));
        let del = parse_proc_link("/srv/app/bin/server (deleted)").unwrap();
        assert_eq!(del, LinkPath { path: "/srv/app/bin/server".into(), deleted: true });
        assert_eq!(exe_candidate(&del).as_deref(), Some("/srv/app"));
        assert_eq!(exe_candidate(&parse_proc_link("/opt/x/run").unwrap()).as_deref(), Some("/opt/x/run"));
        assert_eq!(parse_proc_link("/"), None);
        assert_eq!(parse_proc_link("pipe:[1234]"), None);
        assert_eq!(parse_proc_link("anon_inode:[eventfd]"), None);
    }

    const HOST_NS: &str = "mnt:[4026531841]";

    /// A host whose processes are only fully known through readlink:
    /// argv and PWD alone point to the wrong places.
    fn readlink_host() -> FakeHost {
        let mut h = FakeHost::new();
        h.links.insert("/proc/self/ns/mnt".into(), HOST_NS.into());
        // 42: `node app.js`, chdir'd after start: PWD is stale.
        h.add_file("/proc/42/cmdline", "node\0app.js\0");
        h.add_file("/proc/42/cgroup", "0::/user.slice");
        h.add_file("/proc/42/environ", "PWD=/home/u/stale\0");
        h.links.insert("/proc/42/exe".into(), "/usr/bin/node".into());
        h.links.insert("/proc/42/cwd".into(), "/srv/web".into());
        h.links.insert("/proc/42/ns/mnt".into(), HOST_NS.into());
        h.add_file("/srv/web/app.js", "x");
        h.add_file("/home/u/stale/app.js", "x");
        // 44: started with a relative path and no script extension.
        h.add_file("/proc/44/cmdline", "server\0--port\08080\0");
        h.add_file("/proc/44/cgroup", "0::/system.slice/svc.service");
        h.links.insert("/proc/44/exe".into(), "/opt/svc/bin/server".into());
        h.links.insert("/proc/44/cwd".into(), "/".into());
        h.links.insert("/proc/44/ns/mnt".into(), HOST_NS.into());
        h.add_file("/opt/svc/bin/server", "x");
        // 45: binary deleted by a deploy; argv[0] is a misleading title.
        h.add_file("/proc/45/cmdline", "/usr/local/bin/worker-title\0");
        h.add_file("/proc/45/cgroup", "0::/system.slice/old.service");
        h.links.insert("/proc/45/exe".into(), "/srv/old/bin/app (deleted)".into());
        h.links.insert("/proc/45/ns/mnt".into(), HOST_NS.into());
        h.add_dir("/srv/old/bin");
        // 43: another mount namespace (container), even though its
        // cgroup does not say so.
        h.add_file("/proc/43/cmdline", "/app/server\0");
        h.add_file("/proc/43/cgroup", "0::/user.slice");
        h.links.insert("/proc/43/exe".into(), "/app/server".into());
        h.links.insert("/proc/43/ns/mnt".into(), "mnt:[4026532999]".into());
        h.add_file("/app/server", "x");
        // 46: a docker-ish cgroup but the host's mount namespace: its
        // paths are host paths.
        h.add_file("/proc/46/cmdline", "/srv/hostns/run\0");
        h.add_file("/proc/46/cgroup", "0::/system.slice/docker-1.scope");
        h.links.insert("/proc/46/exe".into(), "/srv/hostns/run".into());
        h.links.insert("/proc/46/ns/mnt".into(), HOST_NS.into());
        h.add_file("/srv/hostns/run", "x");
        h
    }

    fn derived(rep: &DeriveReport) -> Vec<&str> {
        rep.dirs.iter().map(|d| d.path.as_str()).collect()
    }

    #[test]
    fn gather_processes_via_readlink() {
        let mut h = readlink_host();
        let rep = gather(&mut h, &Excludes::defaults(), &mut Budget::unlimited());
        assert_eq!(derived(&rep), vec!["/srv/web", "/opt/svc", "/srv/old", "/srv/hostns"], "{:?}", rep.notes);
        assert!(rep.dirs.iter().all(|d| d.source == "process"));
        assert!(!rep.notes.iter().any(|n| n.contains("approximated")), "{:?}", rep.notes);
    }

    #[test]
    fn gather_processes_fall_back_without_readlink() {
        // Agent without host_fs_readlink: argv[0], PWD and the cgroup.
        let mut h = readlink_host();
        h.no_readlink = true;
        let rep = gather(&mut h, &Excludes::defaults(), &mut Budget::unlimited());
        // 42 resolves against the stale PWD, 43 (cgroup looks like the
        // host) is taken at its word, 44 has nothing absolute, 45 is
        // judged by its title (missing), 46 looks like a container.
        assert_eq!(derived(&rep), vec!["/home/u/stale", "/app"], "{:?}", rep.notes);
        assert!(rep.notes.iter().any(|n| n.contains("2 of 2 processes could not be read")), "{:?}", rep.notes);
    }

    #[test]
    fn gather_processes_fall_back_per_process() {
        // Another user's process under an unprivileged agent: its links
        // are unreadable, the rest still use readlink.
        let mut h = readlink_host();
        for l in ["exe", "cwd", "ns/mnt"] {
            h.readlink_denied.insert(format!("/proc/42/{l}"));
        }
        let rep = gather(&mut h, &Excludes::defaults(), &mut Budget::unlimited());
        assert_eq!(derived(&rep), vec!["/home/u/stale", "/opt/svc", "/srv/old", "/srv/hostns"], "{:?}", rep.notes);
        assert!(rep.notes.iter().any(|n| n.contains("1 of 4 processes could not be read")), "{:?}", rep.notes);

        // The ns link is unreadable but the cgroup names a container:
        // still skipped.
        let mut h = readlink_host();
        h.readlink_denied.insert("/proc/46/ns/mnt".into());
        let rep = gather(&mut h, &Excludes::defaults(), &mut Budget::unlimited());
        assert!(!derived(&rep).contains(&"/srv/hostns"), "{:?}", derived(&rep));
    }
}
