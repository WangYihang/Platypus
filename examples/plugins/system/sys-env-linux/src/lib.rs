// sys-env-linux — full environment-variable inventory for Linux.
//
// Two paginated RPCs keep each response inside the agent link's 1 MiB
// frame limit while still collecting everything readable:
//
//   collect_env        /proc/<pid>/environ + metadata for processes
//                      with pid > after_pid, up to max_items/max_bytes
//   collect_env_files  KEY=VALUE variables parsed out of system and
//                      per-user environment / shell startup files
//
// Nothing is redacted: the operator explicitly asked for the complete
// environment. A process that does not fit a page is split across
// pages with a continuation and the server joins the chunks (#521), so
// it is collected in full. An oversized environment file is truncated
// to fit the page budget, and the item says how many variables were
// omitted.

// The plugin entry points and host calls only exist on wasm32, so a
// native `cargo test` build sees everything they use as dead code.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code, unused_imports))]

use extism_pdk::*;
use serde::{Deserialize, Serialize};
use std::collections::BTreeMap;

#[cfg(target_arch = "wasm32")]
#[host_fn("platypus")]
extern "ExtismHost" {
    fn host_fs_read(path: String) -> Json<Envelope>;
    fn host_fs_readlink(path: String) -> Json<Envelope>;
    fn host_fs_listdir_page(req: String) -> Json<Envelope>;
}

#[derive(Deserialize, Default)]
struct Envelope {
    ok: bool,
    #[serde(default)]
    data: serde_json::Value,
    #[serde(default)]
    error: String,
}

#[derive(Deserialize, Default)]
struct ReadlinkData {
    #[serde(default)]
    target: String,
}

#[derive(Deserialize, Default, Clone)]
struct DirEntryJSON {
    name: String,
    #[serde(default)]
    is_dir: bool,
}

// ---------- wire shapes ----------

#[derive(Deserialize, Default)]
struct CollectEnvRequest {
    #[serde(default)]
    after_pid: u32,
    #[serde(default)]
    max_items: usize,
    #[serde(default)]
    max_bytes: usize,
    // Resume the process the previous page ended inside (#521).
    #[serde(default)]
    continuation: Option<Continuation>,
}

/// Continuation is where the next page resumes a process that did not
/// fit the page it started on (#521); the server sends it back as is.
/// `start_ticks` (from /proc/<pid>/stat) and `digest` (of the command
/// line and environment) make sure the next page continues the same
/// process with the same data, not one that reused the pid.
#[derive(Serialize, Deserialize, Clone, Debug, Default, PartialEq)]
struct Continuation {
    pid: u32,
    start_ticks: u64,
    digest: String,
    /// "cmdline" or "environment".
    field: String,
    /// The argument, or the variable in sorted key order.
    index: usize,
    /// The byte in that argument or variable value.
    offset: usize,
}

const FIELD_CMDLINE: &str = "cmdline";
const FIELD_ENVIRONMENT: &str = "environment";

#[derive(Deserialize, Default)]
struct CollectEnvFilesRequest {
    #[serde(default)]
    offset: usize,
    #[serde(default)]
    max_items: usize,
    #[serde(default)]
    max_bytes: usize,
}

#[derive(Serialize, Default, Clone)]
struct ProcessEnv {
    pid: u32,
    ppid: u32,
    uid: u32,
    gid: u32,
    user: String,
    name: String,
    cmdline: Vec<String>,
    executable: String,
    cwd: String,
    started_at_unix: i64,
    environment: BTreeMap<String, String>,
    #[serde(skip_serializing_if = "String::is_empty")]
    environment_error: String,
    environment_truncated: bool,
    omitted_variables: usize,
    // A later chunk of the process the previous page ended inside: it
    // carries only the pid and more of the command line and environment
    // (#521). Omitted when false so whole processes serialize as before.
    #[serde(skip_serializing_if = "is_false")]
    continued: bool,
    // /proc/<pid>/stat starttime, for the continuation; not sent.
    #[serde(skip)]
    start_ticks: u64,
}

#[derive(Serialize)]
struct CollectEnvResponse {
    processes: Vec<ProcessEnv>,
    next_after_pid: u32,
    done: bool,
    truncated: bool,
    agent_pid: u32,
    // Processes this page skipped or could not finish, one note each
    // (#511).
    #[serde(skip_serializing_if = "Vec::is_empty")]
    errors: Vec<String>,
    // Set when the page ends inside its last process (#521).
    #[serde(skip_serializing_if = "Option::is_none")]
    continuation: Option<Continuation>,
}

fn is_false(b: &bool) -> bool {
    !*b
}

#[derive(Serialize, Clone)]
struct EnvFile {
    path: String,
    kind: String,
    user: String,
    variables: BTreeMap<String, String>,
    truncated: bool,
    omitted_variables: usize,
}

#[derive(Serialize)]
struct CollectEnvFilesResponse {
    files: Vec<EnvFile>,
    next_offset: usize,
    total: usize,
    done: bool,
}

const LISTDIR_PAGE_SIZE: usize = 1000;
const MAX_DIR_ENTRIES: usize = 10_000;
const MAX_PROC_ENTRIES: usize = 100_000;
const DEFAULT_MAX_ITEMS: usize = 64;
const MAX_PROCESS_ITEMS: usize = 256;
const MAX_FILE_ITEMS: usize = 512;
const DEFAULT_MAX_BYTES: usize = 400_000;
const MIN_MAX_BYTES: usize = 16_384;
const MAX_MAX_BYTES: usize = 700_000;
const MAX_ERROR_LEN: usize = 240;
// Notes per process page, and the bytes held back from each item's
// budget so its note (pid and sizes only, plain ASCII) always fits.
const MAX_PAGE_NOTES: usize = 20;
const NOTE_RESERVE: usize = 128;
// Bytes build_chunk keeps back for the truncation flags.
const FLAG_RESERVE: usize = 80;
// A process page's own JSON besides its items and notes: the field
// names, pids, flags and the largest continuation.
const PAGE_OVERHEAD: usize = 320;
// A process that does not fit an empty page starts on a page with at
// least this much room left, else on the next one.
const MIN_CHUNK: usize = 4096;

fn clamp_items(requested: usize, max: usize) -> usize {
    if requested == 0 {
        DEFAULT_MAX_ITEMS.min(max)
    } else {
        requested.min(max)
    }
}

fn clamp_bytes(requested: usize) -> usize {
    if requested == 0 {
        DEFAULT_MAX_BYTES
    } else {
        requested.clamp(MIN_MAX_BYTES, MAX_MAX_BYTES)
    }
}

// ---------- host helpers (wasm only) ----------

#[cfg(target_arch = "wasm32")]
fn fs_read(path: &str) -> Result<String, String> {
    let env: Envelope = unsafe {
        host_fs_read(path.to_string())
            .map_err(|e| format!("{e:?}"))?
            .0
    };
    if !env.ok {
        return Err(env.error);
    }
    env.data
        .as_str()
        .map(|s| s.to_string())
        .ok_or_else(|| "fs_read: non-string data".to_string())
}

#[cfg(target_arch = "wasm32")]
fn fs_read_opt(path: &str) -> Option<String> {
    fs_read(path).ok()
}

#[cfg(target_arch = "wasm32")]
fn fs_readlink(path: &str) -> Option<String> {
    let env: Envelope = unsafe { host_fs_readlink(path.to_string()).ok()?.0 };
    if !env.ok {
        return None;
    }
    let data: ReadlinkData = serde_json::from_value(env.data).ok()?;
    if data.target.is_empty() {
        None
    } else {
        Some(data.target)
    }
}

#[derive(Serialize)]
struct ListdirPageRequest<'a> {
    path: &'a str,
    #[serde(skip_serializing_if = "str::is_empty")]
    cursor: &'a str,
    limit: usize,
}

#[derive(Deserialize)]
struct ListdirPage {
    #[serde(default = "Vec::new")]
    entries: Vec<DirEntryJSON>,
    #[serde(default)]
    next_cursor: String,
}

#[cfg(target_arch = "wasm32")]
fn list_entries(path: &str, max_entries: usize) -> Result<Vec<DirEntryJSON>, String> {
    let mut out = Vec::new();
    let mut cursor = String::new();
    for _ in 0..((MAX_DIR_ENTRIES / LISTDIR_PAGE_SIZE) + 2) {
        let limit = LISTDIR_PAGE_SIZE.min(max_entries.saturating_sub(out.len()));
        let req = ListdirPageRequest {
            path,
            cursor: &cursor,
            limit: if limit == 0 { 1 } else { limit },
        };
        let req_json = serde_json::to_string(&req).map_err(|e| e.to_string())?;
        let env: Envelope = unsafe {
            host_fs_listdir_page(req_json)
                .map_err(|e| format!("{e:?}"))?
                .0
        };
        if !env.ok {
            return Err(env.error);
        }
        let page: ListdirPage = serde_json::from_value(env.data).map_err(|e| e.to_string())?;
        out.extend(page.entries);
        if out.len() >= max_entries {
            out.truncate(max_entries);
            break;
        }
        if page.next_cursor.is_empty() {
            break;
        }
        cursor = page.next_cursor;
    }
    Ok(out)
}

// ---------- pure parsers ----------

fn truncate_error(mut s: String) -> String {
    if s.len() > MAX_ERROR_LEN {
        let mut end = MAX_ERROR_LEN;
        while !s.is_char_boundary(end) {
            end -= 1;
        }
        s.truncate(end);
        s.push('…');
    }
    s
}

fn parse_environ(raw: &str) -> BTreeMap<String, String> {
    let mut out = BTreeMap::new();
    for entry in raw.split('\0') {
        if entry.is_empty() {
            continue;
        }
        if let Some((key, value)) = entry.split_once('=') {
            if !key.is_empty() {
                out.insert(key.to_string(), value.to_string());
            }
        }
    }
    out
}

fn split_nul_list(raw: &str) -> Vec<String> {
    raw.split('\0')
        .filter(|s| !s.is_empty())
        .map(|s| s.to_string())
        .collect()
}

#[derive(Default)]
struct StatusInfo {
    name: String,
    ppid: u32,
    uid: u32,
    gid: u32,
}

fn first_u32(rest: &str) -> u32 {
    rest.split_whitespace()
        .next()
        .and_then(|v| v.parse().ok())
        .unwrap_or(0)
}

fn parse_status(raw: &str) -> StatusInfo {
    let mut info = StatusInfo::default();
    for line in raw.lines() {
        if let Some(v) = line.strip_prefix("Name:") {
            info.name = v.trim().to_string();
        } else if let Some(v) = line.strip_prefix("PPid:") {
            info.ppid = first_u32(v);
        } else if let Some(v) = line.strip_prefix("Uid:") {
            info.uid = first_u32(v);
        } else if let Some(v) = line.strip_prefix("Gid:") {
            info.gid = first_u32(v);
        }
    }
    info
}

fn parse_boot_time(raw: &str) -> u64 {
    for line in raw.lines() {
        if let Some(rest) = line.strip_prefix("btime ") {
            return rest.trim().parse().unwrap_or(0);
        }
    }
    0
}

fn parse_starttime_ticks(stat: &str) -> Option<u64> {
    let close = stat.rfind(')')?;
    let fields: Vec<&str> = stat[close + 1..].split_whitespace().collect();
    // After "pid (comm)": fields[0]=state (field 3) ... field 22 is
    // starttime, i.e. index 19 here.
    fields.get(19)?.parse().ok()
}

fn started_at_unix(stat: &str, boot_time_unix: u64) -> i64 {
    let ticks = parse_starttime_ticks(stat).unwrap_or(0);
    if boot_time_unix == 0 || ticks == 0 {
        return 0;
    }
    (boot_time_unix + ticks / 100) as i64
}

fn parse_passwd_users(raw: &str) -> BTreeMap<u32, String> {
    let mut out = BTreeMap::new();
    for line in raw.lines() {
        let cols: Vec<&str> = line.split(':').collect();
        if cols.len() < 3 {
            continue;
        }
        if let Ok(uid) = cols[2].parse::<u32>() {
            out.entry(uid).or_insert_with(|| cols[0].to_string());
        }
    }
    out
}

fn parse_passwd_homes(raw: &str) -> Vec<(String, String)> {
    let mut out = Vec::new();
    for line in raw.lines() {
        let cols: Vec<&str> = line.split(':').collect();
        if cols.len() < 6 {
            continue;
        }
        let user = cols[0].trim();
        let home = cols[5].trim().trim_end_matches('/');
        if user.is_empty() || home.is_empty() {
            continue;
        }
        if home == "/root" || home.starts_with("/home/") {
            out.push((user.to_string(), home.to_string()));
        }
    }
    out
}

fn is_ident(key: &str) -> bool {
    let mut chars = key.chars();
    match chars.next() {
        Some(c) if c.is_ascii_alphabetic() || c == '_' => {}
        _ => return false,
    }
    chars.all(|c| c.is_ascii_alphanumeric() || c == '_')
}

fn unquote(value: &str) -> String {
    let v = value.trim();
    if v.len() >= 2 {
        let bytes = v.as_bytes();
        let first = bytes[0];
        let last = bytes[v.len() - 1];
        if (first == b'"' && last == b'"') || (first == b'\'' && last == b'\'') {
            return v[1..v.len() - 1].to_string();
        }
    }
    v.to_string()
}

fn parse_assignment_line(line: &str, allow_export: bool) -> Option<(String, String)> {
    let trimmed = line.trim();
    if trimmed.is_empty() || trimmed.starts_with('#') {
        return None;
    }
    let mut rest = trimmed;
    if allow_export {
        for prefix in ["export ", "declare -x ", "typeset -x "] {
            if let Some(after) = rest.strip_prefix(prefix) {
                rest = after.trim_start();
                break;
            }
        }
    }
    let (key, value) = rest.split_once('=')?;
    let key = key.trim();
    if !is_ident(key) {
        return None;
    }
    Some((key.to_string(), unquote(value)))
}

fn parse_env_variables(kind: &str, raw: &str) -> BTreeMap<String, String> {
    let mut out = BTreeMap::new();
    match kind {
        "shell" => {
            for line in raw.lines() {
                if let Some((k, v)) = parse_assignment_line(line, true) {
                    out.insert(k, v);
                }
            }
        }
        "pam_environment" => {
            for line in raw.lines() {
                let trimmed = line.trim();
                if trimmed.is_empty() || trimmed.starts_with('#') {
                    continue;
                }
                if let Some((k, v)) = parse_assignment_line(trimmed, true) {
                    out.insert(k, v);
                    continue;
                }
                if let Some((k, v)) = trimmed.split_once(char::is_whitespace) {
                    let key = k.trim();
                    if is_ident(key) {
                        out.insert(key.to_string(), v.trim().to_string());
                    }
                }
            }
        }
        _ => {
            for line in raw.lines() {
                if let Some((k, v)) = parse_assignment_line(line, false) {
                    out.insert(k, v);
                }
            }
        }
    }
    out
}

fn json_str_len(s: &str) -> usize {
    serde_json::to_string(s)
        .map(|v| v.len())
        .unwrap_or(s.len() + 2)
}

/// truncate_env keeps variables in sorted key order until their exact
/// serialized size would exceed `budget` (excluding the surrounding
/// braces). Returns the kept map and the number omitted.
fn truncate_env(env: BTreeMap<String, String>, budget: usize) -> (BTreeMap<String, String>, usize) {
    let mut kept = BTreeMap::new();
    let mut used = 0usize;
    let mut omitted = 0usize;
    for (k, v) in env {
        let entry_len = json_str_len(&k) + 1 + json_str_len(&v) + usize::from(!kept.is_empty());
        if used + entry_len > budget {
            omitted += 1;
            continue;
        }
        used += entry_len;
        kept.insert(k, v);
    }
    (kept, omitted)
}

// ---------- process collection ----------
//
// A process that does not fit a page is split across pages (#521): the
// page carries as much of its command line and environment as fits and
// ends with a `continuation` naming where the rest starts. The server
// sends the continuation back with the next request and joins the
// chunks into one process. Each page re-reads the process, so the
// continuation carries the process's start time and a digest of its
// command line and environment: a process that exited, a pid reused by
// another process, or a command line rewritten in between ends the
// sequence instead of stitching two different things together.

#[cfg(target_arch = "wasm32")]
fn list_pids() -> Vec<u32> {
    let mut pids: Vec<u32> = list_entries("/proc", MAX_PROC_ENTRIES)
        .unwrap_or_default()
        .into_iter()
        .filter(|e| e.is_dir)
        .filter_map(|e| e.name.parse::<u32>().ok())
        .collect();
    pids.sort_unstable();
    pids.dedup();
    pids
}

#[cfg(target_arch = "wasm32")]
fn read_agent_pid() -> u32 {
    fs_readlink("/proc/self")
        .and_then(|t| t.trim().parse::<u32>().ok())
        .unwrap_or(0)
}

#[cfg(target_arch = "wasm32")]
fn read_process(pid: u32, users: &BTreeMap<u32, String>, boot_time: u64) -> ProcessEnv {
    let base = format!("/proc/{pid}");
    let status = parse_status(&fs_read_opt(&format!("{base}/status")).unwrap_or_default());
    let name = if status.name.is_empty() {
        fs_read_opt(&format!("{base}/comm"))
            .map(|s| s.trim().to_string())
            .unwrap_or_default()
    } else {
        status.name.clone()
    };
    let cmdline = split_nul_list(&fs_read_opt(&format!("{base}/cmdline")).unwrap_or_default());
    let executable = fs_readlink(&format!("{base}/exe")).unwrap_or_default();
    let cwd = fs_readlink(&format!("{base}/cwd")).unwrap_or_default();
    let stat = fs_read_opt(&format!("{base}/stat")).unwrap_or_default();
    let (environment, environment_error) = match fs_read(&format!("{base}/environ")) {
        Ok(raw) => (parse_environ(&raw), String::new()),
        Err(err) => (BTreeMap::new(), truncate_error(err)),
    };
    ProcessEnv {
        pid,
        ppid: status.ppid,
        uid: status.uid,
        gid: status.gid,
        user: users.get(&status.uid).cloned().unwrap_or_default(),
        name,
        cmdline,
        executable,
        cwd,
        started_at_unix: started_at_unix(&stat, boot_time),
        environment,
        environment_error,
        start_ticks: parse_starttime_ticks(&stat).unwrap_or(0),
        ..Default::default()
    }
}

/// cut_json_str returns the longest prefix of `s`, on a char boundary,
/// whose JSON string encoding takes at most `budget` bytes.
fn cut_json_str(s: &str, budget: usize) -> String {
    let mut end = budget.saturating_sub(2).min(s.len());
    loop {
        while end > 0 && !s.is_char_boundary(end) {
            end -= 1;
        }
        if end == 0 {
            return String::new();
        }
        let len = json_str_len(&s[..end]);
        if len <= budget {
            return s[..end].to_string();
        }
        // Every input byte encodes to at least one output byte, so
        // dropping the overshoot always shrinks the encoding. When the
        // overshoot is the larger (escapes take up to six bytes), scale
        // the prefix down instead of dropping it all.
        let over = len - budget;
        end = if over < end {
            end - over
        } else {
            end * budget / len
        };
    }
}

fn fnv1a(mut hash: u64, bytes: &[u8]) -> u64 {
    for b in bytes {
        hash ^= u64::from(*b);
        hash = hash.wrapping_mul(0x0100_0000_01b3);
    }
    hash
}

/// process_digest fingerprints a process's command line and
/// environment, so a continuation is refused if either changed.
fn process_digest(item: &ProcessEnv) -> String {
    let mut h = 0xcbf2_9ce4_8422_2325u64;
    for arg in &item.cmdline {
        h = fnv1a(fnv1a(h, arg.as_bytes()), &[0]);
    }
    h = fnv1a(h, &[1]);
    for (k, v) in &item.environment {
        h = fnv1a(
            fnv1a(fnv1a(fnv1a(h, k.as_bytes()), b"="), v.as_bytes()),
            &[0],
        );
    }
    format!("{h:016x}")
}

/// Pos is a place in a process's command line and environment: `index`
/// is the argument, or the variable in sorted key order, and `offset`
/// the byte in it (in a variable's value) where the next chunk starts.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
struct Pos {
    env: bool,
    index: usize,
    offset: usize,
}

const START: Pos = Pos {
    env: false,
    index: 0,
    offset: 0,
};

fn continuation(item: &ProcessEnv, pos: Pos) -> Continuation {
    Continuation {
        pid: item.pid,
        start_ticks: item.start_ticks,
        digest: process_digest(item),
        field: if pos.env {
            FIELD_ENVIRONMENT
        } else {
            FIELD_CMDLINE
        }
        .to_string(),
        index: pos.index,
        offset: pos.offset,
    }
}

/// resume_pos checks that `c` continues `item` (the same process, with
/// the same command line and environment) and returns where.
fn resume_pos(item: &ProcessEnv, c: &Continuation) -> Result<Pos, &'static str> {
    if item.start_ticks == 0 || item.start_ticks != c.start_ticks {
        return Err("exited or its pid was reused between pages");
    }
    if process_digest(item) != c.digest {
        return Err("its command line or environment changed between pages");
    }
    let text = match c.field.as_str() {
        FIELD_CMDLINE => item.cmdline.get(c.index),
        FIELD_ENVIRONMENT => item.environment.values().nth(c.index),
        _ => None,
    };
    match text {
        Some(t) if t.is_char_boundary(c.offset) => Ok(Pos {
            env: c.field == FIELD_ENVIRONMENT,
            index: c.index,
            offset: c.offset,
        }),
        _ => Err("the page cursor does not match it"),
    }
}

/// chunk_head is the process without its command line and environment.
/// A continued chunk carries only the pid: the first chunk had the rest.
fn chunk_head(item: &ProcessEnv, continued: bool) -> ProcessEnv {
    if continued {
        return ProcessEnv {
            pid: item.pid,
            continued: true,
            ..Default::default()
        };
    }
    ProcessEnv {
        pid: item.pid,
        ppid: item.ppid,
        uid: item.uid,
        gid: item.gid,
        user: item.user.clone(),
        name: item.name.clone(),
        executable: item.executable.clone(),
        cwd: item.cwd.clone(),
        started_at_unix: item.started_at_unix,
        environment_error: item.environment_error.clone(),
        ..Default::default()
    }
}

/// piece is the part of `rest` whose JSON fits `room` bytes, and
/// whether that is all of it.
fn piece(rest: &str, room: usize) -> (String, bool) {
    if json_str_len(rest) <= room {
        (rest.to_string(), true)
    } else {
        (cut_json_str(rest, room), false)
    }
}

/// Filler moves a process's command line and environment into a chunk
/// until `budget` bytes of JSON members are used.
struct Filler<'a> {
    out: &'a mut ProcessEnv,
    used: usize,
    budget: usize,
    /// Variables whose name alone takes more JSON than this never fit a
    /// page; they are omitted and counted.
    max_key: usize,
}

impl Filler<'_> {
    /// args copies arguments from `pos`; returns where the next chunk
    /// starts, or None when the command line is complete.
    fn args(&mut self, args: &[String], pos: Pos) -> Option<Pos> {
        for (i, arg) in args.iter().enumerate().skip(pos.index) {
            let start = if i == pos.index { pos.offset } else { 0 };
            let sep = usize::from(!self.out.cmdline.is_empty());
            let room = self.budget.saturating_sub(self.used + sep);
            let (text, whole) = piece(&arg[start..], room);
            if !whole && text.is_empty() {
                return Some(Pos {
                    env: false,
                    index: i,
                    offset: start,
                });
            }
            let len = text.len();
            self.used += json_str_len(&text) + sep;
            self.out.cmdline.push(text);
            if !whole {
                return Some(Pos {
                    env: false,
                    index: i,
                    offset: start + len,
                });
            }
        }
        None
    }

    /// vars copies variables from `pos`, like args.
    fn vars(&mut self, env: &BTreeMap<String, String>, pos: Pos) -> Option<Pos> {
        for (i, (key, value)) in env.iter().enumerate().skip(pos.index) {
            let key_len = json_str_len(key) + 1;
            if key_len > self.max_key {
                self.out.omitted_variables += 1;
                self.out.environment_truncated = true;
                continue;
            }
            let start = if i == pos.index { pos.offset } else { 0 };
            let sep = usize::from(!self.out.environment.is_empty());
            let room = self.budget.saturating_sub(self.used + sep + key_len);
            let (text, whole) = piece(&value[start..], room);
            if !whole && text.is_empty() {
                return Some(Pos {
                    env: true,
                    index: i,
                    offset: start,
                });
            }
            let len = text.len();
            self.used += key_len + json_str_len(&text) + sep;
            self.out.environment.insert(key.clone(), text);
            if !whole {
                return Some(Pos {
                    env: true,
                    index: i,
                    offset: start + len,
                });
            }
        }
        None
    }
}

/// Chunk is the part of a process one page carries: the item, its
/// serialized size, and where the next chunk starts (None: complete).
struct Chunk {
    item: ProcessEnv,
    size: usize,
    next: Option<Pos>,
}

/// build_chunk takes what fits `remaining` bytes of `item` from `pos`.
/// None when not even the metadata fits.
fn build_chunk(
    item: &ProcessEnv,
    pos: Pos,
    continued: bool,
    remaining: usize,
    max_key: usize,
) -> Option<Chunk> {
    let mut out = chunk_head(item, continued);
    let head = serde_json::to_string(&out).ok()?.len() + 1;
    // FLAG_RESERVE leaves room for the omitted count and flags the
    // filler may set.
    let budget = remaining.checked_sub(head + FLAG_RESERVE)?;
    let mut fill = Filler {
        out: &mut out,
        used: 0,
        budget,
        max_key,
    };
    let next = if pos.env {
        fill.vars(&item.environment, pos)
    } else {
        let env_start = Pos { env: true, ..START };
        fill.args(&item.cmdline, pos)
            .or_else(|| fill.vars(&item.environment, env_start))
    };
    let size = serde_json::to_string(&out).ok()?.len() + 1;
    (size <= remaining).then_some(Chunk {
        item: out,
        size,
        next,
    })
}

enum Placed {
    /// The process (or its last chunk) is on the page.
    Done,
    /// A chunk is on the page and the rest starts at the continuation.
    Split(Continuation),
    /// The page is full: the process starts the next page.
    Full,
    /// Not even its metadata fits an empty page: skip it.
    Skipped,
}

#[derive(Default)]
struct ProcessPage {
    processes: Vec<ProcessEnv>,
    next_after_pid: u32,
    done: bool,
    truncated: bool,
    errors: Vec<String>,
    continuation: Option<Continuation>,
    bytes_used: usize,
    max_bytes: usize,
}

impl ProcessPage {
    fn note(&mut self, msg: String) {
        if self.errors.len() < MAX_PAGE_NOTES {
            self.bytes_used += json_str_len(&msg) + 1;
            self.errors.push(msg);
        }
    }

    /// empty_room is what one item may take on an empty page.
    fn empty_room(&self) -> usize {
        self.max_bytes.saturating_sub(PAGE_OVERHEAD + NOTE_RESERVE)
    }

    fn push(&mut self, item: ProcessEnv, size: usize) {
        if item.omitted_variables > 0 && item.environment_truncated {
            self.note(format!(
                "pid {}: {} variables omitted, their names do not fit a collection page",
                item.pid, item.omitted_variables
            ));
        }
        self.truncated |= item.environment_truncated;
        self.processes.push(item);
        self.bytes_used += size;
    }

    /// place puts `item` on the page from `pos`: whole when it fits,
    /// else split, starting it on the next page if it fits an empty one.
    fn place(&mut self, item: &ProcessEnv, pos: Pos, continued: bool) -> Placed {
        let remaining = self
            .max_bytes
            .saturating_sub(self.bytes_used + NOTE_RESERVE);
        let first = self.processes.is_empty();
        if !continued {
            let size = serde_json::to_string(item).map_or(usize::MAX, |s| s.len() + 1);
            if size <= remaining {
                self.push(item.clone(), size);
                return Placed::Done;
            }
            if !first && (size <= self.empty_room() || remaining < MIN_CHUNK) {
                return Placed::Full;
            }
        }
        match build_chunk(item, pos, continued, remaining, self.empty_room() / 2) {
            Some(chunk) => {
                self.push(chunk.item, chunk.size);
                match chunk.next {
                    Some(next) => Placed::Split(continuation(item, next)),
                    None => Placed::Done,
                }
            }
            None if first => Placed::Skipped,
            None => Placed::Full,
        }
    }

    /// resume carries on with the process `c` names; returns true when
    /// the page ends inside it again.
    fn resume(&mut self, c: &Continuation, read: &mut impl FnMut(u32) -> ProcessEnv) -> bool {
        let item = read(c.pid);
        let placed = match resume_pos(&item, c) {
            Ok(pos) => self.place(&item, pos, true),
            Err(why) => {
                self.truncated = true;
                self.note(format!(
                    "pid {}: {why}; kept what earlier pages collected",
                    c.pid
                ));
                return false;
            }
        };
        self.settle(c.pid, placed)
    }

    /// settle records where `pid` was placed; returns true when the page
    /// must end (full, or ending inside the process).
    fn settle(&mut self, pid: u32, placed: Placed) -> bool {
        match placed {
            Placed::Done => {}
            Placed::Full => return true,
            Placed::Split(c) => {
                self.continuation = Some(c);
                self.next_after_pid = pid;
                return true;
            }
            Placed::Skipped => {
                self.truncated = true;
                self.note(format!(
                    "pid {pid}: skipped, its metadata does not fit a collection page"
                ));
            }
        }
        self.next_after_pid = pid;
        false
    }
}

/// fill_process_page pages `pids` (sorted) after `after_pid`, or
/// resumes the process `cont` names, within `max_items` and
/// `max_bytes`, reading each process with `read`.
fn fill_process_page(
    pids: &[u32],
    after_pid: u32,
    cont: Option<&Continuation>,
    max_items: usize,
    max_bytes: usize,
    mut read: impl FnMut(u32) -> ProcessEnv,
) -> ProcessPage {
    let after = cont.map_or(after_pid, |c| c.pid);
    let mut page = ProcessPage {
        next_after_pid: after,
        bytes_used: PAGE_OVERHEAD,
        max_bytes,
        ..Default::default()
    };
    if let Some(c) = cont {
        if page.resume(c, &mut read) {
            return page;
        }
    }
    let mut idx = pids.partition_point(|&p| p <= after);
    while idx < pids.len() && page.processes.len() < max_items {
        let pid = pids[idx];
        let item = read(pid);
        let placed = page.place(&item, START, false);
        let split = matches!(placed, Placed::Split(_));
        if page.settle(pid, placed) {
            if split {
                return page;
            }
            break;
        }
        idx += 1;
    }
    page.done = idx >= pids.len();
    page
}

#[cfg(target_arch = "wasm32")]
fn collect_process_page(req: CollectEnvRequest) -> CollectEnvResponse {
    let max_items = clamp_items(req.max_items, MAX_PROCESS_ITEMS);
    let max_bytes = clamp_bytes(req.max_bytes);
    let pids = list_pids();
    let users = parse_passwd_users(&fs_read_opt("/etc/passwd").unwrap_or_default());
    let boot_time = parse_boot_time(&fs_read_opt("/proc/stat").unwrap_or_default());
    let page = fill_process_page(
        &pids,
        req.after_pid,
        req.continuation.as_ref(),
        max_items,
        max_bytes,
        |pid| read_process(pid, &users, boot_time),
    );
    CollectEnvResponse {
        processes: page.processes,
        next_after_pid: page.next_after_pid,
        done: page.done,
        truncated: page.truncated,
        agent_pid: read_agent_pid(),
        errors: page.errors,
        continuation: page.continuation,
    }
}

// ---------- environment file collection ----------

fn push_target(map: &mut BTreeMap<String, (String, String)>, path: String, kind: &str, user: &str) {
    map.entry(path)
        .or_insert_with(|| (kind.to_string(), user.to_string()));
}

fn add_static_targets(targets: &mut BTreeMap<String, (String, String)>) {
    push_target(targets, "/etc/environment".to_string(), "environment", "");
    for path in [
        "/etc/profile",
        "/etc/bash.bashrc",
        "/etc/zshenv",
        "/etc/zprofile",
        "/etc/zshrc",
        "/etc/zlogin",
        "/etc/zsh/zshenv",
        "/etc/zsh/zprofile",
        "/etc/zsh/zshrc",
        "/etc/zsh/zlogin",
    ] {
        push_target(targets, path.to_string(), "shell", "");
    }
}

#[cfg(target_arch = "wasm32")]
fn add_dir_targets(
    targets: &mut BTreeMap<String, (String, String)>,
    dir: &str,
    suffix: &str,
    kind: &str,
    user: &str,
) {
    let mut entries = list_entries(dir, MAX_DIR_ENTRIES).unwrap_or_default();
    entries.sort_by(|a, b| a.name.cmp(&b.name));
    for entry in entries {
        if entry.is_dir || !entry.name.ends_with(suffix) {
            continue;
        }
        if entry.name.starts_with('.') {
            continue;
        }
        push_target(targets, format!("{dir}/{}", entry.name), kind, user);
    }
}

#[cfg(target_arch = "wasm32")]
fn add_home_for_targets(targets: &mut BTreeMap<String, (String, String)>, home: &str, user: &str) {
    for (rel, kind) in [
        (".profile", "shell"),
        (".bash_profile", "shell"),
        (".bash_login", "shell"),
        (".bashrc", "shell"),
        (".zshenv", "shell"),
        (".zprofile", "shell"),
        (".zshrc", "shell"),
        (".zlogin", "shell"),
        (".pam_environment", "pam_environment"),
    ] {
        push_target(targets, format!("{home}/{rel}"), kind, user);
    }
    add_dir_targets(
        targets,
        &format!("{home}/.config/environment.d"),
        ".conf",
        "environment_d",
        user,
    );
}

#[cfg(target_arch = "wasm32")]
fn env_file_targets() -> Vec<(String, String, String)> {
    let mut targets: BTreeMap<String, (String, String)> = BTreeMap::new();
    add_static_targets(&mut targets);
    add_dir_targets(
        &mut targets,
        "/etc/environment.d",
        ".conf",
        "environment_d",
        "",
    );
    add_dir_targets(&mut targets, "/etc/profile.d", ".sh", "shell", "");

    let passwd = fs_read_opt("/etc/passwd").unwrap_or_default();
    let mut homes: BTreeMap<String, String> = BTreeMap::new();
    for (user, home) in parse_passwd_homes(&passwd) {
        homes.insert(home, user);
    }
    homes
        .entry("/root".to_string())
        .or_insert_with(|| "root".to_string());
    if let Ok(entries) = list_entries("/home", MAX_DIR_ENTRIES) {
        for entry in entries {
            if !entry.is_dir || entry.name.starts_with('.') {
                continue;
            }
            let home = format!("/home/{}", entry.name);
            homes.entry(home).or_insert_with(|| entry.name.clone());
        }
    }
    for (home, user) in homes {
        add_home_for_targets(&mut targets, &home, &user);
    }
    targets
        .into_iter()
        .map(|(path, (kind, user))| (path, kind, user))
        .collect()
}

fn fit_env_file(mut file: EnvFile, remaining: usize) -> Option<(EnvFile, usize, bool)> {
    let vars = std::mem::take(&mut file.variables);
    let base = serde_json::to_string(&file).ok()?.len() + 1;
    if base > remaining {
        return None;
    }
    let budget = remaining - base + 2;
    let (kept, omitted) = truncate_env(vars, budget);
    file.variables = kept;
    file.omitted_variables = omitted;
    file.truncated = omitted > 0;
    let size = serde_json::to_string(&file).ok()?.len() + 1;
    if size > remaining {
        return None;
    }
    Some((file, size, omitted > 0))
}

#[cfg(target_arch = "wasm32")]
fn collect_env_files_page(req: CollectEnvFilesRequest) -> CollectEnvFilesResponse {
    let max_items = clamp_items(req.max_items, MAX_FILE_ITEMS);
    let max_bytes = clamp_bytes(req.max_bytes);
    let targets = env_file_targets();
    let total = targets.len();
    let mut files = Vec::new();
    let mut bytes_used = 64usize;
    let mut idx = req.offset.min(total);
    while idx < total && files.len() < max_items {
        let (path, kind, user) = &targets[idx];
        let Some(raw) = fs_read_opt(path) else {
            idx += 1;
            continue;
        };
        let file = EnvFile {
            path: path.clone(),
            kind: kind.clone(),
            user: user.clone(),
            variables: parse_env_variables(kind, &raw),
            truncated: false,
            omitted_variables: 0,
        };
        let remaining = max_bytes.saturating_sub(bytes_used);
        match fit_env_file(file, remaining) {
            Some((file, size, _)) => {
                files.push(file);
                bytes_used += size;
                idx += 1;
            }
            None => break,
        }
    }
    let done = idx >= total;
    CollectEnvFilesResponse {
        files,
        next_offset: idx,
        total,
        done,
    }
}

// ---------- entry points ----------

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn collect_env(req: Json<CollectEnvRequest>) -> FnResult<String> {
    let resp = collect_process_page(req.0);
    Ok(serde_json::to_string(&resp)?)
}

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn collect_env_files(req: Json<CollectEnvFilesRequest>) -> FnResult<String> {
    let resp = collect_env_files_page(req.0);
    Ok(serde_json::to_string(&resp)?)
}

// ============================================================
// Pure-function unit tests
// ============================================================
#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parse_environ_splits_nul_and_keeps_equals() {
        let env = parse_environ("PATH=/usr/bin:/bin\0TOKEN=a=b=c\0EMPTY=\0\0");
        assert_eq!(env.get("PATH").map(String::as_str), Some("/usr/bin:/bin"));
        assert_eq!(env.get("TOKEN").map(String::as_str), Some("a=b=c"));
        assert_eq!(env.get("EMPTY").map(String::as_str), Some(""));
        assert_eq!(env.len(), 3);
    }

    #[test]
    fn parse_environ_ignores_malformed_entries() {
        let env = parse_environ("NOEQUALS\0=value\0OK=1\0");
        assert_eq!(env.len(), 1);
        assert_eq!(env.get("OK").map(String::as_str), Some("1"));
    }

    #[test]
    fn split_nul_list_drops_empty_items() {
        assert_eq!(
            split_nul_list("/usr/bin/bash\0-c\0echo hi\0\0"),
            vec!["/usr/bin/bash", "-c", "echo hi"]
        );
    }

    #[test]
    fn parse_status_reads_name_ppid_uid_gid() {
        let raw = "Name:\tsshd\nState:\tS\nPPid:\t1\nUid:\t0\t0\t0\t0\nGid:\t0\t0\t0\t0\n";
        let info = parse_status(raw);
        assert_eq!(info.name, "sshd");
        assert_eq!(info.ppid, 1);
        assert_eq!(info.uid, 0);
        assert_eq!(info.gid, 0);
    }

    #[test]
    fn parse_starttime_handles_comm_with_spaces_and_parens() {
        let raw = "42 (my (weird) proc) S 1 42 42 0 -1 4194304 0 0 0 0 0 0 0 0 20 0 1 0 12345 0 0";
        assert_eq!(parse_starttime_ticks(raw), Some(12345));
        assert_eq!(started_at_unix(raw, 1_700_000_000), 1_700_000_123);
    }

    #[test]
    fn parse_boot_time_reads_btime_line() {
        let raw = "cpu  1 2 3\nbtime 1700000000\nprocesses 100\n";
        assert_eq!(parse_boot_time(raw), 1_700_000_000);
    }

    #[test]
    fn parse_passwd_builds_uid_and_home_maps() {
        let raw = "root:x:0:0:root:/root:/bin/bash\nnix:x:999:999:nix:/nonexistent:/bin/false\nalice:x:1000:1000:a:/home/alice:/bin/zsh\n";
        let users = parse_passwd_users(raw);
        assert_eq!(users.get(&0).map(String::as_str), Some("root"));
        assert_eq!(users.get(&1000).map(String::as_str), Some("alice"));
        let homes = parse_passwd_homes(raw);
        assert_eq!(
            homes,
            vec![
                ("root".to_string(), "/root".to_string()),
                ("alice".to_string(), "/home/alice".to_string()),
            ]
        );
    }

    #[test]
    fn parse_assignments_for_environment_and_shell() {
        let envfile = "PATH=\"/usr/local/bin:/usr/bin\"\n# comment\nHOME=/root\nNOT VALID\n";
        let env = parse_env_variables("environment", envfile);
        assert_eq!(
            env.get("PATH").map(String::as_str),
            Some("/usr/local/bin:/usr/bin")
        );
        assert_eq!(env.get("HOME").map(String::as_str), Some("/root"));
        assert_eq!(env.len(), 2);

        let shell = "export FOO=bar\nexport BAZ='qux'\nplain=1\nif true; then\n  export NO=2\n";
        let vars = parse_env_variables("shell", shell);
        assert_eq!(vars.get("FOO").map(String::as_str), Some("bar"));
        assert_eq!(vars.get("BAZ").map(String::as_str), Some("qux"));
        assert_eq!(vars.get("plain").map(String::as_str), Some("1"));
        assert_eq!(vars.get("NO").map(String::as_str), Some("2"));
    }

    #[test]
    fn truncate_env_keeps_prefix_and_counts_omitted() {
        let mut env = BTreeMap::new();
        env.insert("A".to_string(), "1".to_string());
        env.insert("B".to_string(), "2".to_string());
        env.insert("C".to_string(), "3".to_string());
        let first_len = json_str_len("A") + 1 + json_str_len("1");
        let (kept, omitted) = truncate_env(env.clone(), first_len);
        assert_eq!(kept.len(), 1);
        assert!(kept.contains_key("A"));
        assert_eq!(omitted, 2);

        let (all, omitted_all) = truncate_env(env, 1024);
        assert_eq!(all.len(), 3);
        assert_eq!(omitted_all, 0);
    }

    fn proc_with(pid: u32, cmdline: Vec<String>, env_vars: usize) -> ProcessEnv {
        let mut env = BTreeMap::new();
        for i in 0..env_vars {
            env.insert(format!("VAR_{i:04}"), "v".repeat(40));
        }
        ProcessEnv {
            pid,
            name: format!("p{pid}"),
            cmdline,
            executable: "/usr/bin/sleep".to_string(),
            environment: env,
            start_ticks: u64::from(pid) * 100 + 1,
            ..Default::default()
        }
    }

    /// big_proc has a ~2 MB command line of mixed text (multi-byte
    /// characters, quotes, control characters) and a large environment.
    fn big_proc(pid: u32) -> ProcessEnv {
        let unit = "aé\"\\\u{1}😀z/";
        let mut args = vec!["java".to_string()];
        for i in 0..17 {
            args.push(format!("--a{i}=") + &unit.repeat(125_000 / unit.len()));
        }
        let mut p = proc_with(pid, args, 300);
        p.environment
            .insert("CLASSPATH".to_string(), "/opt/lib/x.jar:".repeat(8_000));
        p.environment
            .insert("QUOTED".to_string(), "\"\n\u{7}ü".repeat(20_000));
        p
    }

    fn page_json_len(page: &ProcessPage) -> usize {
        let resp = CollectEnvResponse {
            processes: page.processes.clone(),
            next_after_pid: u32::MAX,
            done: page.done,
            truncated: page.truncated,
            agent_pid: u32::MAX,
            errors: page.errors.clone(),
            continuation: page.continuation.clone().map(|mut c| {
                c.pid = u32::MAX;
                c.start_ticks = u64::MAX;
                c.index = usize::MAX;
                c.offset = usize::MAX;
                c
            }),
        };
        serde_json::to_string(&resp).unwrap().len()
    }

    /// join adds a page's processes to `got` the way the server does,
    /// joining a continued chunk onto the process `sent` named.
    fn join(got: &mut Vec<ProcessEnv>, page: &ProcessPage, sent: Option<&Continuation>) {
        for p in &page.processes {
            if !p.continued {
                got.push(p.clone());
                continue;
            }
            let c = sent.expect("continued chunk without a continuation");
            let last = got.last_mut().unwrap();
            assert_eq!(last.pid, p.pid);
            let mut args = p.cmdline.clone();
            if c.field == FIELD_CMDLINE && c.offset > 0 && !args.is_empty() {
                last.cmdline.last_mut().unwrap().push_str(&args.remove(0));
            }
            last.cmdline.extend(args);
            for (k, v) in &p.environment {
                last.environment.entry(k.clone()).or_default().push_str(v);
            }
            last.omitted_variables += p.omitted_variables;
            last.environment_truncated |= p.environment_truncated;
        }
    }

    #[derive(Default)]
    struct Run {
        got: Vec<ProcessEnv>,
        notes: Vec<String>,
        truncated: bool,
        pages: usize,
    }

    /// collect pages through `procs` the way the server does, checking
    /// every page advances and stays within max_bytes. `between` may
    /// change the host after each page.
    fn collect(
        procs: &mut Vec<ProcessEnv>,
        max_items: usize,
        max_bytes: usize,
        mut between: impl FnMut(usize, &mut Vec<ProcessEnv>),
    ) -> Run {
        let (mut after, mut cont, mut run) = (0u32, None::<Continuation>, Run::default());
        for n in 0..10_000 {
            let pids: Vec<u32> = procs.iter().map(|p| p.pid).collect();
            let page =
                fill_process_page(&pids, after, cont.as_ref(), max_items, max_bytes, |pid| {
                    let found = procs.iter().find(|p| p.pid == pid).cloned();
                    found.unwrap_or(ProcessEnv {
                        pid,
                        ..Default::default()
                    })
                });
            let len = page_json_len(&page);
            assert!(len <= max_bytes, "page over budget: {len} > {max_bytes}");
            let advanced =
                page.next_after_pid > after || cont.is_some() || page.continuation.is_some();
            assert!(
                page.done || advanced,
                "page did not advance after pid {after}"
            );
            assert!(page.continuation.is_none() || page.continuation != cont);
            join(&mut run.got, &page, cont.as_ref());
            run.truncated |= page.truncated;
            run.notes.extend(page.errors.iter().cloned());
            run.pages += 1;
            if page.done {
                assert!(page.continuation.is_none(), "a done page continues");
                return run;
            }
            after = page.next_after_pid;
            cont = page.continuation.clone();
            between(n, procs);
        }
        panic!("collection never finished");
    }

    fn assert_same(got: &ProcessEnv, want: &ProcessEnv) {
        assert_eq!(got.pid, want.pid);
        assert_eq!(got.name, want.name);
        assert_eq!(got.executable, want.executable);
        assert!(
            got.cmdline == want.cmdline,
            "pid {}: command line differs",
            got.pid
        );
        assert!(
            got.environment == want.environment,
            "pid {}: environment differs",
            got.pid
        );
        assert!(!got.environment_truncated && got.omitted_variables == 0);
    }

    fn small_procs_around(big: ProcessEnv) -> Vec<ProcessEnv> {
        vec![
            proc_with(10, vec!["init".to_string()], 20),
            big,
            proc_with(30, vec!["bash".to_string()], 20),
            proc_with(40, vec!["sshd".to_string()], 20),
        ]
    }

    #[test]
    fn huge_process_is_split_across_pages_and_nothing_is_lost() {
        let want = small_procs_around(big_proc(20));
        assert!(cmdline_len(&want[1]) > 2_000_000);
        for max_bytes in [DEFAULT_MAX_BYTES, MIN_MAX_BYTES, MAX_MAX_BYTES] {
            let mut procs = want.clone();
            let run = collect(&mut procs, 64, max_bytes, |_, _| {});
            assert_eq!(run.got.len(), want.len(), "max_bytes={max_bytes}");
            for (got, want) in run.got.iter().zip(&want) {
                assert_same(got, want);
            }
            assert!(!run.truncated && run.notes.is_empty(), "{:?}", run.notes);
            assert!(run.pages > 2_000_000 / max_bytes, "{} pages", run.pages);
        }
    }

    fn cmdline_len(p: &ProcessEnv) -> usize {
        p.cmdline.iter().map(|a| a.len() + 1).sum()
    }

    #[test]
    fn many_mixed_processes_always_make_progress() {
        let want: Vec<ProcessEnv> = (1..=60u32)
            .map(|pid| {
                let arg = "q".repeat((pid as usize * 7919) % 40_000);
                let mut p = proc_with(pid, vec![arg], (pid as usize * 13) % 300);
                if pid % 9 == 0 {
                    p.cmdline.push("é".repeat(300_000));
                }
                p
            })
            .collect();
        for max_bytes in [MIN_MAX_BYTES, 50_000, DEFAULT_MAX_BYTES] {
            for max_items in [1, 7, 64] {
                let mut procs = want.clone();
                let run = collect(&mut procs, max_items, max_bytes, |_, _| {});
                assert_eq!(run.got.len(), want.len(), "max_bytes={max_bytes}");
                for (got, want) in run.got.iter().zip(&want) {
                    assert_same(got, want);
                }
            }
        }
    }

    /// A process that does not fit what is left of a page but fits an
    /// empty one starts the next page whole instead of being split.
    #[test]
    fn process_that_fits_an_empty_page_is_not_split() {
        let mut procs = vec![
            proc_with(1, vec!["a".repeat(300_000)], 0),
            proc_with(2, vec!["b".repeat(300_000)], 0),
        ];
        let run = collect(&mut procs, 64, DEFAULT_MAX_BYTES, |_, _| {});
        assert_eq!(run.pages, 2);
        assert_eq!(run.got.len(), 2);
    }

    fn broken_run(change: impl Fn(&mut ProcessEnv)) -> Run {
        let mut procs = small_procs_around(big_proc(20));
        let run = collect(&mut procs, 64, DEFAULT_MAX_BYTES, |n, procs| {
            if n == 0 {
                change(&mut procs[1]);
            }
        });
        let pids: Vec<u32> = run.got.iter().map(|p| p.pid).collect();
        assert_eq!(pids, vec![10, 20, 30, 40]);
        assert!(run.truncated);
        assert_eq!(run.notes.len(), 1, "{:?}", run.notes);
        assert!(cmdline_len(&run.got[1]) < 2_000_000);
        run
    }

    #[test]
    fn process_exiting_mid_sequence_is_reported_and_collection_goes_on() {
        let run = broken_run(|p| {
            *p = ProcessEnv {
                pid: p.pid,
                ..Default::default()
            }
        });
        assert!(
            run.notes[0].starts_with("pid 20: exited or its pid was reused between pages"),
            "{}",
            run.notes[0]
        );
    }

    #[test]
    fn reused_pid_is_not_stitched() {
        let run = broken_run(|p| {
            *p = proc_with(20, vec!["other".repeat(200_000)], 3);
            p.start_ticks += 7;
        });
        assert!(run.notes[0].starts_with("pid 20: exited or its pid was reused"));
        assert!(run.got[1].cmdline.iter().all(|a| !a.contains("other")));
    }

    #[test]
    fn rewritten_cmdline_is_not_stitched() {
        let run = broken_run(|p| p.cmdline[3].replace_range(0..1, "X"));
        assert!(
            run.notes[0].starts_with("pid 20: its command line or environment changed"),
            "{}",
            run.notes[0]
        );
    }

    #[test]
    fn unknown_continuation_is_refused() {
        let procs = small_procs_around(big_proc(20));
        let pids: Vec<u32> = procs.iter().map(|p| p.pid).collect();
        let read = |pid: u32| procs.iter().find(|p| p.pid == pid).cloned().unwrap();
        let good = continuation(
            &procs[1],
            Pos {
                env: false,
                index: 2,
                offset: 1,
            },
        );
        let bad = [
            Continuation {
                field: "argv".to_string(),
                ..good.clone()
            },
            Continuation {
                index: 999,
                ..good.clone()
            },
            // Inside a multi-byte character.
            Continuation {
                offset: 7,
                ..good.clone()
            },
        ];
        for c in bad {
            let page = fill_process_page(&pids, 0, Some(&c), 64, DEFAULT_MAX_BYTES, read);
            assert!(page.truncated && page.continuation.is_none(), "{c:?}");
            assert_eq!(
                page.errors,
                vec![
                    "pid 20: the page cursor does not match it; kept what earlier pages collected"
                ]
            );
            let pids: Vec<u32> = page.processes.iter().map(|p| p.pid).collect();
            assert_eq!(pids, vec![30, 40]);
        }
        let page = fill_process_page(&pids, 0, Some(&good), 64, DEFAULT_MAX_BYTES, read);
        assert!(page.errors.is_empty() && page.processes[0].continued);
    }

    #[test]
    fn process_whose_metadata_cannot_fit_is_skipped_and_reported() {
        let mut bad = proc_with(7, vec!["z".to_string()], 3);
        bad.executable = "/".repeat(MIN_MAX_BYTES * 2);
        let mut procs = vec![
            proc_with(3, vec!["a".to_string()], 3),
            bad,
            proc_with(9, vec!["b".to_string()], 3),
        ];
        let run = collect(&mut procs, 64, MIN_MAX_BYTES, |_, _| {});
        assert_eq!(
            run.got.iter().map(|p| p.pid).collect::<Vec<_>>(),
            vec![3, 9]
        );
        assert!(run.truncated);
        assert_eq!(
            run.notes,
            vec!["pid 7: skipped, its metadata does not fit a collection page".to_string()]
        );
    }

    #[test]
    fn variable_whose_name_cannot_fit_a_page_is_omitted() {
        let mut p = proc_with(5, vec!["x".repeat(30_000)], 3);
        p.environment.insert("K".repeat(10_000), "v".to_string());
        let mut procs = vec![p, proc_with(6, vec!["y".to_string()], 1)];
        let run = collect(&mut procs, 64, MIN_MAX_BYTES, |_, _| {});
        assert_eq!(run.got.len(), 2);
        let got = &run.got[0];
        assert!(got.environment_truncated && got.omitted_variables == 1);
        assert_eq!(got.environment.len(), 3);
        assert_eq!(got.cmdline, procs[0].cmdline);
        assert_eq!(
            run.notes,
            vec![
                "pid 5: 1 variables omitted, their names do not fit a collection page".to_string()
            ]
        );
    }

    #[test]
    fn whole_process_serializes_as_before() {
        let json = serde_json::to_string(&proc_with(1, vec!["a".to_string()], 0)).unwrap();
        assert!(!json.contains("continued") && !json.contains("start_ticks"));
        assert!(!json.contains("cmdline_truncated"));
    }

    #[test]
    fn cut_json_str_respects_escapes_and_char_boundaries() {
        assert_eq!(cut_json_str("abcdef", 5), "abc");
        assert_eq!(cut_json_str("ab", 1), "");
        let quoted = "\"\"\"\"";
        let cut = cut_json_str(quoted, 7);
        assert!(json_str_len(&cut) <= 7);
        assert!(!cut.is_empty() && cut.chars().all(|c| c == '"'));
        let multi = "ééé";
        let cut = cut_json_str(multi, 6);
        assert_eq!(cut, "éé");
        // Escapes larger than the overshoot's prefix (#521).
        assert_eq!(cut_json_str(&"\u{1}".repeat(100), 30), "\u{1}".repeat(4));
        let mixed = "\"\n\u{7}ü".repeat(1000);
        let cut = cut_json_str(&mixed, 5000);
        assert!(json_str_len(&cut) <= 5000 && json_str_len(&cut) > 4990);
    }
}
