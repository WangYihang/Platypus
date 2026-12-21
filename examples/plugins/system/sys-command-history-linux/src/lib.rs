// sys-command-history-linux — collect user shell/REPL command history.
//
// A single cursor-paginated RPC walks a deterministic list of history
// files derived from /etc/passwd, /root and /home/*. Each history file
// is parsed into entries; the opaque cursor is "<file_index>:<entry_index>"
// so a page can stop in the middle of a large history and resume
// exactly where it left off without resending earlier entries.

// The plugin entry points and host calls only exist on wasm32, so a
// native `cargo test` build sees everything they use as dead code.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code, unused_imports))]

use extism_pdk::*;
use serde::{Deserialize, Serialize};
use std::collections::{BTreeMap, BTreeSet};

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

// ---------- wire shapes ----------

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
    home: String,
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

// (relative path under home, shell label)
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

// guess_shell maps a history filename to the parser format. Used for
// extra files discovered by name in a home directory (e.g. a custom
// `.my_zsh_history`, `.bash_history` variants, or `.zsh_sessions/*.history`).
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
fn fs_read_opt(path: &str) -> Result<String, String> {
    fs_read(path)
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

// Home fields that mean "no home directory".
const NO_HOME: &[&str] = &["/", "/nonexistent", "/dev/null"];

fn has_login_shell(shell: &str) -> bool {
    let name = shell.trim().rsplit('/').next().unwrap_or("");
    !matches!(name, "nologin" | "false" | "sync" | "shutdown" | "halt")
}

/// parse_passwd_homes returns (user, home) for every account in
/// /etc/passwd with a home directory, wherever it is (#512): service
/// accounts such as postgres (/var/lib/postgresql) or www-data
/// (/var/www) included, as an intruder's commands often end up there.
/// Several accounts can share a home (bin, sys and sync often use
/// /bin): the first one with a login shell names it, else the first.
fn parse_passwd_homes(raw: &str) -> Vec<(String, String)> {
    let mut by_home: BTreeMap<String, (String, bool)> = BTreeMap::new();
    for line in raw.lines() {
        let cols: Vec<&str> = line.split(':').collect();
        if cols.len() < 6 {
            continue;
        }
        let user = cols[0].trim();
        let home = cols[5].trim();
        let home = if home.len() > 1 {
            home.trim_end_matches('/')
        } else {
            home
        };
        if user.is_empty() || !home.starts_with('/') || NO_HOME.contains(&home) {
            continue;
        }
        let login = has_login_shell(cols.get(6).copied().unwrap_or(""));
        match by_home.get(home) {
            Some((_, true)) => continue,
            Some((_, false)) if !login => continue,
            _ => {}
        }
        by_home.insert(home.to_string(), (user.to_string(), login));
    }
    by_home
        .into_iter()
        .map(|(home, (user, _))| (user, home))
        .collect()
}

/// home_map merges the /etc/passwd homes with /root and the
/// directories found under /home, keyed by home.
fn home_map(passwd_raw: &str, extra_homes: &[(String, String)]) -> BTreeMap<String, String> {
    let mut homes: BTreeMap<String, String> = BTreeMap::new();
    for (user, home) in parse_passwd_homes(passwd_raw) {
        homes.insert(home, user);
    }
    homes
        .entry("/root".to_string())
        .or_insert_with(|| "root".to_string());
    for (home, user) in extra_homes {
        homes.entry(home.clone()).or_insert_with(|| user.clone());
    }
    homes
}

fn build_candidates(passwd_raw: &str, extra_homes: &[(String, String)]) -> Vec<HistoryFile> {
    let mut by_path: BTreeMap<String, HistoryFile> = BTreeMap::new();
    for (home, user) in home_map(passwd_raw, extra_homes) {
        for (rel, shell) in HISTORY_FILES {
            let path = format!("{home}/{rel}");
            by_path.entry(path.clone()).or_insert_with(|| HistoryFile {
                path,
                user: user.clone(),
                home: home.clone(),
                shell,
            });
        }
    }
    by_path.into_values().collect()
}

#[cfg(target_arch = "wasm32")]
fn add_discovered_files(by_path: &mut BTreeMap<String, HistoryFile>, home: &str, user: &str) {
    // Top-level files whose name contains "history" catch custom
    // HISTFILE names (e.g. `.my_zsh_history`) in addition to the
    // explicit standard list above.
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
                home: home.to_string(),
                shell,
            });
        }
    }
    // zsh writes per-session history files under ~/.zsh_sessions that
    // can hold commands not yet flushed to ~/.zsh_history.
    if let Ok(entries) = list_entries(&format!("{home}/.zsh_sessions"), 1000) {
        for entry in entries {
            if entry.is_dir || !entry.name.to_ascii_lowercase().contains("history") {
                continue;
            }
            let path = format!("{home}/.zsh_sessions/{}", entry.name);
            by_path.entry(path.clone()).or_insert_with(|| HistoryFile {
                path,
                user: user.to_string(),
                home: home.to_string(),
                shell: "zsh",
            });
        }
    }
}

/// history_file_candidates returns the files to read, and why
/// /etc/passwd could not be read, if it could not.
#[cfg(target_arch = "wasm32")]
fn history_file_candidates() -> (Vec<HistoryFile>, Option<String>) {
    let (passwd, passwd_err) = match fs_read_opt("/etc/passwd") {
        Ok(raw) => (raw, None),
        Err(err) => (String::new(), Some(err)),
    };
    let mut extra = Vec::new();
    if let Ok(entries) = list_entries("/home", MAX_DIR_ENTRIES) {
        for entry in entries {
            if !entry.is_dir || entry.name.starts_with('.') {
                continue;
            }
            extra.push((format!("/home/{}", entry.name), entry.name));
        }
    }
    let mut by_path: BTreeMap<String, HistoryFile> = build_candidates(&passwd, &extra)
        .into_iter()
        .map(|f| (f.path.clone(), f))
        .collect();
    // Listing a home outside the directory scope (/home, /root) is
    // refused, so custom-named history files are only found there; the
    // standard names above are read wherever the home is.
    for (home, user) in home_map(&passwd, &extra) {
        add_discovered_files(&mut by_path, &home, &user);
    }
    (by_path.into_values().collect(), passwd_err)
}

// ---------- pure history parsers ----------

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
    // Even after trimming to MAX_COMMAND_BYTES it does not fit this
    // page. If it is the first entry of the page, shrink the command
    // further so the call still makes progress; otherwise leave it for
    // the next page.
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
        let shrunk = cut.to_string();
        entry.command = shrunk;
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
    push_note(errors, format!("{path}: {err}"));
}

fn push_note(errors: &mut Vec<String>, mut msg: String) {
    if errors.len() >= MAX_ERRORS {
        return;
    }
    if msg.len() > MAX_ERROR_LEN {
        let mut end = MAX_ERROR_LEN;
        while end > 0 && !msg.is_char_boundary(end) {
            end -= 1;
        }
        msg.truncate(end);
    }
    errors.push(msg);
}

/// read_error_note says why a history file was not read, with a key
/// that folds the notes of one home into one, or None when there is
/// nothing to report: the file does not exist. Every other failure is
/// reported (#512) so a missing history is never silent.
fn read_error_note(candidate: &HistoryFile, err: &str) -> Option<(String, String)> {
    let lower = err.to_ascii_lowercase();
    if lower.contains("no such file") || lower.contains("not a directory") {
        return None;
    }
    let (home, user) = (&candidate.home, &candidate.user);
    if lower.contains("permission denied") {
        let msg = format!("{home} (user {user}): permission denied, history not collected");
        return Some((format!("denied {home}"), msg));
    }
    if lower.contains("capability_denied") {
        let msg = format!(
            "{}: outside the plugin's read scope (a symlink out of it?), not read",
            candidate.path
        );
        return Some((format!("scope {home}"), msg));
    }
    Some((candidate.path.clone(), format!("{}: {err}", candidate.path)))
}

/// PageNotes collects a page's errors, one per key.
#[derive(Default)]
struct PageNotes {
    errors: Vec<String>,
    seen: BTreeSet<String>,
}

impl PageNotes {
    fn read_failed(&mut self, candidate: &HistoryFile, err: &str) {
        if let Some((key, msg)) = read_error_note(candidate, err) {
            if self.seen.insert(key) {
                push_note(&mut self.errors, msg);
            }
        }
    }
}

#[cfg(target_arch = "wasm32")]
fn collect_history_page(req: CollectHistoryRequest) -> CollectHistoryResponse {
    let max_entries = clamp_entries(req.max_entries);
    let max_bytes = clamp_bytes(req.max_bytes);
    let (mut file_idx, mut entry_offset) = parse_cursor(&req.cursor);
    let (candidates, passwd_err) = history_file_candidates();
    let files_total = candidates.len();
    let mut entries: Vec<HistoryEntry> = Vec::new();
    let mut bytes_used = 64usize;
    let mut truncated = false;
    let mut notes = PageNotes::default();
    if let (Some(err), true) = (passwd_err, req.cursor.is_empty()) {
        push_error(&mut notes.errors, "/etc/passwd", &err);
    }
    let mut files_scanned = 0usize;
    let mut done = true;

    while file_idx < candidates.len() {
        let candidate = &candidates[file_idx];
        let content = match fs_read_opt(&candidate.path) {
            Ok(c) => c,
            Err(err) => {
                truncated |= err.contains("file_too_large");
                notes.read_failed(candidate, &err);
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
            let parsed_entry = &parsed[entry_offset];
            match fit_entry(parsed_entry, candidate, entry_offset, remaining) {
                Some((entry, size, trunc)) => {
                    truncated |= trunc;
                    entries.push(entry);
                    bytes_used += size;
                    entry_offset += 1;
                }
                None => {
                    if entries.is_empty() {
                        // Not enough room even for an empty command; skip
                        // this entry so the caller can never loop forever.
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
        errors: notes.errors,
    }
}

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn collect_history(req: Json<CollectHistoryRequest>) -> FnResult<String> {
    let resp = collect_history_page(req.0);
    Ok(serde_json::to_string(&resp)?)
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
        assert_eq!(got[0].line_no, 2);
        assert_eq!(got[1].command, "ls -la");
        assert_eq!(got[1].timestamp_unix, 0);
        assert_eq!(got[2].command, "pwd");
        assert_eq!(got[2].timestamp_unix, 1_700_000_050);
    }

    #[test]
    fn zsh_extended_parses_timestamp_and_multiline() {
        let raw = ": 1700000000:0;echo one\n: 1700000010:1;echo two \\\ncontinued\nplain line\n";
        let got = parse_zsh(raw);
        assert_eq!(got.len(), 2);
        assert_eq!(got[0].command, "echo one");
        assert_eq!(got[0].timestamp_unix, 1_700_000_000);
        assert_eq!(got[1].command, "echo two \\\ncontinued\nplain line");
        assert_eq!(got[1].timestamp_unix, 1_700_000_010);
        assert_eq!(got[1].line_no, 2);
    }

    #[test]
    fn zsh_plain_falls_back_to_line_per_command() {
        let got = parse_zsh("ls -la\ncd /tmp\n\npwd\n");
        assert_eq!(got.len(), 3);
        assert_eq!(got[0].command, "ls -la");
        assert_eq!(got[2].command, "pwd");
    }

    #[test]
    fn fish_parses_cmd_when_and_escapes() {
        let raw =
            "- cmd: echo hello\\nworld\n  when: 1700000123\n- cmd: ls\\t-la\n  when: 1700000124\n";
        let got = parse_fish(raw);
        assert_eq!(got.len(), 2);
        assert_eq!(got[0].command, "echo hello\nworld");
        assert_eq!(got[0].timestamp_unix, 1_700_000_123);
        assert_eq!(got[0].line_no, 1);
        assert_eq!(got[1].command, "ls\t-la");
        assert_eq!(got[1].timestamp_unix, 1_700_000_124);
    }

    #[test]
    fn plain_skips_blank_and_strips_cr() {
        let got = parse_plain("one\r\n\r\ntwo\r\n");
        assert_eq!(got.len(), 2);
        assert_eq!(got[0].command, "one");
        assert_eq!(got[1].command, "two");
    }

    #[test]
    fn build_candidates_includes_homes_and_is_sorted() {
        let passwd = "root:x:0:0:root:/root:/bin/bash\nnix:x:999:999:nix:/nonexistent:/bin/false\nalice:x:1000:1000:a:/home/alice:/bin/zsh\n";
        let extra = vec![("/home/bob".to_string(), "bob".to_string())];
        let got = build_candidates(passwd, &extra);
        assert!(got
            .iter()
            .any(|c| c.path == "/root/.bash_history" && c.user == "root" && c.shell == "bash"));
        assert!(got.iter().any(|c| c.path == "/home/alice/.zsh_history"
            && c.user == "alice"
            && c.shell == "zsh"));
        assert!(got
            .iter()
            .any(|c| c.path == "/home/bob/.local/share/fish/fish_history" && c.shell == "fish"));
        assert!(!got.iter().any(|c| c.path.starts_with("/nonexistent")));
        let mut sorted = got.clone();
        sorted.sort_by(|a, b| a.path.cmp(&b.path));
        assert_eq!(
            got.iter().map(|c| c.path.clone()).collect::<Vec<_>>(),
            sorted.iter().map(|c| c.path.clone()).collect::<Vec<_>>()
        );
    }

    #[test]
    fn fit_entry_truncates_oversized_command_for_first_entry() {
        let candidate = HistoryFile {
            path: "/home/a/.bash_history".to_string(),
            user: "a".to_string(),
            home: "/home/a".to_string(),
            shell: "bash",
        };
        let parsed = ParsedEntry {
            line_no: 1,
            timestamp_unix: 0,
            command: "x".repeat(MAX_COMMAND_BYTES + 5000),
        };
        let (entry, size, trunc) = fit_entry(&parsed, &candidate, 0, 4096).unwrap();
        assert!(size <= 4096);
        assert!(trunc);
        assert!(entry.truncated);
        assert!(entry.command.len() < parsed.command.len());
    }

    #[test]
    fn fit_entry_refuses_when_remaining_too_small() {
        let candidate = HistoryFile {
            path: "/root/.bash_history".to_string(),
            user: "root".to_string(),
            home: "/root".to_string(),
            shell: "bash",
        };
        let parsed = ParsedEntry {
            line_no: 1,
            timestamp_unix: 0,
            command: "echo hi".to_string(),
        };
        assert!(fit_entry(&parsed, &candidate, 0, 8).is_none());
    }

    #[test]
    fn truncate_utf8_respects_multibyte_boundary() {
        let s = "ééé"; // 6 bytes
        let (cut, truncated) = truncate_utf8(s, 3);
        assert_eq!(cut, "é");
        assert!(truncated);
    }
    const PASSWD: &str = "root:x:0:0:root:/root:/bin/bash
daemon:x:1:1:daemon:/usr/sbin:/usr/sbin/nologin
bin:x:2:2:bin:/bin:/usr/sbin/nologin
sync:x:4:65534:sync:/bin:/bin/sync
www-data:x:33:33:www-data:/var/www/:/usr/sbin/nologin
nobody:x:65534:65534:nobody:/nonexistent:/usr/sbin/nologin
systemd-network:x:998:998:systemd Network Management:/:/usr/sbin/nologin
postgres:x:105:111:PostgreSQL administrator:/var/lib/postgresql:/bin/bash
app:x:1001:1001::/srv/app:
odd:x:1002:1002::relative/home:/bin/sh
alice:x:1000:1000:a:/home/alice:/bin/zsh
";

    #[test]
    fn parse_passwd_homes_keeps_homes_outside_home_and_root() {
        let homes = parse_passwd_homes(PASSWD);
        let want: Vec<(String, String)> = [
            ("bin", "/bin"),
            ("alice", "/home/alice"),
            ("root", "/root"),
            ("app", "/srv/app"),
            ("daemon", "/usr/sbin"),
            ("postgres", "/var/lib/postgresql"),
            ("www-data", "/var/www"),
        ]
        .iter()
        .map(|(u, h)| (u.to_string(), h.to_string()))
        .collect();
        assert_eq!(homes, want);
    }

    #[test]
    fn parse_passwd_homes_prefers_a_login_shell_for_a_shared_home() {
        let raw = "svc:x:10:10::/opt/shared:/usr/sbin/nologin\nops:x:11:11::/opt/shared:/bin/bash\nlate:x:12:12::/opt/shared:/bin/sh\n";
        assert_eq!(
            parse_passwd_homes(raw),
            vec![("ops".to_string(), "/opt/shared".to_string())]
        );
        assert!(has_login_shell(""));
        assert!(has_login_shell("/usr/bin/fish"));
        assert!(!has_login_shell("/bin/false"));
        assert!(!has_login_shell("/sbin/nologin"));
    }

    #[test]
    fn build_candidates_covers_service_account_homes() {
        let got = build_candidates(PASSWD, &[]);
        let pg = got
            .iter()
            .find(|c| c.path == "/var/lib/postgresql/.psql_history")
            .expect("postgres psql history is a candidate");
        assert_eq!(
            (pg.user.as_str(), pg.home.as_str(), pg.shell),
            ("postgres", "/var/lib/postgresql", "psql")
        );
        assert!(got
            .iter()
            .any(|c| c.path == "/var/www/.bash_history" && c.user == "www-data"));
        assert!(got
            .iter()
            .any(|c| c.path == "/srv/app/.bash_history" && c.user == "app"));
        assert!(!got
            .iter()
            .any(|c| c.path.starts_with("//") || c.path.starts_with("/nonexistent")));
        assert!(!got.iter().any(|c| c.path.starts_with("relative")));
    }

    /// Every candidate a passwd home can produce must be inside the
    /// manifest's fs.read scope, or the agent refuses to read it.
    #[test]
    fn manifest_scope_covers_every_standard_history_file() {
        let manifest = include_str!("../plugin.yaml");
        let paths: Vec<&str> = manifest
            .lines()
            .map(str::trim)
            .filter_map(|l| l.strip_prefix("- /"))
            .collect();
        for (rel, _) in HISTORY_FILES {
            let glob = format!("**/{rel}");
            assert!(paths.contains(&glob.as_str()), "fs.read misses /{glob}");
        }
        for need in ["etc/passwd", "home", "root"] {
            assert!(paths.contains(&need), "fs.read misses /{need}");
        }
        assert!(
            !paths.contains(&"etc"),
            "fs.read should be /etc/passwd, not all of /etc"
        );
    }

    fn candidate(home: &str, rel: &str) -> HistoryFile {
        HistoryFile {
            path: format!("{home}/{rel}"),
            user: "postgres".to_string(),
            home: home.to_string(),
            shell: "bash",
        }
    }

    #[test]
    fn read_errors_are_reported_once_per_home_and_missing_files_are_not() {
        let mut notes = PageNotes::default();
        let home = "/var/lib/postgresql";
        let bash = candidate(home, ".bash_history");
        notes.read_failed(
            &bash,
            "open: open /var/lib/postgresql/.bash_history: no such file or directory",
        );
        assert!(notes.errors.is_empty());
        notes.read_failed(
            &bash,
            "open: open /var/lib/postgresql/.bash_history: permission denied",
        );
        notes.read_failed(
            &candidate(home, ".psql_history"),
            "open: open x: permission denied",
        );
        assert_eq!(
            notes.errors,
            vec![
                "/var/lib/postgresql (user postgres): permission denied, history not collected"
                    .to_string()
            ]
        );
        notes.read_failed(
            &candidate("/srv/app", ".bash_history"),
            "capability_denied: path_not_in_allowlist",
        );
        assert_eq!(
            notes.errors[1],
            "/srv/app/.bash_history: outside the plugin's read scope (a symlink out of it?), not read"
        );
        notes.read_failed(
            &candidate("/root", ".zsh_history"),
            "file_too_large: size=9 max=4",
        );
        assert_eq!(
            notes.errors[2],
            "/root/.zsh_history: file_too_large: size=9 max=4"
        );
        for i in 0..40 {
            notes.read_failed(
                &candidate(&format!("/h{i}"), ".x"),
                "open: permission denied",
            );
        }
        assert_eq!(notes.errors.len(), MAX_ERRORS);
    }
}
