// sys-env-darwin — environment-variable inventory for macOS.
//
// RPC-equivalent to sys-env-linux (identical JSON wire shapes so the
// server/UI reuse the existing tabs unchanged):
//
//   collect_env        process environment via `ps -eww`, paginated
//                      by after_pid
//   collect_env_files  KEY=VALUE variables parsed out of macOS
//                      environment / startup sources: /etc/paths,
//                      /etc/paths.d/*, /etc/profile + friends, launchd
//                      plist EnvironmentVariables dicts, and per-user
//                      shell rc files under /Users/* and /var/root
//
// macOS has no /proc, so per-process environment comes from
// `/bin/ps`. Reading another user's process environment requires root;
// where ps cannot see a process's environment it is simply absent
// (documented limitation). Nothing is redacted.

// The plugin entry points and host calls only exist on wasm32, so a
// native `cargo test` build sees everything they use as dead code.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code, unused_imports))]

use extism_pdk::*;
use serde::{Deserialize, Serialize};
use std::collections::BTreeMap;

#[cfg(target_arch = "wasm32")]
#[host_fn("platypus")]
extern "ExtismHost" {
    fn host_exec(req: String) -> Json<Envelope>;
    fn host_fs_read(path: String) -> Json<Envelope>;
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

#[derive(Deserialize, Default, Clone)]
struct DirEntryJSON {
    name: String,
    #[serde(default)]
    is_dir: bool,
}

// ---------- wire shapes (identical to sys-env-linux) ----------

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
const DEFAULT_MAX_ITEMS: usize = 64;
const MAX_PROCESS_ITEMS: usize = 256;
const MAX_FILE_ITEMS: usize = 512;
const DEFAULT_MAX_BYTES: usize = 400_000;
const MIN_MAX_BYTES: usize = 16_384;
const MAX_MAX_BYTES: usize = 700_000;
const PS_TIMEOUT_MS: u32 = 15_000;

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

#[derive(Serialize)]
struct ExecRequest {
    command: String,
    args: Vec<String>,
    #[serde(rename = "timeout_ms")]
    timeout_ms: u32,
}

#[derive(Deserialize, Default)]
struct ExecResponse {
    #[serde(default, rename = "exit_code")]
    exit_code: i32,
    #[serde(default)]
    stdout: String,
    #[serde(default)]
    stderr: String,
}

#[cfg(target_arch = "wasm32")]
fn exec_ps(args: &[&str]) -> Result<String, String> {
    let req = ExecRequest {
        command: "/bin/ps".to_string(),
        args: args.iter().map(|s| s.to_string()).collect(),
        timeout_ms: PS_TIMEOUT_MS,
    };
    let body = serde_json::to_string(&req).map_err(|e| e.to_string())?;
    let env: Envelope = unsafe { host_exec(body).map_err(|e| format!("{e:?}"))?.0 };
    if !env.ok {
        return Err(env.error);
    }
    let resp: ExecResponse = serde_json::from_value(env.data).map_err(|e| e.to_string())?;
    if resp.exit_code != 0 {
        return Err(format!(
            "ps exit {}: {}",
            resp.exit_code,
            resp.stderr.trim()
        ));
    }
    Ok(resp.stdout)
}

#[cfg(target_arch = "wasm32")]
fn fs_read_opt(path: &str) -> Option<String> {
    let env: Envelope = unsafe { host_fs_read(path.to_string()).ok()?.0 };
    if !env.ok {
        return None;
    }
    env.data.as_str().map(|s| s.to_string())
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
fn list_entries(path: &str, max_entries: usize) -> Vec<DirEntryJSON> {
    let mut out = Vec::new();
    let mut cursor = String::new();
    for _ in 0..((MAX_DIR_ENTRIES / LISTDIR_PAGE_SIZE) + 2) {
        let limit = LISTDIR_PAGE_SIZE.min(max_entries.saturating_sub(out.len()));
        let req = ListdirPageRequest {
            path,
            cursor: &cursor,
            limit: if limit == 0 { 1 } else { limit },
        };
        let Ok(req_json) = serde_json::to_string(&req) else {
            break;
        };
        let env: Envelope = match unsafe { host_fs_listdir_page(req_json) } {
            Ok(e) => e.0,
            Err(_) => break,
        };
        if !env.ok {
            break;
        }
        let Ok(page) = serde_json::from_value::<ListdirPage>(env.data) else {
            break;
        };
        out.extend(page.entries);
        if out.len() >= max_entries || page.next_cursor.is_empty() {
            out.truncate(max_entries);
            break;
        }
        cursor = page.next_cursor;
    }
    out
}

// ---------- shared pure parsers ----------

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
        let (first, last) = (bytes[0], bytes[v.len() - 1]);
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
        for prefix in ["export ", "declare -x ", "typeset -x ", "setenv "] {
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

fn parse_shell_variables(raw: &str) -> BTreeMap<String, String> {
    let mut out = BTreeMap::new();
    for line in raw.lines() {
        if let Some((k, v)) = parse_assignment_line(line, true) {
            out.insert(k, v);
        }
    }
    out
}

/// parse_paths_file joins the non-blank lines of an /etc/paths-style
/// file (one directory per line) into a synthetic PATH variable.
fn parse_paths_file(raw: &str) -> BTreeMap<String, String> {
    let dirs: Vec<&str> = raw
        .lines()
        .map(|l| l.trim())
        .filter(|l| !l.is_empty() && !l.starts_with('#'))
        .collect();
    let mut out = BTreeMap::new();
    if !dirs.is_empty() {
        out.insert("PATH".to_string(), dirs.join(":"));
    }
    out
}

/// parse_plist_env extracts the <key>NAME</key><string>VALUE</string>
/// pairs inside a launchd plist's EnvironmentVariables <dict>. It is a
/// deliberately small XML scanner: launchd plists are machine-written
/// and flat, so a full XML parser is unnecessary.
fn parse_plist_env(raw: &str) -> BTreeMap<String, String> {
    let mut out = BTreeMap::new();
    let Some(anchor) = raw.find("<key>EnvironmentVariables</key>") else {
        return out;
    };
    let after = &raw[anchor..];
    let Some(dict_start) = after.find("<dict>") else {
        return out;
    };
    let body_start = dict_start + "<dict>".len();
    let Some(dict_end) = after[body_start..].find("</dict>") else {
        return out;
    };
    let body = &after[body_start..body_start + dict_end];
    let mut pending_key: Option<String> = None;
    for raw_tok in body.split('<') {
        let Some((tag, text)) = raw_tok.split_once('>') else {
            continue;
        };
        let text = text.trim();
        match tag.trim() {
            "key" => pending_key = Some(unescape_xml(text)),
            "string" => {
                if let Some(k) = pending_key.take() {
                    out.insert(k, unescape_xml(text));
                }
            }
            _ => {}
        }
    }
    out
}

fn unescape_xml(s: &str) -> String {
    s.replace("&lt;", "<")
        .replace("&gt;", ">")
        .replace("&quot;", "\"")
        .replace("&apos;", "'")
        .replace("&amp;", "&")
}

fn parse_env_file(kind: &str, raw: &str) -> BTreeMap<String, String> {
    match kind {
        "launchd" => parse_plist_env(raw),
        "paths" => parse_paths_file(raw),
        _ => parse_shell_variables(raw),
    }
}

// ---------- ps parsers ----------

#[derive(Default, Clone)]
struct ProcMeta {
    pid: u32,
    ppid: u32,
    uid: u32,
    gid: u32,
    user: String,
    comm: String,
}

/// parse_ps_meta reads `ps -A -o pid=,ppid=,uid=,gid=,user=,comm=`.
/// comm is the final, possibly space-containing, column.
fn parse_ps_meta(raw: &str) -> Vec<ProcMeta> {
    let mut out = Vec::new();
    for line in raw.lines() {
        let mut it = line.split_whitespace();
        let (Some(pid), Some(ppid), Some(uid), Some(gid), Some(user)) =
            (it.next(), it.next(), it.next(), it.next(), it.next())
        else {
            continue;
        };
        let Ok(pid) = pid.parse::<u32>() else {
            continue;
        };
        let comm = it.collect::<Vec<_>>().join(" ");
        out.push(ProcMeta {
            pid,
            ppid: ppid.parse().unwrap_or(0),
            uid: uid.parse().unwrap_or(0),
            gid: gid.parse().unwrap_or(0),
            user: user.to_string(),
            comm,
        });
    }
    out
}

/// parse_pid_rest reads `ps -o pid=,command=` style output: the pid
/// then the remainder of the line verbatim.
fn parse_pid_rest(raw: &str) -> BTreeMap<u32, String> {
    let mut out = BTreeMap::new();
    for line in raw.lines() {
        let trimmed = line.trim_start();
        let Some((pid_str, rest)) = trimmed.split_once(char::is_whitespace) else {
            continue;
        };
        if let Ok(pid) = pid_str.parse::<u32>() {
            out.insert(pid, rest.trim_start().to_string());
        }
    }
    out
}

fn looks_like_env_start(tok: &str) -> bool {
    match tok.split_once('=') {
        Some((k, _)) => !k.is_empty() && is_ident(k),
        None => false,
    }
}

/// tokenize_env splits a space-joined `KEY=VALUE KEY2=VALUE2` string
/// (as `ps -e` renders it) into a map. Tokens that do not start a new
/// variable are appended to the previous value, which recovers values
/// that contained spaces (ps uses no escaping, so this is a best
/// effort — documented in the manifest).
fn tokenize_env(s: &str) -> BTreeMap<String, String> {
    let mut out = BTreeMap::new();
    let mut cur: Option<(String, String)> = None;
    for tok in s.split(' ') {
        if tok.is_empty() {
            continue;
        }
        if looks_like_env_start(tok) {
            if let Some((k, v)) = cur.take() {
                out.insert(k, v);
            }
            let (k, v) = tok.split_once('=').unwrap();
            cur = Some((k.to_string(), v.to_string()));
        } else if let Some((_, v)) = cur.as_mut() {
            v.push(' ');
            v.push_str(tok);
        }
    }
    if let Some((k, v)) = cur {
        out.insert(k, v);
    }
    out
}

/// extract_env recovers the environment from the `-e` command string
/// by stripping the plain argv prefix (same process, same `-ww`
/// rendering) and tokenizing the remainder.
fn extract_env(argv: &str, argv_with_env: &str) -> BTreeMap<String, String> {
    let tail = argv_with_env
        .strip_prefix(argv)
        .map(str::trim_start)
        .unwrap_or(argv_with_env);
    tokenize_env(tail)
}

fn split_argv(argv: &str) -> Vec<String> {
    argv.split_whitespace().map(|s| s.to_string()).collect()
}

// ---------- byte budgeting (shared with sys-env-linux) ----------

fn json_str_len(s: &str) -> usize {
    serde_json::to_string(s)
        .map(|v| v.len())
        .unwrap_or(s.len() + 2)
}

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

fn fit_process_item(mut item: ProcessEnv, remaining: usize) -> Option<(ProcessEnv, usize, bool)> {
    let env = std::mem::take(&mut item.environment);
    let base = serde_json::to_string(&item).ok()?.len() + 1;
    if base > remaining {
        return None;
    }
    let budget = (remaining - base + 2).saturating_sub(80);
    let (kept, omitted) = truncate_env(env, budget);
    item.environment = kept;
    item.omitted_variables = omitted;
    item.environment_truncated = omitted > 0;
    let size = serde_json::to_string(&item).ok()?.len() + 1;
    if size > remaining {
        return None;
    }
    Some((item, size, omitted > 0))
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

// ---------- process collection (wasm only) ----------

#[cfg(target_arch = "wasm32")]
fn build_process(meta: &ProcMeta, argv: &str, argv_env: &str) -> ProcessEnv {
    let cmdline = split_argv(argv);
    let executable = cmdline.first().cloned().unwrap_or_default();
    ProcessEnv {
        pid: meta.pid,
        ppid: meta.ppid,
        uid: meta.uid,
        gid: meta.gid,
        user: meta.user.clone(),
        name: meta.comm.clone(),
        cmdline,
        executable,
        cwd: String::new(),
        started_at_unix: 0,
        environment: extract_env(argv, argv_env),
        environment_error: String::new(),
        environment_truncated: false,
        omitted_variables: 0,
    }
}

#[cfg(target_arch = "wasm32")]
fn collect_process_page(req: CollectEnvRequest) -> CollectEnvResponse {
    let max_items = clamp_items(req.max_items, MAX_PROCESS_ITEMS);
    let max_bytes = clamp_bytes(req.max_bytes);
    let meta_raw = exec_ps(&["-A", "-o", "pid=,ppid=,uid=,gid=,user=,comm="]).unwrap_or_default();
    let argv_map =
        parse_pid_rest(&exec_ps(&["-A", "-ww", "-o", "pid=,command="]).unwrap_or_default());
    let env_map =
        parse_pid_rest(&exec_ps(&["-A", "-eww", "-o", "pid=,command="]).unwrap_or_default());
    let mut metas = parse_ps_meta(&meta_raw);
    metas.sort_by_key(|m| m.pid);
    metas.dedup_by_key(|m| m.pid);

    let start = metas.partition_point(|m| m.pid <= req.after_pid);
    let mut processes = Vec::new();
    let mut bytes_used = 64usize;
    let mut next_after_pid = req.after_pid;
    let mut truncated = false;
    let mut idx = start;
    while idx < metas.len() && processes.len() < max_items {
        let meta = &metas[idx];
        let argv = argv_map.get(&meta.pid).cloned().unwrap_or_default();
        let argv_env = env_map
            .get(&meta.pid)
            .cloned()
            .unwrap_or_else(|| argv.clone());
        let item = build_process(meta, &argv, &argv_env);
        let remaining = max_bytes.saturating_sub(bytes_used);
        match fit_process_item(item, remaining) {
            Some((item, size, item_trunc)) => {
                truncated |= item_trunc;
                processes.push(item);
                bytes_used += size;
                next_after_pid = meta.pid;
                idx += 1;
            }
            None => break,
        }
    }
    CollectEnvResponse {
        processes,
        next_after_pid,
        done: idx >= metas.len(),
        truncated,
        agent_pid: 0,
    }
}

// ---------- environment file collection (wasm only) ----------

fn push_target(map: &mut BTreeMap<String, (String, String)>, path: String, kind: &str, user: &str) {
    map.entry(path)
        .or_insert_with(|| (kind.to_string(), user.to_string()));
}

fn add_static_targets(targets: &mut BTreeMap<String, (String, String)>) {
    push_target(targets, "/etc/paths".to_string(), "paths", "");
    for path in [
        "/etc/profile",
        "/etc/bashrc",
        "/etc/bashrc_Apple_Terminal",
        "/etc/zshenv",
        "/etc/zprofile",
        "/etc/zshrc",
        "/etc/zlogin",
        "/etc/csh.cshrc",
        "/etc/csh.login",
    ] {
        push_target(targets, path.to_string(), "shell", "");
    }
}

// Per-home shell startup files (relative path, kind).
const HOME_SHELL_FILES: &[&str] = &[
    ".profile",
    ".bash_profile",
    ".bash_login",
    ".bashrc",
    ".zshenv",
    ".zprofile",
    ".zshrc",
    ".zlogin",
    ".cshrc",
    ".tcshrc",
];

#[cfg(target_arch = "wasm32")]
fn add_dir_plists(targets: &mut BTreeMap<String, (String, String)>, dir: &str, user: &str) {
    let mut entries = list_entries(dir, MAX_DIR_ENTRIES);
    entries.sort_by(|a, b| a.name.cmp(&b.name));
    for entry in entries {
        if entry.is_dir || !entry.name.ends_with(".plist") || entry.name.starts_with('.') {
            continue;
        }
        push_target(targets, format!("{dir}/{}", entry.name), "launchd", user);
    }
}

#[cfg(target_arch = "wasm32")]
fn add_dir_paths(targets: &mut BTreeMap<String, (String, String)>, dir: &str) {
    let mut entries = list_entries(dir, MAX_DIR_ENTRIES);
    entries.sort_by(|a, b| a.name.cmp(&b.name));
    for entry in entries {
        if entry.is_dir || entry.name.starts_with('.') {
            continue;
        }
        push_target(targets, format!("{dir}/{}", entry.name), "paths", "");
    }
}

#[cfg(target_arch = "wasm32")]
fn add_home_targets(targets: &mut BTreeMap<String, (String, String)>, home: &str, user: &str) {
    for rel in HOME_SHELL_FILES {
        push_target(targets, format!("{home}/{rel}"), "shell", user);
    }
    add_dir_plists(targets, &format!("{home}/Library/LaunchAgents"), user);
}

#[cfg(target_arch = "wasm32")]
fn discover_homes() -> BTreeMap<String, String> {
    let mut homes: BTreeMap<String, String> = BTreeMap::new();
    homes.insert("/var/root".to_string(), "root".to_string());
    for entry in list_entries("/Users", MAX_DIR_ENTRIES) {
        if !entry.is_dir || entry.name.starts_with('.') || entry.name == "Shared" {
            continue;
        }
        homes.insert(format!("/Users/{}", entry.name), entry.name);
    }
    homes
}

#[cfg(target_arch = "wasm32")]
fn env_file_targets() -> Vec<(String, String, String)> {
    let mut targets: BTreeMap<String, (String, String)> = BTreeMap::new();
    add_static_targets(&mut targets);
    add_dir_paths(&mut targets, "/etc/paths.d");
    add_dir_plists(&mut targets, "/Library/LaunchDaemons", "");
    add_dir_plists(&mut targets, "/Library/LaunchAgents", "");
    for (home, user) in discover_homes() {
        add_home_targets(&mut targets, &home, &user);
    }
    targets
        .into_iter()
        .map(|(path, (kind, user))| (path, kind, user))
        .collect()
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
        let variables = parse_env_file(kind, &raw);
        if variables.is_empty() {
            idx += 1;
            continue;
        }
        let file = EnvFile {
            path: path.clone(),
            kind: kind.clone(),
            user: user.clone(),
            variables,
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
    CollectEnvFilesResponse {
        files,
        next_offset: idx,
        total,
        done: idx >= total,
    }
}

// ---------- entry points ----------

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn collect_env(req: Json<CollectEnvRequest>) -> FnResult<String> {
    Ok(serde_json::to_string(&collect_process_page(req.0))?)
}

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn collect_env_files(req: Json<CollectEnvFilesRequest>) -> FnResult<String> {
    Ok(serde_json::to_string(&collect_env_files_page(req.0))?)
}

// ============================================================
// Pure-function unit tests
// ============================================================
#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn ps_meta_parses_columns_and_space_comm() {
        let raw =
            "  1     0     0   0 root     /sbin/launchd\n501 1 501 20 alice Google Chrome Helper\n";
        let got = parse_ps_meta(raw);
        assert_eq!(got.len(), 2);
        assert_eq!(got[0].pid, 1);
        assert_eq!(got[0].user, "root");
        assert_eq!(got[0].comm, "/sbin/launchd");
        assert_eq!(got[1].pid, 501);
        assert_eq!(got[1].uid, 501);
        assert_eq!(got[1].gid, 20);
        assert_eq!(got[1].comm, "Google Chrome Helper");
    }

    #[test]
    fn pid_rest_keeps_remainder_verbatim() {
        let m = parse_pid_rest("42 /usr/bin/ssh -L 80:localhost:80 host\n7 bash\n");
        assert_eq!(
            m.get(&42).map(String::as_str),
            Some("/usr/bin/ssh -L 80:localhost:80 host")
        );
        assert_eq!(m.get(&7).map(String::as_str), Some("bash"));
    }

    #[test]
    fn tokenize_env_handles_equals_and_spaces_in_values() {
        let env = tokenize_env("PATH=/usr/bin:/bin TOKEN=a=b=c MSG=hello world EMPTY=");
        assert_eq!(env.get("PATH").map(String::as_str), Some("/usr/bin:/bin"));
        assert_eq!(env.get("TOKEN").map(String::as_str), Some("a=b=c"));
        // "world" has no '=' so it is folded back into MSG's value.
        assert_eq!(env.get("MSG").map(String::as_str), Some("hello world"));
        assert_eq!(env.get("EMPTY").map(String::as_str), Some(""));
    }

    #[test]
    fn extract_env_strips_argv_prefix() {
        let argv = "/usr/bin/foo --flag arg";
        let with_env = "/usr/bin/foo --flag arg PATH=/bin HOME=/Users/alice";
        let env = extract_env(argv, with_env);
        assert_eq!(env.len(), 2);
        assert_eq!(env.get("HOME").map(String::as_str), Some("/Users/alice"));
        assert_eq!(env.get("PATH").map(String::as_str), Some("/bin"));
    }

    #[test]
    fn extract_env_without_prefix_falls_back_to_tokenizing() {
        // When argv could not be matched, env extraction still recovers
        // the KEY=VALUE tokens from the whole string.
        let env = extract_env("", "LANG=en_US.UTF-8 TERM=xterm-256color");
        assert_eq!(env.get("LANG").map(String::as_str), Some("en_US.UTF-8"));
        assert_eq!(env.get("TERM").map(String::as_str), Some("xterm-256color"));
    }

    #[test]
    fn paths_file_joins_into_path_variable() {
        let env = parse_paths_file("/usr/local/bin\n/usr/bin\n# comment\n/bin\n\n");
        assert_eq!(
            env.get("PATH").map(String::as_str),
            Some("/usr/local/bin:/usr/bin:/bin")
        );
        assert!(parse_paths_file("\n\n").is_empty());
    }

    #[test]
    fn plist_env_extracts_environment_variables_dict() {
        let raw = r#"<?xml version="1.0"?>
<plist version="1.0">
<dict>
  <key>Label</key><string>com.example.job</string>
  <key>EnvironmentVariables</key>
  <dict>
    <key>PATH</key><string>/opt/bin:/usr/bin</string>
    <key>JAVA_HOME</key><string>/Library/Java/Home</string>
  </dict>
  <key>ProgramArguments</key>
  <array><string>/opt/bin/run</string></array>
</dict>
</plist>"#;
        let env = parse_plist_env(raw);
        assert_eq!(env.len(), 2);
        assert_eq!(
            env.get("PATH").map(String::as_str),
            Some("/opt/bin:/usr/bin")
        );
        assert_eq!(
            env.get("JAVA_HOME").map(String::as_str),
            Some("/Library/Java/Home")
        );
    }

    #[test]
    fn plist_env_absent_dict_is_empty() {
        assert!(
            parse_plist_env("<plist><dict><key>Label</key><string>x</string></dict></plist>")
                .is_empty()
        );
    }

    #[test]
    fn plist_env_unescapes_entities() {
        let raw =
            "<key>EnvironmentVariables</key><dict><key>A</key><string>x &amp; y</string></dict>";
        let env = parse_plist_env(raw);
        assert_eq!(env.get("A").map(String::as_str), Some("x & y"));
    }

    #[test]
    fn shell_variables_parse_export_and_setenv() {
        let raw = "export FOO=bar\nsetenv BAZ qux\nexport Q=\"spaced here\"\n# c\nplain=1\n";
        let env = parse_shell_variables(raw);
        assert_eq!(env.get("FOO").map(String::as_str), Some("bar"));
        assert_eq!(env.get("Q").map(String::as_str), Some("spaced here"));
        assert_eq!(env.get("plain").map(String::as_str), Some("1"));
        // `setenv BAZ qux` uses a space, not '='; not a KEY=VALUE line.
        assert!(!env.contains_key("BAZ"));
    }

    #[test]
    fn fit_process_item_truncates_oversized_env() {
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
        assert!(trunc && fitted.environment_truncated && fitted.omitted_variables > 0);
        assert!(!fitted.environment.is_empty());
    }
}
