// sys-command-history-windows — collect user command history on
// Windows.
//
// RPC-equivalent to sys-command-history-linux (identical JSON wire
// shapes). A single cursor-paginated RPC walks a deterministic list of
// command-history sources derived from the user profiles under
// C:\Users:
//
//   * PSReadLine's ConsoleHost_history.txt (the PowerShell console
//     history file), under
//     AppData\Roaming\Microsoft\Windows\PowerShell\PSReadLine\
//   * per-user and system PowerShell profile scripts (profile.ps1 /
//     Microsoft.PowerShell_profile.ps1), whose lines are the commands
//     run on every session start
//
// PSReadLine stores one submitted command per line with no escaping of
// embedded newlines, so a multiline command appears as consecutive
// physical lines. We treat each non-blank line as one command (the
// same convention the PSReadLine history viewer uses); the multiline
// ambiguity is documented in the manifest. cmd.exe AutoRun lives in the
// registry (not a reachable file) and is listed as deferred.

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

// ---------- wire shapes (identical to sys-command-history-linux) ----------

#[derive(Deserialize, Default)]
struct CollectHistoryRequest {
    #[serde(default)]
    cursor: String,
    #[serde(default)]
    max_entries: usize,
    #[serde(default)]
    max_bytes: usize,
}

#[derive(Serialize, Clone)]
struct HistoryEntry {
    user: String,
    shell: String,
    source_path: String,
    entry_index: usize,
    line_no: usize,
    timestamp_unix: i64,
    command: String,
    truncated: bool,
}

#[derive(Serialize)]
struct CollectHistoryResponse {
    entries: Vec<HistoryEntry>,
    next_cursor: String,
    done: bool,
    truncated: bool,
    files_total: usize,
    files_scanned: usize,
    errors: Vec<String>,
}

#[derive(Default, Clone)]
struct ParsedEntry {
    line_no: usize,
    command: String,
}

#[derive(Clone)]
struct HistoryFile {
    path: String,
    user: String,
    shell: &'static str,
}

const LISTDIR_PAGE_SIZE: usize = 1000;
const MAX_DIR_ENTRIES: usize = 10_000;
const DEFAULT_MAX_ENTRIES: usize = 500;
const MAX_ENTRIES_LIMIT: usize = 1000;
const DEFAULT_MAX_BYTES: usize = 400_000;
const MIN_MAX_BYTES: usize = 16_384;
const MAX_MAX_BYTES: usize = 700_000;
const MAX_COMMAND_BYTES: usize = 64 * 1024;
const MAX_ERRORS: usize = 20;
const MAX_ERROR_LEN: usize = 240;

// Per-user history/command sources, relative to C:\Users\<name>.
const USER_SOURCES: &[&str] = &[
    "AppData\\Roaming\\Microsoft\\Windows\\PowerShell\\PSReadLine\\ConsoleHost_history.txt",
    "Documents\\WindowsPowerShell\\profile.ps1",
    "Documents\\WindowsPowerShell\\Microsoft.PowerShell_profile.ps1",
    "Documents\\PowerShell\\profile.ps1",
    "Documents\\PowerShell\\Microsoft.PowerShell_profile.ps1",
];

const SYSTEM_SOURCES: &[&str] = &[
    "C:\\Windows\\System32\\WindowsPowerShell\\v1.0\\profile.ps1",
    "C:\\Windows\\System32\\WindowsPowerShell\\v1.0\\Microsoft.PowerShell_profile.ps1",
];

fn clamp_entries(requested: usize) -> usize {
    if requested == 0 {
        DEFAULT_MAX_ENTRIES
    } else {
        requested.min(MAX_ENTRIES_LIMIT)
    }
}

fn clamp_bytes(requested: usize) -> usize {
    if requested == 0 {
        DEFAULT_MAX_BYTES
    } else {
        requested.clamp(MIN_MAX_BYTES, MAX_MAX_BYTES)
    }
}

fn parse_cursor(cursor: &str) -> (usize, usize) {
    match cursor.split_once(':') {
        Some((a, b)) => (a.parse().unwrap_or(0), b.parse().unwrap_or(0)),
        None => (0, 0),
    }
}

fn format_cursor(file_index: usize, entry_index: usize) -> String {
    format!("{file_index}:{entry_index}")
}

// ---------- host helpers (wasm only) ----------

#[cfg(target_arch = "wasm32")]
fn fs_read_opt(path: &str) -> Result<String, String> {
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

// ---------- file discovery ----------

fn build_candidates(users: &[String]) -> Vec<HistoryFile> {
    let mut by_path: BTreeMap<String, HistoryFile> = BTreeMap::new();
    for path in SYSTEM_SOURCES {
        by_path
            .entry(path.to_string())
            .or_insert_with(|| HistoryFile {
                path: path.to_string(),
                user: String::new(),
                shell: "powershell",
            });
    }
    for user in users {
        let home = format!("C:\\Users\\{user}");
        for rel in USER_SOURCES {
            let path = format!("{home}\\{rel}");
            by_path.entry(path.clone()).or_insert_with(|| HistoryFile {
                path,
                user: user.clone(),
                shell: "powershell",
            });
        }
    }
    by_path.into_values().collect()
}

#[cfg(target_arch = "wasm32")]
fn discover_users() -> Vec<String> {
    let mut users = Vec::new();
    for entry in list_entries("C:\\Users", MAX_DIR_ENTRIES) {
        if !entry.is_dir
            || entry.name.starts_with('.')
            || entry.name.eq_ignore_ascii_case("Public")
            || entry.name.eq_ignore_ascii_case("Default")
            || entry.name.eq_ignore_ascii_case("Default User")
            || entry.name.eq_ignore_ascii_case("All Users")
        {
            continue;
        }
        users.push(entry.name);
    }
    users
}

#[cfg(target_arch = "wasm32")]
fn history_file_candidates() -> Vec<HistoryFile> {
    build_candidates(&discover_users())
}

// ---------- pure parsers ----------

fn truncate_utf8(s: &str, max_bytes: usize) -> (&str, bool) {
    if s.len() <= max_bytes {
        return (s, false);
    }
    let mut end = max_bytes;
    while end > 0 && !s.is_char_boundary(end) {
        end -= 1;
    }
    (&s[..end], true)
}

/// parse_lines treats each non-blank physical line as one command,
/// after stripping a UTF-8 BOM and trailing CR. This matches how the
/// PSReadLine history viewer presents ConsoleHost_history.txt and how
/// a profile script reads line by line.
fn parse_lines(content: &str) -> Vec<ParsedEntry> {
    let content = content.strip_prefix('\u{feff}').unwrap_or(content);
    let mut out = Vec::new();
    for (idx, raw) in content.lines().enumerate() {
        let line = raw.trim_end_matches('\r');
        if line.trim().is_empty() {
            continue;
        }
        out.push(ParsedEntry {
            line_no: idx + 1,
            command: line.to_string(),
        });
    }
    out
}

// ---------- page budgeting ----------

fn entry_json_len(entry: &HistoryEntry) -> usize {
    serde_json::to_string(entry).map(|s| s.len()).unwrap_or(0) + 1
}

fn fit_entry(
    parsed: &ParsedEntry,
    candidate: &HistoryFile,
    entry_index: usize,
    remaining: usize,
) -> Option<(HistoryEntry, usize, bool)> {
    let (cmd, cmd_trunc) = truncate_utf8(&parsed.command, MAX_COMMAND_BYTES);
    let mut entry = HistoryEntry {
        user: candidate.user.clone(),
        shell: candidate.shell.to_string(),
        source_path: candidate.path.clone(),
        entry_index,
        line_no: parsed.line_no,
        timestamp_unix: 0,
        command: cmd.to_string(),
        truncated: cmd_trunc,
    };
    let size = entry_json_len(&entry);
    if size <= remaining {
        return Some((entry, size, cmd_trunc));
    }
    let empty_len = {
        let mut empty = entry.clone();
        empty.command.clear();
        entry_json_len(&empty)
    };
    if empty_len >= remaining {
        return None;
    }
    let mut budget = remaining - empty_len;
    loop {
        let (cut, _) = truncate_utf8(&parsed.command, budget);
        entry.command = cut.to_string();
        entry.truncated = true;
        let size = entry_json_len(&entry);
        if size <= remaining {
            return Some((entry, size, true));
        }
        if budget <= 1 {
            return None;
        }
        budget /= 2;
    }
}

fn push_error(errors: &mut Vec<String>, path: &str, err: &str) {
    if errors.len() >= MAX_ERRORS {
        return;
    }
    let mut msg = format!("{path}: {err}");
    if msg.len() > MAX_ERROR_LEN {
        let mut end = MAX_ERROR_LEN;
        while end > 0 && !msg.is_char_boundary(end) {
            end -= 1;
        }
        msg.truncate(end);
    }
    errors.push(msg);
}

#[cfg(target_arch = "wasm32")]
fn collect_history_page(req: CollectHistoryRequest) -> CollectHistoryResponse {
    let max_entries = clamp_entries(req.max_entries);
    let max_bytes = clamp_bytes(req.max_bytes);
    let (mut file_idx, mut entry_offset) = parse_cursor(&req.cursor);
    let candidates = history_file_candidates();
    let files_total = candidates.len();
    let mut entries: Vec<HistoryEntry> = Vec::new();
    let mut bytes_used = 64usize;
    let mut truncated = false;
    let mut errors: Vec<String> = Vec::new();
    let mut files_scanned = 0usize;
    let mut done = true;

    while file_idx < candidates.len() {
        let candidate = &candidates[file_idx];
        let content = match fs_read_opt(&candidate.path) {
            Ok(c) => c,
            Err(err) => {
                if err.contains("file_too_large") {
                    truncated = true;
                    push_error(&mut errors, &candidate.path, &err);
                }
                file_idx += 1;
                entry_offset = 0;
                continue;
            }
        };
        files_scanned += 1;
        let parsed = parse_lines(&content);
        if entry_offset >= parsed.len() {
            file_idx += 1;
            entry_offset = 0;
            continue;
        }
        while entry_offset < parsed.len() {
            if entries.len() >= max_entries {
                break;
            }
            let remaining = max_bytes.saturating_sub(bytes_used);
            match fit_entry(&parsed[entry_offset], candidate, entry_offset, remaining) {
                Some((entry, size, trunc)) => {
                    truncated |= trunc;
                    entries.push(entry);
                    bytes_used += size;
                    entry_offset += 1;
                }
                None => {
                    if entries.is_empty() {
                        truncated = true;
                        entry_offset += 1;
                        continue;
                    }
                    break;
                }
            }
        }
        if entry_offset < parsed.len() {
            done = false;
            break;
        }
        file_idx += 1;
        entry_offset = 0;
        if entries.len() >= max_entries {
            done = file_idx >= candidates.len();
            break;
        }
    }
    if file_idx >= candidates.len() {
        done = true;
    }
    let next_cursor = if done {
        String::new()
    } else {
        format_cursor(file_idx, entry_offset)
    };
    CollectHistoryResponse {
        entries,
        next_cursor,
        done,
        truncated,
        files_total,
        files_scanned,
        errors,
    }
}

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn collect_history(req: Json<CollectHistoryRequest>) -> FnResult<String> {
    Ok(serde_json::to_string(&collect_history_page(req.0))?)
}

// ============================================================
// Pure-function unit tests
// ============================================================
#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parse_cursor_roundtrip_and_defaults() {
        assert_eq!(parse_cursor(""), (0, 0));
        assert_eq!(parse_cursor("2:9"), (2, 9));
        assert_eq!(parse_cursor("junk"), (0, 0));
        assert_eq!(format_cursor(2, 9), "2:9");
    }

    #[test]
    fn parse_lines_one_command_per_line_strips_bom_and_cr() {
        let raw = "\u{feff}Get-Process\r\n\r\ncd C:\\temp\r\nls\r\n";
        let got = parse_lines(raw);
        assert_eq!(got.len(), 3);
        assert_eq!(got[0].command, "Get-Process");
        assert_eq!(got[0].line_no, 1);
        assert_eq!(got[1].command, "cd C:\\temp");
        assert_eq!(got[2].command, "ls");
    }

    #[test]
    fn build_candidates_covers_consolehost_and_profiles_sorted() {
        let users = vec!["alice".to_string()];
        let got = build_candidates(&users);
        let console = "C:\\Users\\alice\\AppData\\Roaming\\Microsoft\\Windows\\PowerShell\\PSReadLine\\ConsoleHost_history.txt";
        assert!(got
            .iter()
            .any(|c| c.path == console && c.user == "alice" && c.shell == "powershell"));
        assert!(got
            .iter()
            .any(|c| c.path == "C:\\Windows\\System32\\WindowsPowerShell\\v1.0\\profile.ps1"));
        assert!(got.iter().any(|c| c.path
            == "C:\\Users\\alice\\Documents\\PowerShell\\Microsoft.PowerShell_profile.ps1"));
        let mut sorted = got.clone();
        sorted.sort_by(|a, b| a.path.cmp(&b.path));
        assert_eq!(
            got.iter().map(|c| c.path.clone()).collect::<Vec<_>>(),
            sorted.iter().map(|c| c.path.clone()).collect::<Vec<_>>()
        );
    }

    #[test]
    fn fit_entry_sets_fields_and_fits_budget() {
        let candidate = HistoryFile {
            path: "C:\\Users\\a\\...\\ConsoleHost_history.txt".to_string(),
            user: "a".to_string(),
            shell: "powershell",
        };
        let parsed = ParsedEntry {
            line_no: 5,
            command: "echo hi".to_string(),
        };
        let (entry, size, trunc) = fit_entry(&parsed, &candidate, 4, 4096).unwrap();
        assert_eq!(entry.entry_index, 4);
        assert_eq!(entry.line_no, 5);
        assert_eq!(entry.command, "echo hi");
        assert!(!trunc && size <= 4096);
    }

    #[test]
    fn fit_entry_truncates_oversized_first_entry() {
        let candidate = HistoryFile {
            path: "C:\\Users\\a\\x.ps1".to_string(),
            user: "a".to_string(),
            shell: "powershell",
        };
        let parsed = ParsedEntry {
            line_no: 1,
            command: "x".repeat(MAX_COMMAND_BYTES + 5000),
        };
        let (entry, size, trunc) = fit_entry(&parsed, &candidate, 0, 4096).unwrap();
        assert!(size <= 4096 && trunc && entry.truncated);
        assert!(entry.command.len() < parsed.command.len());
    }

    #[test]
    fn fit_entry_refuses_when_remaining_too_small() {
        let candidate = HistoryFile {
            path: "C:\\x".to_string(),
            user: String::new(),
            shell: "powershell",
        };
        let parsed = ParsedEntry {
            line_no: 1,
            command: "echo hi".to_string(),
        };
        assert!(fit_entry(&parsed, &candidate, 0, 8).is_none());
    }

    #[test]
    fn truncate_utf8_respects_multibyte_boundary() {
        let (cut, truncated) = truncate_utf8("ååå", 3);
        assert_eq!(cut, "å");
        assert!(truncated);
    }
}
