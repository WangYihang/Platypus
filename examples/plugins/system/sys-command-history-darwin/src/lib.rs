// sys-command-history-darwin — collect user shell/REPL command history
// on macOS.
//
// RPC-equivalent to sys-command-history-linux (identical JSON wire
// shapes). A single cursor-paginated RPC walks a deterministic list of
// history files derived from /var/root and the home directories under
// /Users. The shell history parsers (bash timestamps, zsh extended
// history + multiline, fish entries, plain) are shared verbatim with
// the Linux collector; only home discovery differs. zsh per-session
// history under ~/.zsh_sessions is included.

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
    timestamp_unix: i64,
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

const HISTORY_FILES: &[(&str, &str)] = &[
    (".bash_history", "bash"),
    (".zsh_history", "zsh"),
    (".zhistory", "zsh"),
    (".sh_history", "sh"),
    (".ksh_history", "ksh"),
    (".history", "sh"),
    (".local/share/fish/fish_history", "fish"),
    (".config/fish/fish_history", "fish"),
    (".python_history", "python"),
    (".mysql_history", "mysql"),
    (".psql_history", "psql"),
    (".rediscli_history", "redis"),
    (".redis_history", "redis"),
    (".node_repl_history", "node"),
    (".sqlite_history", "sqlite"),
    (".irb_history", "ruby"),
    (".php_history", "php"),
    (".scala_history", "scala"),
    (".ghci_history", "ghci"),
    (".csh_history", "csh"),
    (".tcsh_history", "tcsh"),
];

fn guess_shell(name: &str, default_shell: &str) -> &'static str {
    let lower = name.to_ascii_lowercase();
    if lower.contains("zsh") {
        "zsh"
    } else if lower.contains("bash") {
        "bash"
    } else if lower.contains("fish") {
        "fish"
    } else if lower.contains("csh") || lower.contains("tcsh") {
        "csh"
    } else if lower.contains("ksh") {
        "ksh"
    } else {
        match default_shell {
            "zsh" => "zsh",
            "bash" => "bash",
            "fish" => "fish",
            "csh" | "tcsh" => "csh",
            _ => "plain",
        }
    }
}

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

// ---------- file discovery ----------

/// parse_passwd_homes keeps macOS home directories: /var/root and
/// anything under /Users. macOS /etc/passwd only lists system roles,
/// but /var/root (the root account's home) is worth reading there.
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
        if home == "/var/root" || home.starts_with("/Users/") {
            out.push((user.to_string(), home.to_string()));
        }
    }
    out
}

fn build_candidates(passwd_raw: &str, extra_homes: &[(String, String)]) -> Vec<HistoryFile> {
    let mut homes: BTreeMap<String, String> = BTreeMap::new();
    for (user, home) in parse_passwd_homes(passwd_raw) {
        homes.insert(home, user);
    }
    homes
        .entry("/var/root".to_string())
        .or_insert_with(|| "root".to_string());
    for (home, user) in extra_homes {
        homes.entry(home.clone()).or_insert_with(|| user.clone());
    }
    let mut by_path: BTreeMap<String, HistoryFile> = BTreeMap::new();
    for (home, user) in homes {
        for (rel, shell) in HISTORY_FILES {
            let path = format!("{home}/{rel}");
            by_path.entry(path.clone()).or_insert_with(|| HistoryFile {
                path,
                user: user.clone(),
                shell,
            });
        }
    }
    by_path.into_values().collect()
}

#[cfg(target_arch = "wasm32")]
fn add_discovered_files(by_path: &mut BTreeMap<String, HistoryFile>, home: &str, user: &str) {
    // Top-level files whose name contains "history" catch custom
    // HISTFILE names in addition to the explicit standard list.
    if let Ok(entries) = list_entries(home, MAX_DIR_ENTRIES) {
        for entry in entries {
            let lower = entry.name.to_ascii_lowercase();
            if entry.is_dir || !lower.contains("history") {
                continue;
            }
            let path = format!("{home}/{}", entry.name);
            let shell = guess_shell(&entry.name, "plain");
            by_path.entry(path.clone()).or_insert_with(|| HistoryFile {
                path,
                user: user.to_string(),
                shell,
            });
        }
    }
    // zsh per-session history under ~/.zsh_sessions holds commands not
    // yet flushed to ~/.zsh_history — the default interactive shell on
    // modern macOS.
    if let Ok(entries) = list_entries(&format!("{home}/.zsh_sessions"), 1000) {
        for entry in entries {
            if entry.is_dir || !entry.name.to_ascii_lowercase().contains("history") {
                continue;
            }
            let path = format!("{home}/.zsh_sessions/{}", entry.name);
            by_path.entry(path.clone()).or_insert_with(|| HistoryFile {
                path,
                user: user.to_string(),
                shell: "zsh",
            });
        }
    }
}

#[cfg(target_arch = "wasm32")]
fn users_home_dirs() -> Vec<(String, String)> {
    let mut extra = Vec::new();
    if let Ok(entries) = list_entries("/Users", MAX_DIR_ENTRIES) {
        for entry in entries {
            if !entry.is_dir || entry.name.starts_with('.') || entry.name == "Shared" {
                continue;
            }
            extra.push((format!("/Users/{}", entry.name), entry.name));
        }
    }
    extra
}

#[cfg(target_arch = "wasm32")]
fn history_file_candidates() -> Vec<HistoryFile> {
    let passwd = fs_read_opt("/etc/passwd").unwrap_or_default();
    let extra = users_home_dirs();
    let mut by_path: BTreeMap<String, HistoryFile> = build_candidates(&passwd, &extra)
        .into_iter()
        .map(|f| (f.path.clone(), f))
        .collect();
    let mut homes: BTreeMap<String, String> = BTreeMap::new();
    for (user, home) in parse_passwd_homes(&passwd) {
        homes.insert(home, user);
    }
    homes
        .entry("/var/root".to_string())
        .or_insert_with(|| "root".to_string());
    for (home, user) in &extra {
        homes.entry(home.clone()).or_insert_with(|| user.clone());
    }
    for (home, user) in homes {
        add_discovered_files(&mut by_path, &home, &user);
    }
    by_path.into_values().collect()
}

// ---------- pure history parsers (shared with sys-command-history-linux) ----------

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

fn parse_bash_timestamp(line: &str) -> Option<i64> {
    let rest = line.strip_prefix('#')?;
    if rest.is_empty() || !rest.chars().all(|c| c.is_ascii_digit()) {
        return None;
    }
    rest.parse().ok()
}

fn parse_bash(content: &str) -> Vec<ParsedEntry> {
    let mut out = Vec::new();
    let mut pending_ts = 0i64;
    for (idx, raw) in content.lines().enumerate() {
        let line = raw.trim_end_matches('\r');
        if let Some(ts) = parse_bash_timestamp(line) {
            pending_ts = ts;
            continue;
        }
        if line.trim().is_empty() {
            continue;
        }
        out.push(ParsedEntry {
            line_no: idx + 1,
            timestamp_unix: std::mem::take(&mut pending_ts),
            command: line.to_string(),
        });
    }
    out
}

fn parse_zsh_extended(line: &str) -> Option<(i64, &str)> {
    let rest = line.strip_prefix(": ")?;
    let (stamp, command) = rest.split_once(';')?;
    let (ts, elapsed) = stamp.split_once(':')?;
    if elapsed.is_empty() || !elapsed.chars().all(|c| c.is_ascii_digit()) {
        return None;
    }
    Some((ts.parse().ok()?, command))
}

fn parse_zsh(content: &str) -> Vec<ParsedEntry> {
    let extended = content
        .lines()
        .any(|l| parse_zsh_extended(l.trim_end_matches('\r')).is_some());
    if !extended {
        return parse_plain(content);
    }
    let mut out = Vec::new();
    let mut current: Option<ParsedEntry> = None;
    for (idx, raw) in content.lines().enumerate() {
        let line = raw.trim_end_matches('\r');
        if let Some((ts, command)) = parse_zsh_extended(line) {
            if let Some(entry) = current.take() {
                out.push(entry);
            }
            current = Some(ParsedEntry {
                line_no: idx + 1,
                timestamp_unix: ts,
                command: command.to_string(),
            });
        } else if let Some(entry) = current.as_mut() {
            entry.command.push('\n');
            entry.command.push_str(line);
        } else if !line.trim().is_empty() {
            current = Some(ParsedEntry {
                line_no: idx + 1,
                timestamp_unix: 0,
                command: line.to_string(),
            });
        }
    }
    if let Some(entry) = current {
        out.push(entry);
    }
    out
}

fn decode_fish(s: &str) -> String {
    let mut out = String::with_capacity(s.len());
    let mut chars = s.chars();
    while let Some(c) = chars.next() {
        if c != '\\' {
            out.push(c);
            continue;
        }
        match chars.next() {
            Some('n') => out.push('\n'),
            Some('t') => out.push('\t'),
            Some('r') => out.push('\r'),
            Some(other) => out.push(other),
            None => out.push('\\'),
        }
    }
    out
}

fn parse_fish(content: &str) -> Vec<ParsedEntry> {
    let mut out = Vec::new();
    let mut current: Option<ParsedEntry> = None;
    for (idx, raw) in content.lines().enumerate() {
        let line = raw.trim_end_matches('\r');
        if let Some(rest) = line.strip_prefix("- cmd: ") {
            if let Some(entry) = current.take() {
                out.push(entry);
            }
            current = Some(ParsedEntry {
                line_no: idx + 1,
                timestamp_unix: 0,
                command: decode_fish(rest),
            });
        } else if let Some(rest) = line.trim_start().strip_prefix("when:") {
            if let Some(entry) = current.as_mut() {
                entry.timestamp_unix = rest.trim().parse().unwrap_or(0);
            }
        }
    }
    if let Some(entry) = current {
        out.push(entry);
    }
    out
}

fn parse_plain(content: &str) -> Vec<ParsedEntry> {
    let mut out = Vec::new();
    for (idx, raw) in content.lines().enumerate() {
        let line = raw.trim_end_matches('\r');
        if line.trim().is_empty() {
            continue;
        }
        out.push(ParsedEntry {
            line_no: idx + 1,
            timestamp_unix: 0,
            command: line.to_string(),
        });
    }
    out
}

fn parse_history(shell: &str, content: &str) -> Vec<ParsedEntry> {
    let content = content.strip_prefix('\u{feff}').unwrap_or(content);
    match shell {
        "bash" => parse_bash(content),
        "zsh" => parse_zsh(content),
        "fish" => parse_fish(content),
        _ => parse_plain(content),
    }
}

// ---------- page budgeting ----------

fn entry_json_len(entry: &HistoryEntry) -> usize {
    serde_json::to_string(entry).map(|s| s.len()).unwrap_or(0) + 1
}

fn apply_command_limit(entry: &mut HistoryEntry) -> bool {
    let (cut, truncated) = truncate_utf8(&entry.command, MAX_COMMAND_BYTES);
    if truncated {
        entry.command = cut.to_string();
    }
    entry.truncated |= truncated;
    truncated
}

fn fit_entry(
    parsed: &ParsedEntry,
    candidate: &HistoryFile,
    entry_index: usize,
    remaining: usize,
) -> Option<(HistoryEntry, usize, bool)> {
    let mut entry = HistoryEntry {
        user: candidate.user.clone(),
        shell: candidate.shell.to_string(),
        source_path: candidate.path.clone(),
        entry_index,
        line_no: parsed.line_no,
        timestamp_unix: parsed.timestamp_unix,
        command: parsed.command.clone(),
        truncated: false,
    };
    let was_truncated = apply_command_limit(&mut entry);
    let size = entry_json_len(&entry);
    if size <= remaining {
        return Some((entry, size, was_truncated));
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
        let parsed = parse_history(candidate.shell, &content);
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
        assert_eq!(parse_cursor("3:17"), (3, 17));
        assert_eq!(parse_cursor("bogus"), (0, 0));
        assert_eq!(format_cursor(3, 17), "3:17");
    }

    #[test]
    fn bash_parses_timestamps() {
        let raw = "#1700000000\necho hello\nls -la\n#1700000050\npwd\n";
        let got = parse_bash(raw);
        assert_eq!(got.len(), 3);
        assert_eq!(got[0].command, "echo hello");
        assert_eq!(got[0].timestamp_unix, 1_700_000_000);
        assert_eq!(got[2].timestamp_unix, 1_700_000_050);
    }

    #[test]
    fn zsh_extended_parses_timestamp_and_multiline() {
        let raw = ": 1700000000:0;echo one\n: 1700000010:1;echo two \\\ncontinued\nplain line\n";
        let got = parse_zsh(raw);
        assert_eq!(got.len(), 2);
        assert_eq!(got[0].command, "echo one");
        assert_eq!(got[1].command, "echo two \\\ncontinued\nplain line");
        assert_eq!(got[1].timestamp_unix, 1_700_000_010);
    }

    #[test]
    fn fish_parses_cmd_when_and_escapes() {
        let raw =
            "- cmd: echo hello\\nworld\n  when: 1700000123\n- cmd: ls\\t-la\n  when: 1700000124\n";
        let got = parse_fish(raw);
        assert_eq!(got.len(), 2);
        assert_eq!(got[0].command, "echo hello\nworld");
        assert_eq!(got[0].timestamp_unix, 1_700_000_123);
        assert_eq!(got[1].command, "ls\t-la");
    }

    #[test]
    fn plain_skips_blank_and_strips_cr() {
        let got = parse_plain("one\r\n\r\ntwo\r\n");
        assert_eq!(got.len(), 2);
        assert_eq!(got[0].command, "one");
        assert_eq!(got[1].command, "two");
    }

    #[test]
    fn passwd_homes_keeps_users_and_var_root_only() {
        let raw = "root:*:0:0:System Administrator:/var/root:/bin/sh\ndaemon:*:1:1:x:/var/empty:/usr/bin/false\nalice:*:501:20:Alice:/Users/alice:/bin/zsh\n";
        let homes = parse_passwd_homes(raw);
        assert_eq!(
            homes,
            vec![
                ("root".to_string(), "/var/root".to_string()),
                ("alice".to_string(), "/Users/alice".to_string()),
            ]
        );
    }

    #[test]
    fn build_candidates_includes_users_homes_and_is_sorted() {
        let passwd = "root:*:0:0:x:/var/root:/bin/sh\n";
        let extra = vec![("/Users/alice".to_string(), "alice".to_string())];
        let got = build_candidates(passwd, &extra);
        assert!(got
            .iter()
            .any(|c| c.path == "/var/root/.bash_history" && c.user == "root" && c.shell == "bash"));
        assert!(got.iter().any(|c| c.path == "/Users/alice/.zsh_history"
            && c.user == "alice"
            && c.shell == "zsh"));
        assert!(got
            .iter()
            .any(|c| c.path == "/Users/alice/.local/share/fish/fish_history" && c.shell == "fish"));
        let mut sorted = got.clone();
        sorted.sort_by(|a, b| a.path.cmp(&b.path));
        assert_eq!(
            got.iter().map(|c| c.path.clone()).collect::<Vec<_>>(),
            sorted.iter().map(|c| c.path.clone()).collect::<Vec<_>>()
        );
    }

    #[test]
    fn guess_shell_maps_session_files_to_zsh() {
        assert_eq!(guess_shell("bash-20240101.history", "plain"), "bash");
        assert_eq!(guess_shell("zsh-session.history", "plain"), "zsh");
        assert_eq!(guess_shell("mystery", "zsh"), "zsh");
    }

    #[test]
    fn fit_entry_truncates_oversized_command_for_first_entry() {
        let candidate = HistoryFile {
            path: "/Users/a/.bash_history".to_string(),
            user: "a".to_string(),
            shell: "bash",
        };
        let parsed = ParsedEntry {
            line_no: 1,
            timestamp_unix: 0,
            command: "x".repeat(MAX_COMMAND_BYTES + 5000),
        };
        let (entry, size, trunc) = fit_entry(&parsed, &candidate, 0, 4096).unwrap();
        assert!(size <= 4096 && trunc && entry.truncated);
        assert!(entry.command.len() < parsed.command.len());
    }

    #[test]
    fn truncate_utf8_respects_multibyte_boundary() {
        let (cut, truncated) = truncate_utf8("ééé", 3);
        assert_eq!(cut, "é");
        assert!(truncated);
    }
}
