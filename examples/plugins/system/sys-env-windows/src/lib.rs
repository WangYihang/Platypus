// sys-env-windows — environment-variable inventory for Windows.
//
// RPC-equivalent to sys-env-linux (identical JSON wire shapes so the
// server/UI reuse the existing tabs unchanged):
//
//   collect_env        the agent process environment (inherited by a
//                      short PowerShell probe), as one process entry
//   collect_env_files  the Machine and User environment scopes
//                      (HKLM/HKCU registry, read via PowerShell's
//                      [Environment]::GetEnvironmentVariables) plus
//                      KEY=VALUE assignments parsed out of per-user and
//                      system PowerShell profile scripts
//
// Reading an *arbitrary* process's environment on Windows needs
// NtQueryInformationProcess / ReadProcessMemory against each target —
// not reachable through the plugin host surface — so per-process
// environment beyond the agent's own inherited set is unavailable
// without elevated native code (documented in the manifest). Nothing
// is redacted.

// The plugin entry points and host calls only exist on wasm32, so a
// native `cargo test` build sees everything they use as dead code.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code, unused_imports))]

use extism_pdk::*;
use serde::{Deserialize, Deserializer, Serialize};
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
const MAX_FILE_ITEMS: usize = 512;
const DEFAULT_MAX_BYTES: usize = 400_000;
const MIN_MAX_BYTES: usize = 16_384;
const MAX_MAX_BYTES: usize = 700_000;
const PS_TIMEOUT_MS: u32 = 15_000;
const POWERSHELL: &str = "C:\\Windows\\System32\\WindowsPowerShell\\v1.0\\powershell.exe";

// One-liner that prints the Machine/User/Process scopes and the probe
// pid as compact JSON. -NoProfile keeps profile scripts from mutating
// the Process scope we report.
const ENV_PROBE_SCRIPT: &str = "$ErrorActionPreference='SilentlyContinue';\
[Console]::OutputEncoding=[Text.Encoding]::UTF8;\
$o=[ordered]@{pid=$PID;\
machine=[Environment]::GetEnvironmentVariables('Machine');\
user=[Environment]::GetEnvironmentVariables('User');\
process=[Environment]::GetEnvironmentVariables('Process')};\
ConvertTo-Json $o -Compress -Depth 4";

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
fn exec_powershell(script: &str) -> Result<String, String> {
    let req = ExecRequest {
        command: POWERSHELL.to_string(),
        args: vec![
            "-NoProfile".to_string(),
            "-NonInteractive".to_string(),
            "-Command".to_string(),
            script.to_string(),
        ],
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
            "powershell exit {}: {}",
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

// ---------- pure parsers ----------

fn is_ident(key: &str) -> bool {
    let mut chars = key.chars();
    match chars.next() {
        Some(c) if c.is_ascii_alphabetic() || c == '_' => {}
        _ => return false,
    }
    // Windows variable names allow parentheses and dots, e.g.
    // "ProgramFiles(x86)" and "CommonProgramFiles(x86)".
    chars.all(|c| c.is_ascii_alphanumeric() || matches!(c, '_' | '(' | ')' | '.'))
}

#[derive(Deserialize, Default)]
struct EnvProbe {
    #[serde(default)]
    pid: u32,
    #[serde(default, deserialize_with = "de_map_or_null")]
    machine: BTreeMap<String, String>,
    #[serde(default, deserialize_with = "de_map_or_null")]
    user: BTreeMap<String, String>,
    #[serde(default, deserialize_with = "de_map_or_null")]
    process: BTreeMap<String, String>,
}

/// de_map_or_null accepts a JSON object or JSON null (an empty scope —
/// ConvertTo-Json renders an empty dictionary inconsistently across
/// PowerShell versions) and yields an empty map for null.
fn de_map_or_null<'de, D>(d: D) -> Result<BTreeMap<String, String>, D::Error>
where
    D: Deserializer<'de>,
{
    Ok(Option::<BTreeMap<String, String>>::deserialize(d)?.unwrap_or_default())
}

/// parse_env_probe decodes the JSON printed by ENV_PROBE_SCRIPT. An
/// empty scope object (`"machine":null`) decodes to an empty map.
fn parse_env_probe(stdout: &str) -> Result<EnvProbe, String> {
    let trimmed = stdout.trim();
    if trimmed.is_empty() {
        return Err("empty powershell output".to_string());
    }
    serde_json::from_str(trimmed).map_err(|e| e.to_string())
}

fn strip_quotes(value: &str) -> String {
    let v = value.trim();
    if v.len() >= 2 {
        let b = v.as_bytes();
        let (first, last) = (b[0], b[v.len() - 1]);
        if (first == b'"' && last == b'"') || (first == b'\'' && last == b'\'') {
            return v[1..v.len() - 1].to_string();
        }
    }
    v.to_string()
}

/// parse_ps_env_assignment recognises the two literal ways a PowerShell
/// profile sets an environment variable:
///   $env:NAME = 'value'      (and $Env:NAME="value")
///   [Environment]::SetEnvironmentVariable('NAME','value'[,scope])
/// Non-literal right-hand sides (expressions, variable references) are
/// skipped — only a concrete string value is recorded.
fn parse_ps_env_assignment(line: &str) -> Option<(String, String)> {
    let trimmed = line.trim();
    if trimmed.is_empty() || trimmed.starts_with('#') {
        return None;
    }
    if let Some(rest) = strip_ci_prefix(trimmed, "$env:") {
        let (name, value) = rest.split_once('=')?;
        let name = name.trim();
        if !is_ident(name) {
            return None;
        }
        let value = strip_quotes(value);
        if value.contains('$') {
            return None;
        }
        return Some((name.to_string(), value));
    }
    parse_setenv_call(trimmed)
}

/// strip_ci_prefix strips a case-insensitive ASCII prefix.
fn strip_ci_prefix<'a>(s: &'a str, prefix: &str) -> Option<&'a str> {
    if s.len() >= prefix.len() && s[..prefix.len()].eq_ignore_ascii_case(prefix) {
        Some(&s[prefix.len()..])
    } else {
        None
    }
}

fn parse_setenv_call(line: &str) -> Option<(String, String)> {
    let lower = line.to_ascii_lowercase();
    let marker = "setenvironmentvariable(";
    let pos = lower.find(marker)?;
    let args = &line[pos + marker.len()..];
    let end = args.find(')')?;
    let inside = &args[..end];
    let mut parts = inside.splitn(3, ',');
    let name = strip_quotes(parts.next()?);
    let value = strip_quotes(parts.next()?);
    if name.is_empty() || !is_ident(&name) || value.contains('$') {
        return None;
    }
    Some((name, value))
}

fn parse_profile_env(raw: &str) -> BTreeMap<String, String> {
    let mut out = BTreeMap::new();
    for line in raw.lines() {
        if let Some((k, v)) = parse_ps_env_assignment(line) {
            out.insert(k, v);
        }
    }
    out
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
fn collect_process_page(req: CollectEnvRequest) -> CollectEnvResponse {
    let max_bytes = clamp_bytes(req.max_bytes);
    let _ = clamp_items(req.max_items, 1);
    let probe = match exec_powershell(ENV_PROBE_SCRIPT) {
        Ok(out) => parse_env_probe(&out).ok(),
        Err(_) => None,
    };
    let Some(probe) = probe else {
        return CollectEnvResponse {
            processes: Vec::new(),
            next_after_pid: req.after_pid,
            done: true,
            truncated: false,
            agent_pid: 0,
        };
    };
    // A single synthetic process: the agent's inherited environment as
    // observed by the probe shell. after_pid lets the server's paging
    // loop terminate.
    if req.after_pid >= probe.pid {
        return CollectEnvResponse {
            processes: Vec::new(),
            next_after_pid: probe.pid,
            done: true,
            truncated: false,
            agent_pid: probe.pid,
        };
    }
    let item = ProcessEnv {
        pid: probe.pid,
        name: "powershell.exe".to_string(),
        executable: POWERSHELL.to_string(),
        environment: probe.process,
        ..Default::default()
    };
    let (item, _size, truncated) = match fit_process_item(item, max_bytes) {
        Some(v) => v,
        None => {
            return CollectEnvResponse {
                processes: Vec::new(),
                next_after_pid: probe.pid,
                done: true,
                truncated: true,
                agent_pid: probe.pid,
            }
        }
    };
    CollectEnvResponse {
        processes: vec![item],
        next_after_pid: probe.pid,
        done: true,
        truncated,
        agent_pid: probe.pid,
    }
}

// ---------- environment file collection (wasm only) ----------

// Per-user PowerShell profile scripts, relative to the user home.
const PROFILE_FILES: &[&str] = &[
    "Documents\\WindowsPowerShell\\profile.ps1",
    "Documents\\WindowsPowerShell\\Microsoft.PowerShell_profile.ps1",
    "Documents\\PowerShell\\profile.ps1",
    "Documents\\PowerShell\\Microsoft.PowerShell_profile.ps1",
];

const SYSTEM_PROFILE_FILES: &[&str] = &[
    "C:\\Windows\\System32\\WindowsPowerShell\\v1.0\\profile.ps1",
    "C:\\Windows\\System32\\WindowsPowerShell\\v1.0\\Microsoft.PowerShell_profile.ps1",
];

fn push_target(map: &mut BTreeMap<String, (String, String)>, path: String, kind: &str, user: &str) {
    map.entry(path)
        .or_insert_with(|| (kind.to_string(), user.to_string()));
}

#[cfg(target_arch = "wasm32")]
fn profile_targets() -> Vec<(String, String, String)> {
    let mut targets: BTreeMap<String, (String, String)> = BTreeMap::new();
    for path in SYSTEM_PROFILE_FILES {
        push_target(&mut targets, path.to_string(), "shell", "");
    }
    for entry in list_entries("C:\\Users", MAX_DIR_ENTRIES) {
        if !entry.is_dir || entry.name.eq_ignore_ascii_case("Public") || entry.name.starts_with('.')
        {
            continue;
        }
        let home = format!("C:\\Users\\{}", entry.name);
        for rel in PROFILE_FILES {
            push_target(&mut targets, format!("{home}\\{rel}"), "shell", &entry.name);
        }
    }
    targets
        .into_iter()
        .map(|(path, (kind, user))| (path, kind, user))
        .collect()
}

#[cfg(target_arch = "wasm32")]
fn scope_files() -> Vec<EnvFile> {
    let mut out = Vec::new();
    let Ok(stdout) = exec_powershell(ENV_PROBE_SCRIPT) else {
        return out;
    };
    let Ok(probe) = parse_env_probe(&stdout) else {
        return out;
    };
    if !probe.machine.is_empty() {
        out.push(EnvFile {
            path: "registry:HKLM\\SYSTEM\\CurrentControlSet\\Control\\Session Manager\\Environment"
                .to_string(),
            kind: "system".to_string(),
            user: String::new(),
            variables: probe.machine,
            truncated: false,
            omitted_variables: 0,
        });
    }
    if !probe.user.is_empty() {
        out.push(EnvFile {
            path: "registry:HKCU\\Environment".to_string(),
            kind: "user".to_string(),
            user: String::new(),
            variables: probe.user,
            truncated: false,
            omitted_variables: 0,
        });
    }
    out
}

#[cfg(target_arch = "wasm32")]
fn collect_env_files_page(req: CollectEnvFilesRequest) -> CollectEnvFilesResponse {
    let max_items = clamp_items(req.max_items, MAX_FILE_ITEMS);
    let max_bytes = clamp_bytes(req.max_bytes);
    // Registry scopes first (deterministic order), then profile scripts.
    let mut all: Vec<EnvFile> = scope_files();
    for (path, kind, user) in profile_targets() {
        let Some(raw) = fs_read_opt(&path) else {
            continue;
        };
        let variables = parse_profile_env(&raw);
        if variables.is_empty() {
            continue;
        }
        all.push(EnvFile {
            path,
            kind,
            user,
            variables,
            truncated: false,
            omitted_variables: 0,
        });
    }
    let total = all.len();
    let mut files = Vec::new();
    let mut bytes_used = 64usize;
    let mut idx = req.offset.min(total);
    while idx < total && files.len() < max_items {
        let remaining = max_bytes.saturating_sub(bytes_used);
        match fit_env_file(all[idx].clone(), remaining) {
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
    fn env_probe_decodes_scopes_and_pid() {
        let stdout = r#"{"pid":4242,"machine":{"Path":"C:\\Windows","OS":"Windows_NT"},"user":{"TEMP":"C:\\Users\\a\\AppData\\Local\\Temp"},"process":{"PROCESSOR_ARCHITECTURE":"AMD64","FOO":"a=b"}}"#;
        let probe = parse_env_probe(stdout).unwrap();
        assert_eq!(probe.pid, 4242);
        assert_eq!(
            probe.machine.get("Path").map(String::as_str),
            Some("C:\\Windows")
        );
        assert_eq!(probe.user.len(), 1);
        assert_eq!(probe.process.get("FOO").map(String::as_str), Some("a=b"));
    }

    #[test]
    fn env_probe_tolerates_null_scopes() {
        let probe =
            parse_env_probe(r#"{"pid":1,"machine":null,"user":null,"process":{"A":"1"}}"#).unwrap();
        assert!(probe.machine.is_empty() && probe.user.is_empty());
        assert_eq!(probe.process.get("A").map(String::as_str), Some("1"));
    }

    #[test]
    fn env_probe_rejects_empty() {
        assert!(parse_env_probe("   ").is_err());
    }

    #[test]
    fn is_ident_accepts_windows_variable_names() {
        assert!(is_ident("ProgramFiles(x86)"));
        assert!(is_ident("CommonProgramW6432"));
        assert!(!is_ident("1BAD"));
        assert!(!is_ident("has space"));
    }

    #[test]
    fn profile_env_parses_env_prefix_assignments() {
        let raw = "# profile\n$env:FOO = 'bar'\n$Env:BAZ=\"qux\"\n$env:DYN = \"$HOME/bin\"\nWrite-Host hi\n";
        let env = parse_profile_env(raw);
        assert_eq!(env.get("FOO").map(String::as_str), Some("bar"));
        assert_eq!(env.get("BAZ").map(String::as_str), Some("qux"));
        // DYN references $HOME → non-literal, skipped.
        assert!(!env.contains_key("DYN"));
    }

    #[test]
    fn profile_env_parses_setenvironmentvariable() {
        let raw = "[Environment]::SetEnvironmentVariable('EDITOR','vim','User')\n[System.Environment]::SetEnvironmentVariable(\"LANG\",\"en_US\")\n";
        let env = parse_profile_env(raw);
        assert_eq!(env.get("EDITOR").map(String::as_str), Some("vim"));
        assert_eq!(env.get("LANG").map(String::as_str), Some("en_US"));
    }

    #[test]
    fn profile_env_skips_dynamic_setenv() {
        let raw =
            "[Environment]::SetEnvironmentVariable('PATH', \"$env:PATH;C:\\tools\", 'User')\n";
        assert!(parse_profile_env(raw).is_empty());
    }

    #[test]
    fn fit_env_file_truncates_oversized_scope() {
        let mut vars = BTreeMap::new();
        for i in 0..100 {
            vars.insert(format!("VAR_{i:03}"), "y".repeat(50));
        }
        let file = EnvFile {
            path: "registry:HKLM\\...".to_string(),
            kind: "system".to_string(),
            user: String::new(),
            variables: vars,
            truncated: false,
            omitted_variables: 0,
        };
        let (fitted, size, trunc) = fit_env_file(file, 2048).unwrap();
        assert!(size <= 2048 && trunc && fitted.truncated && fitted.omitted_variables > 0);
        assert!(!fitted.variables.is_empty());
    }
}
