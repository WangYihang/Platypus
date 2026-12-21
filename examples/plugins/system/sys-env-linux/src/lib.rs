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
// environment. Oversized environments (per process or per file) are
// truncated only to fit the page budget, and the item says how many
// variables were omitted.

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
}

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
    // Set when the command line alone did not fit an empty page and was
    // cut (#511). Omitted when false so unchanged processes serialize
    // exactly as before.
    #[serde(skip_serializing_if = "is_false")]
    cmdline_truncated: bool,
    executable: String,
    cwd: String,
    started_at_unix: i64,
    environment: BTreeMap<String, String>,
    #[serde(skip_serializing_if = "String::is_empty")]
    environment_error: String,
    environment_truncated: bool,
    omitted_variables: usize,
}

#[derive(Serialize)]
struct CollectEnvResponse {
    processes: Vec<ProcessEnv>,
    next_after_pid: u32,
    done: bool,
    truncated: bool,
    agent_pid: u32,
    // Processes this page cut or skipped, one note each (#511).
    #[serde(skip_serializing_if = "Vec::is_empty")]
    errors: Vec<String>,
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
// Bytes fit_process_item keeps back for the truncation flags.
const FLAG_RESERVE: usize = 80;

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
        cmdline_truncated: false,
        executable,
        cwd,
        started_at_unix: started_at_unix(&stat, boot_time),
        environment,
        environment_error,
        environment_truncated: false,
        omitted_variables: 0,
    }
}

fn fit_process_item(mut item: ProcessEnv, remaining: usize) -> Option<(ProcessEnv, usize, bool)> {
    let env = std::mem::take(&mut item.environment);
    let base = serde_json::to_string(&item).ok()?.len() + 1;
    if base > remaining {
        return None;
    }
    // The empty map in `base` already counts "{}"; entries add their
    // serialized members on top of that, so allow remaining-base+2
    // bytes of members. Keep a small reserve for the truncation flags
    // and the omitted count so the final size can never exceed
    // `remaining` once we've decided to include this item.
    let budget = (remaining - base + 2).saturating_sub(FLAG_RESERVE);
    let (kept, omitted) = truncate_env(env, budget);
    item.environment = kept;
    item.omitted_variables = omitted;
    item.environment_truncated = omitted > 0;
    let size = serde_json::to_string(&item).ok()?.len() + 1;
    if size > remaining {
        return None;
    }
    let truncated = omitted > 0 || item.cmdline_truncated;
    Some((item, size, truncated))
}

/// metadata_len is the serialized size of `item` without its
/// environment: what has to fit before any variable can.
fn metadata_len(item: &mut ProcessEnv) -> usize {
    let env = std::mem::take(&mut item.environment);
    let len = serde_json::to_string(&*item)
        .map(|s| s.len())
        .unwrap_or(usize::MAX)
        + 1;
    item.environment = env;
    len
}

fn env_members_len(env: &BTreeMap<String, String>) -> usize {
    serde_json::to_string(env).map(|s| s.len()).unwrap_or(2) - 2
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
        // dropping the overshoot always shrinks the encoding.
        end -= len - budget;
    }
}

/// cut_args keeps the leading arguments whose JSON members fit
/// `budget` bytes, cutting the first one that does not.
fn cut_args(args: Vec<String>, budget: usize) -> Vec<String> {
    let mut out = Vec::new();
    let mut used = 0usize;
    for arg in args {
        let sep = usize::from(!out.is_empty());
        let len = json_str_len(&arg) + sep;
        if used + len <= budget {
            used += len;
            out.push(arg);
            continue;
        }
        let cut = cut_json_str(&arg, budget.saturating_sub(used + sep));
        if !cut.is_empty() {
            out.push(cut);
        }
        break;
    }
    out
}

/// shrink_cmdline cuts the command line of a process whose metadata
/// does not fit `remaining` on its own (#511), leaving the environment
/// at least half of what is left. Returns false when even an empty
/// command line does not fit.
fn shrink_cmdline(item: &mut ProcessEnv, remaining: usize) -> bool {
    let args = std::mem::take(&mut item.cmdline);
    item.cmdline_truncated = true;
    let bare = metadata_len(item);
    if bare + FLAG_RESERVE > remaining {
        return false;
    }
    let avail = remaining - bare - FLAG_RESERVE;
    let env_len = env_members_len(&item.environment);
    let budget = (avail / 2).max(avail.saturating_sub(env_len));
    item.cmdline = cut_args(args, budget);
    true
}

fn cmdline_bytes(args: &[String]) -> usize {
    args.iter().map(|a| a.len() + 1).sum()
}

enum Placement {
    /// The (possibly cut) item and its serialized size.
    Item(Box<ProcessEnv>, usize),
    /// The page is full: the process starts the next page.
    Full,
    /// Nothing of it fits even an empty page: skip it.
    Skipped,
}

/// place_process fits one process into `remaining` bytes. Only the
/// first process of a page has its command line cut, or is skipped,
/// so a page always advances and a full page never drops anything.
fn place_process(mut item: ProcessEnv, remaining: usize, first_on_page: bool) -> Placement {
    if metadata_len(&mut item) > remaining {
        if !first_on_page {
            return Placement::Full;
        }
        if !shrink_cmdline(&mut item, remaining) {
            return Placement::Skipped;
        }
    }
    match fit_process_item(item, remaining) {
        Some((item, size, _)) => Placement::Item(Box::new(item), size),
        None if first_on_page => Placement::Skipped,
        None => Placement::Full,
    }
}

#[derive(Default)]
struct ProcessPage {
    processes: Vec<ProcessEnv>,
    next_after_pid: u32,
    done: bool,
    truncated: bool,
    errors: Vec<String>,
    bytes_used: usize,
}

impl ProcessPage {
    fn note(&mut self, msg: String) {
        if self.errors.len() < MAX_PAGE_NOTES {
            self.bytes_used += json_str_len(&msg) + 1;
            self.errors.push(msg);
        }
    }

    fn add(&mut self, pid: u32, item: ProcessEnv, size: usize, full_cmdline: usize) {
        if item.cmdline_truncated {
            let kept = cmdline_bytes(&item.cmdline);
            self.note(format!(
                "pid {pid}: command line cut from {full_cmdline} to {kept} bytes to fit the collection page"
            ));
        }
        self.truncated |= item.cmdline_truncated || item.environment_truncated;
        self.processes.push(item);
        self.bytes_used += size;
    }
}

/// fill_process_page pages `pids` (sorted) after `after_pid` within
/// `max_items` and `max_bytes`, reading each process with `read`.
fn fill_process_page(
    pids: &[u32],
    after_pid: u32,
    max_items: usize,
    max_bytes: usize,
    mut read: impl FnMut(u32) -> ProcessEnv,
) -> ProcessPage {
    let mut page = ProcessPage {
        next_after_pid: after_pid,
        bytes_used: 64,
        ..Default::default()
    };
    let mut idx = pids.partition_point(|&p| p <= after_pid);
    while idx < pids.len() && page.processes.len() < max_items {
        let pid = pids[idx];
        let remaining = max_bytes.saturating_sub(page.bytes_used + NOTE_RESERVE);
        let item = read(pid);
        let full_cmdline = cmdline_bytes(&item.cmdline);
        match place_process(item, remaining, page.processes.is_empty()) {
            Placement::Item(item, size) => page.add(pid, *item, size, full_cmdline),
            Placement::Full => break,
            Placement::Skipped => {
                page.truncated = true;
                page.note(format!(
                    "pid {pid}: skipped, its metadata does not fit a collection page"
                ));
            }
        }
        page.next_after_pid = pid;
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
    let page = fill_process_page(&pids, req.after_pid, max_items, max_bytes, |pid| {
        read_process(pid, &users, boot_time)
    });
    CollectEnvResponse {
        processes: page.processes,
        next_after_pid: page.next_after_pid,
        done: page.done,
        truncated: page.truncated,
        agent_pid: read_agent_pid(),
        errors: page.errors,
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

    #[test]
    fn fit_process_item_truncates_oversized_env_to_budget() {
        let mut env = BTreeMap::new();
        for i in 0..100 {
            env.insert(format!("KEY_{i:03}"), "x".repeat(50));
        }
        let item = ProcessEnv {
            pid: 7,
            name: "test".to_string(),
            environment: env,
            ..Default::default()
        };
        let (fitted, size, trunc) = fit_process_item(item, 2048).unwrap();
        assert!(size <= 2048);
        assert!(trunc);
        assert!(fitted.environment_truncated);
        assert!(fitted.omitted_variables > 0);
        assert!(!fitted.environment.is_empty());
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
            ..Default::default()
        }
    }

    fn page_json_len(page: &ProcessPage) -> usize {
        let resp = CollectEnvResponse {
            processes: page.processes.clone(),
            next_after_pid: page.next_after_pid,
            done: page.done,
            truncated: page.truncated,
            agent_pid: u32::MAX,
            errors: page.errors.clone(),
        };
        serde_json::to_string(&resp).unwrap().len()
    }

    /// collect_all pages through `procs` the way the server does,
    /// checking every page advances and stays within max_bytes.
    fn collect_all(
        procs: &[ProcessEnv],
        max_items: usize,
        max_bytes: usize,
    ) -> (Vec<ProcessEnv>, Vec<String>, bool) {
        let pids: Vec<u32> = procs.iter().map(|p| p.pid).collect();
        let (mut after, mut got, mut notes, mut truncated) = (0u32, Vec::new(), Vec::new(), false);
        for _ in 0..1000 {
            let page = fill_process_page(&pids, after, max_items, max_bytes, |pid| {
                procs.iter().find(|p| p.pid == pid).unwrap().clone()
            });
            assert!(
                page_json_len(&page) <= max_bytes,
                "page over budget: {}",
                page_json_len(&page)
            );
            assert!(
                page.done || page.next_after_pid > after,
                "page did not advance after pid {after}"
            );
            truncated |= page.truncated;
            notes.extend(page.errors.iter().cloned());
            got.extend(page.processes.iter().cloned());
            if page.done {
                return (got, notes, truncated);
            }
            after = page.next_after_pid;
        }
        panic!("collection never finished");
    }

    #[test]
    fn oversized_cmdline_in_the_middle_does_not_stop_collection() {
        let huge = vec!["sleep".to_string(), "9999".to_string(), "a".repeat(500_000)];
        let procs = vec![
            proc_with(10, vec!["init".to_string()], 20),
            proc_with(20, huge, 20),
            proc_with(30, vec!["bash".to_string()], 20),
            proc_with(40, vec!["sshd".to_string()], 20),
        ];
        let (got, notes, truncated) = collect_all(&procs, 64, DEFAULT_MAX_BYTES);
        let pids: Vec<u32> = got.iter().map(|p| p.pid).collect();
        assert_eq!(pids, vec![10, 20, 30, 40]);
        let cut = &got[1];
        assert!(cut.cmdline_truncated);
        assert_eq!(
            &cut.cmdline[..2],
            &["sleep".to_string(), "9999".to_string()]
        );
        assert!(cut.cmdline[2].len() < 500_000 && !cut.cmdline[2].is_empty());
        // The environment keeps at least half the room left.
        assert_eq!(cut.environment.len(), 20);
        assert!(!got[0].cmdline_truncated && !got[2].cmdline_truncated);
        assert!(truncated);
        assert_eq!(notes.len(), 1);
        assert!(
            notes[0].starts_with("pid 20: command line cut from 500012 to "),
            "{}",
            notes[0]
        );
    }

    #[test]
    fn oversized_first_item_on_the_smallest_page_still_fits() {
        let procs = vec![
            proc_with(5, vec!["x".repeat(100_000)], 500),
            proc_with(6, vec!["y".to_string()], 1),
        ];
        let (got, notes, truncated) = collect_all(&procs, 64, MIN_MAX_BYTES);
        assert_eq!(got.len(), 2);
        assert!(got[0].cmdline_truncated && got[0].environment_truncated);
        assert!(
            !got[0].environment.is_empty(),
            "the environment keeps half the page"
        );
        assert!(truncated);
        assert_eq!(notes.len(), 1);
    }

    #[test]
    fn process_whose_metadata_cannot_fit_is_skipped_and_reported() {
        let mut bad = proc_with(7, vec!["z".to_string()], 3);
        bad.executable = "/".repeat(MIN_MAX_BYTES * 2);
        let procs = vec![
            proc_with(3, vec!["a".to_string()], 3),
            bad,
            proc_with(9, vec!["b".to_string()], 3),
        ];
        let (got, notes, truncated) = collect_all(&procs, 64, MIN_MAX_BYTES);
        assert_eq!(got.iter().map(|p| p.pid).collect::<Vec<_>>(), vec![3, 9]);
        assert!(truncated);
        assert_eq!(
            notes,
            vec!["pid 7: skipped, its metadata does not fit a collection page".to_string()]
        );
    }

    #[test]
    fn many_mixed_processes_always_make_progress() {
        let procs: Vec<ProcessEnv> = (1..=60u32)
            .map(|pid| {
                let arg = "q".repeat((pid as usize * 7919) % 40_000);
                proc_with(pid, vec![arg], (pid as usize * 13) % 300)
            })
            .collect();
        for max_bytes in [MIN_MAX_BYTES, 50_000, DEFAULT_MAX_BYTES] {
            let (got, _, _) = collect_all(&procs, 7, max_bytes);
            assert_eq!(got.len(), procs.len(), "max_bytes={max_bytes}");
        }
    }

    #[test]
    fn untruncated_process_serializes_without_the_new_flag() {
        let json = serde_json::to_string(&proc_with(1, vec!["a".to_string()], 0)).unwrap();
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
    }

    #[test]
    fn cut_args_keeps_leading_args_and_cuts_the_next() {
        let args = vec!["java".to_string(), "-cp".to_string(), "x".repeat(100)];
        let got = cut_args(
            args,
            json_str_len("java") + 1 + json_str_len("-cp") + 1 + 12,
        );
        assert_eq!(got[..2], ["java".to_string(), "-cp".to_string()]);
        assert_eq!(got[2], "x".repeat(10));
    }
}
