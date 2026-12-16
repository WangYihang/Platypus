// sys-cron-linux — read every standard cron source on the host and
// flatten them into a list of CronJob rows. Pure file reads; no
// shell-out. Five distinct source kinds, each with its own parser:
//
//   /etc/crontab                  crontab format with user field
//   /etc/cron.d/*                 same shape as /etc/crontab
//   /var/spool/cron/{crontabs,}/* per-user crontab (no user field;
//                                 user comes from filename)
//   /etc/cron.{hourly,daily,weekly,monthly}/*  run-parts scripts
//   /etc/anacrontab               anacron format

// The plugin entry points and host calls only exist on wasm32, so a
// native `cargo test` build sees everything they use as dead code.
// The wasm build still reports real dead code.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code, unused_imports))]

use extism_pdk::*;
use serde::{Deserialize, Serialize};

#[cfg(target_arch = "wasm32")]
#[host_fn("platypus")]
extern "ExtismHost" {
    fn host_fs_read(path: String) -> Json<Envelope>;
    fn host_fs_listdir_page(req: String) -> Json<Envelope>;
}

// ---- host logging ----
//
// host_log is the agent's plugin log (shown per plugin in the UI). It
// takes (level: i32, msg offset: i64), which #[host_fn] cannot
// express (it passes every argument as a memory offset), so it is
// declared as a raw import.
#[cfg(target_arch = "wasm32")]
#[link(wasm_import_module = "platypus")]
extern "C" {
    fn host_log(level: i32, msg: u64) -> i32;
}

#[cfg(target_arch = "wasm32")]
const LOG_LEVEL_WARN: i32 = 2;

// log_host_error records why a host call failed instead of silently
// returning no data. A missing file is normal (the plugin probes
// optional paths, and processes exit mid-walk), so ENOENT is not
// logged. Each distinct message is logged once per plugin instance,
// up to 256 messages, so walking /proc cannot flood the log.
#[cfg(target_arch = "wasm32")]
fn log_host_error(call: &str, path: &str, error: &str) {
    use std::cell::RefCell;
    use std::collections::HashSet;
    thread_local! {
        static LOGGED: RefCell<HashSet<String>> = RefCell::new(HashSet::new());
    }
    if error.contains("no such file or directory") {
        return;
    }
    let msg = format!("{} {}: {}", call, path, error);
    let first = LOGGED.with(|logged| {
        let mut logged = logged.borrow_mut();
        logged.len() < 256 && logged.insert(msg.clone())
    });
    if !first {
        return;
    }
    if let Ok(mem) = Memory::from_bytes(msg.as_bytes()) {
        unsafe {
            host_log(LOG_LEVEL_WARN, mem.offset());
        }
        mem.free();
    }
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
struct DirEntryJSON {
    name: String,
    #[serde(default)]
    is_dir: bool,
}

// ---- request / response wire shapes ----

#[derive(Deserialize, Default)]
struct ListRequest {
    #[serde(default)]
    include_disabled: bool,
}

#[derive(Serialize, Default)]
struct ListResponse {
    jobs: Vec<CronJob>,
    #[serde(skip_serializing_if = "String::is_empty")]
    error: String,
}

#[derive(Serialize, Default, Debug, PartialEq)]
struct CronJob {
    source: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    user: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    schedule: String,
    command: String,
    kind: String,
    #[serde(rename = "lineNo", skip_serializing_if = "is_zero_u32")]
    line_no: u32,
    enabled: bool,
}

fn is_zero_u32(n: &u32) -> bool {
    *n == 0
}

// ---- entry point ----

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn list_cron_jobs(req: Json<ListRequest>) -> FnResult<String> {
    let r = req.0;
    let mut jobs = Vec::new();

    // /etc/crontab — system crontab WITH user field.
    if let Some(body) = read_string("/etc/crontab") {
        jobs.extend(parse_system_crontab("/etc/crontab", &body, "system_crontab"));
    }
    // /etc/cron.d/* — same shape.
    for_each_dir_entry_sorted("/etc/cron.d", MAX_DIR_ENTRIES, |e| {
        if !e.is_dir && !e.name.starts_with('.') {
            let path = format!("/etc/cron.d/{}", e.name);
            if let Some(body) = read_string(&path) {
                jobs.extend(parse_system_crontab(&path, &body, "cron_d"));
            }
        }
        true
    });
    // /var/spool/cron/crontabs/* — Debian/Ubuntu per-user.
    jobs.extend(read_user_crontabs("/var/spool/cron/crontabs"));
    // /var/spool/cron/* — RHEL/Fedora per-user. Skip the
    // "crontabs" subdir we already handled above.
    jobs.extend(read_user_crontabs("/var/spool/cron"));
    // /etc/cron.{hourly,daily,weekly,monthly}/* — run-parts.
    for cadence in &["hourly", "daily", "weekly", "monthly"] {
        let dir = format!("/etc/cron.{cadence}");
        for_each_dir_entry_sorted(&dir, MAX_DIR_ENTRIES, |e| {
            if !e.is_dir && !e.name.starts_with('.') {
                jobs.push(CronJob {
                    source: dir.clone(),
                    user: "root".to_string(),
                    schedule: (*cadence).to_string(),
                    command: format!("{dir}/{}", e.name),
                    kind: "run_parts".to_string(),
                    line_no: 0,
                    enabled: true,
                });
            }
            true
        });
    }
    // /etc/anacrontab — anacron schedules.
    if let Some(body) = read_string("/etc/anacrontab") {
        jobs.extend(parse_anacrontab(&body));
    }

    if !r.include_disabled {
        jobs.retain(|j| j.enabled);
    }

    Ok(serde_json::to_string(&ListResponse {
        jobs,
        error: String::new(),
    })?)
}

#[cfg(target_arch = "wasm32")]
fn read_user_crontabs(dir: &str) -> Vec<CronJob> {
    let mut out = Vec::new();
    for_each_dir_entry_sorted(dir, MAX_DIR_ENTRIES, |e| {
        if e.is_dir || e.name.starts_with('.') {
            return true;
        }
        // Skip the "crontabs" subdir on Debian when we're walking
        // /var/spool/cron itself — the user listing lives one level
        // deeper there. (Debian: /var/spool/cron/crontabs/<user>;
        // RHEL: /var/spool/cron/<user>.)
        if dir == "/var/spool/cron" && e.name == "crontabs" {
            return true;
        }
        let path = format!("{dir}/{}", e.name);
        if let Some(body) = read_string(&path) {
            out.extend(parse_user_crontab(&path, &e.name, &body));
        }
        true
    });
    out
}

// ---- parsers (pure, host-testable) ----

// parse_system_crontab handles the format used by /etc/crontab and
// /etc/cron.d/*: each non-comment line is
//   <minute> <hour> <dom> <mon> <dow> <user> <command>
// or a shorthand `@<keyword> <user> <command>` (where <keyword>
// is reboot/yearly/monthly/weekly/daily/hourly). Comments and
// VAR=value lines are skipped. include_disabled rerouting happens
// in the caller; the parser sets enabled=true for live lines and
// scans commented lines as enabled=false (so disabled-job audits
// can find them).
fn parse_system_crontab(path: &str, body: &str, kind: &str) -> Vec<CronJob> {
    let mut out = Vec::new();
    for (i, raw) in body.lines().enumerate() {
        let (text, enabled) = strip_comment_marker(raw);
        let trimmed = text.trim();
        if trimmed.is_empty() || is_var_assignment(trimmed) {
            continue;
        }
        let (schedule, after) = match split_schedule(trimmed) {
            Some(p) => p,
            None => continue,
        };
        // Next token is user, rest is command.
        let after = after.trim_start();
        let space = match after.find(char::is_whitespace) {
            Some(i) => i,
            None => continue,
        };
        let user = after[..space].to_string();
        let command = after[space..].trim().to_string();
        if command.is_empty() {
            continue;
        }
        out.push(CronJob {
            source: path.to_string(),
            user,
            schedule,
            command,
            kind: kind.to_string(),
            line_no: (i + 1) as u32,
            enabled,
        });
    }
    out
}

// parse_user_crontab is the same as parse_system_crontab minus the
// user field — the user comes from the filename.
fn parse_user_crontab(path: &str, user: &str, body: &str) -> Vec<CronJob> {
    let mut out = Vec::new();
    for (i, raw) in body.lines().enumerate() {
        let (text, enabled) = strip_comment_marker(raw);
        let trimmed = text.trim();
        if trimmed.is_empty() || is_var_assignment(trimmed) {
            continue;
        }
        let (schedule, after) = match split_schedule(trimmed) {
            Some(p) => p,
            None => continue,
        };
        let command = after.trim().to_string();
        if command.is_empty() {
            continue;
        }
        out.push(CronJob {
            source: path.to_string(),
            user: user.to_string(),
            schedule,
            command,
            kind: "crontab".to_string(),
            line_no: (i + 1) as u32,
            enabled,
        });
    }
    out
}

// parse_anacrontab handles /etc/anacrontab. Format:
//   <period_days> <delay_minutes> <job_id> <command>
// plus VAR=value assignments + comments. Periods can be the
// symbolic "@daily"/"@weekly"/"@monthly".
fn parse_anacrontab(body: &str) -> Vec<CronJob> {
    let mut out = Vec::new();
    for (i, raw) in body.lines().enumerate() {
        let (text, enabled) = strip_comment_marker(raw);
        let trimmed = text.trim();
        if trimmed.is_empty() || is_var_assignment(trimmed) {
            continue;
        }
        // Anacron lines have at least 4 tokens.
        let parts: Vec<&str> = trimmed.splitn(4, char::is_whitespace).collect();
        if parts.len() < 4 {
            continue;
        }
        let schedule = format!("{} (delay {}min)", parts[0], parts[1]);
        let job_id = parts[2].to_string();
        let command = parts[3].trim().to_string();
        if command.is_empty() {
            continue;
        }
        out.push(CronJob {
            source: "/etc/anacrontab".to_string(),
            user: "root".to_string(),
            schedule,
            command: format!("[{job_id}] {command}"),
            kind: "anacron".to_string(),
            line_no: (i + 1) as u32,
            enabled,
        });
    }
    out
}

// strip_comment_marker peels a leading `#` off the line if present
// and reports whether the line was a live entry. Trailing inline
// comments (after the command) are preserved — cron interprets a
// `#` mid-command literally, so peeling them would corrupt the
// command. Returns (text-without-leading-#, enabled).
fn strip_comment_marker(raw: &str) -> (&str, bool) {
    let trimmed_start = raw.trim_start();
    if let Some(rest) = trimmed_start.strip_prefix('#') {
        // Disabled — return the rest, less the leading whitespace.
        // Heuristic: if the rest doesn't look like a job
        // (no schedule), parse_* will skip it anyway.
        return (rest, false);
    }
    (raw, true)
}

fn is_var_assignment(line: &str) -> bool {
    // VAR=value lines have an `=` before any whitespace AND no
    // leading digit / `@` / `*` (which would mark a schedule).
    let bytes = line.as_bytes();
    if bytes.is_empty() {
        return false;
    }
    let first = bytes[0];
    if first == b'@' || first == b'*' || first.is_ascii_digit() {
        return false;
    }
    let eq = match line.find('=') {
        Some(i) => i,
        None => return false,
    };
    let ws = line.find(char::is_whitespace).unwrap_or(usize::MAX);
    eq < ws
}

// split_schedule peels the schedule off the front of a crontab
// line. Returns (schedule, rest) on success. Handles:
//   - "@reboot ..." / "@daily ..." / "@yearly ..." etc.
//   - "M H DOM MON DOW ..." (5 whitespace-separated fields)
fn split_schedule(line: &str) -> Option<(String, &str)> {
    let trimmed = line.trim_start();
    if trimmed.starts_with('@') {
        // Shorthand: one token, then rest.
        let space = trimmed.find(char::is_whitespace)?;
        return Some((trimmed[..space].to_string(), &trimmed[space..]));
    }
    // Five fields separated by whitespace. Walk char-by-char so the
    // schedule string preserves its original spacing.
    let mut field = 0;
    let mut prev_was_ws = true;
    let mut transitions = 0;
    let bytes = trimmed.as_bytes();
    let mut split_at = None;
    for (i, &b) in bytes.iter().enumerate() {
        let is_ws = b == b' ' || b == b'\t';
        if is_ws && !prev_was_ws {
            transitions += 1;
            field += 1;
            if field == 5 {
                split_at = Some(i);
                break;
            }
        }
        prev_was_ws = is_ws;
    }
    let split_at = split_at?;
    if transitions < 5 {
        return None;
    }
    Some((trimmed[..split_at].to_string(), &trimmed[split_at..]))
}

// ---- host helpers ----

#[cfg(target_arch = "wasm32")]
fn read_string(path: &str) -> Option<String> {
    let env: Envelope = unsafe { host_fs_read(path.to_string()).ok()?.0 };
    if !env.ok {
        log_host_error("fs_read", path, &env.error);
        return None;
    }
    env.data.as_str().map(|s| s.to_string())
}

// ---------- paginated directory listing ----------
//
// host_fs_listdir_page returns one page of a directory,
// {"entries": [...], "next_cursor": "...", "order": "..."}, with
// next_cursor empty on the last page. Walking a directory a page at a
// time keeps this plugin's memory bounded by the page size rather than
// by how many entries happen to be on disk.
//
// Walks ask for filesystem order (ORDER_FS): the agent keeps the
// directory open for the rest of this plugin call and pages straight
// from readdir, so a full walk reads each entry once instead of
// re-reading the directory for every page. An agent without it ignores
// the field and pages in name order; the cursor is opaque either way,
// so the same loop works against both.

const LISTDIR_PAGE_SIZE: usize = 1000;

// MAX_DIR_ENTRIES caps how many entries one directory walk visits.
// Past it the listing is truncated rather than failing. The config
// directories read here are held whole to sort them by name, so the
// cap also bounds that memory.
const MAX_DIR_ENTRIES: usize = 10_000;

// ORDER_FS is the "order" value asking for filesystem order; pages
// served that way carry it back.
const ORDER_FS: &str = "fs";

#[derive(Serialize)]
struct ListdirPageRequest<'a> {
    path: &'a str,
    #[serde(skip_serializing_if = "str::is_empty")]
    cursor: &'a str,
    limit: usize,
    #[serde(skip_serializing_if = "str::is_empty")]
    order: &'a str,
    // close releases the filesystem-order listing `cursor` names.
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    close: bool,
}

#[derive(Deserialize)]
struct ListdirPage<T> {
    // A named default fn, unlike a bare `default`, does not make serde
    // require T: Default.
    #[serde(default = "Vec::new")]
    entries: Vec<T>,
    #[serde(default)]
    next_cursor: String,
    // "fs" on filesystem-order pages; empty from agents that only page
    // in name order.
    #[serde(default)]
    order: String,
}

// walk_dir_pages runs the paging loop. `fetch(cursor, limit)` returns
// one page; `visit` sees each entry in the page's order and returns
// false to stop. At most `max_entries` entries are visited, and the
// last page asks only for what is left, so the returned cursor resumes
// right after the last visited entry ("" once the directory is
// exhausted or `visit` stopped the walk). A failed fetch returns its
// error; entries from earlier pages have already been visited by then.
//
// When a walk stops before the end of a filesystem-order listing,
// `fetch(cursor, 0)` releases the agent's open directory (a real page
// is never asked for with limit 0). The cursor returned then only
// means "there was more": a filesystem-order cursor dies with the
// plugin call anyway.
fn walk_dir_pages<T>(
    max_entries: usize,
    mut fetch: impl FnMut(&str, usize) -> Result<ListdirPage<T>, String>,
    mut visit: impl FnMut(T) -> bool,
) -> Result<String, String> {
    let mut cursor = String::new();
    let mut streaming = false;
    let mut seen = 0usize;
    loop {
        let limit = LISTDIR_PAGE_SIZE.min(max_entries.saturating_sub(seen));
        if limit == 0 {
            release_listing(&mut fetch, &cursor, streaming);
            return Ok(cursor);
        }
        let page = fetch(&cursor, limit)?;
        streaming = page.order == ORDER_FS;
        for e in page.entries.into_iter().take(limit) {
            seen += 1;
            if !visit(e) {
                release_listing(&mut fetch, &page.next_cursor, streaming);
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

// release_listing frees the agent-side handle of a filesystem-order
// listing that was not read to the end, so walks that stop early never
// pile up open directories. Best effort: the agent also closes it when
// the plugin call ends.
fn release_listing<T>(
    fetch: &mut impl FnMut(&str, usize) -> Result<ListdirPage<T>, String>,
    cursor: &str,
    streaming: bool,
) {
    if streaming && !cursor.is_empty() {
        let _ = fetch(cursor, 0);
    }
}

#[cfg(target_arch = "wasm32")]
fn fetch_listdir_page(
    path: &str,
    cursor: &str,
    limit: usize,
) -> Result<ListdirPage<DirEntryJSON>, String> {
    let req = serde_json::to_string(&ListdirPageRequest {
        path,
        cursor,
        limit,
        order: ORDER_FS,
        close: limit == 0,
    })
    .map_err(|e| e.to_string())?;
    let env: Envelope = unsafe { host_fs_listdir_page(req) }
        .map_err(|e| e.to_string())?
        .0;
    if !env.ok {
        return Err(env.error);
    }
    serde_json::from_value(env.data).map_err(|e| format!("decode: {e}"))
}

// for_each_dir_entry visits up to max_entries entries of path, a page
// at a time, stopping early when visit returns false. Returns false
// (after logging) when listing failed.
#[cfg(target_arch = "wasm32")]
fn for_each_dir_entry(
    path: &str,
    max_entries: usize,
    visit: impl FnMut(DirEntryJSON) -> bool,
) -> bool {
    match walk_dir_pages(max_entries, |c, l| fetch_listdir_page(path, c, l), visit) {
        Ok(_) => true,
        Err(e) => {
            log_host_error("fs_listdir_page", path, &e);
            false
        }
    }
}

// for_each_dir_entry_sorted is for_each_dir_entry with entries visited
// in name order. The listing is read in filesystem order (one pass on
// the agent), held and sorted here, so the output does not depend on
// directory order. It reads small config directories; max_entries
// bounds what is held. Entries read before a failed page are still
// visited, as with for_each_dir_entry.
#[cfg(target_arch = "wasm32")]
fn for_each_dir_entry_sorted(
    path: &str,
    max_entries: usize,
    visit: impl FnMut(DirEntryJSON) -> bool,
) -> bool {
    let mut entries = Vec::new();
    let listed = for_each_dir_entry(path, max_entries, |e| {
        entries.push(e);
        true
    });
    visit_by_name(entries, visit);
    listed
}

// visit_by_name sorts entries by name and visits them until visit
// returns false.
fn visit_by_name(mut entries: Vec<DirEntryJSON>, mut visit: impl FnMut(DirEntryJSON) -> bool) {
    entries.sort_by(|a, b| a.name.cmp(&b.name));
    for e in entries {
        if !visit(e) {
            break;
        }
    }
}

// ============================================================
// Pure-function unit tests
// ============================================================
#[cfg(test)]
mod tests {
    use super::*;

    // ---- split_schedule ----

    #[test]
    fn split_five_field_schedule() {
        let (sched, rest) = split_schedule("0 5 * * * root /usr/bin/foo").unwrap();
        assert_eq!(sched, "0 5 * * *");
        assert_eq!(rest.trim_start(), "root /usr/bin/foo");
    }

    #[test]
    fn split_shorthand_reboot() {
        let (sched, rest) = split_schedule("@reboot /usr/bin/foo").unwrap();
        assert_eq!(sched, "@reboot");
        assert_eq!(rest.trim_start(), "/usr/bin/foo");
    }

    #[test]
    fn split_shorthand_daily() {
        let (sched, rest) = split_schedule("@daily root /usr/bin/foo").unwrap();
        assert_eq!(sched, "@daily");
        assert!(rest.contains("root"));
    }

    #[test]
    fn split_too_few_fields() {
        assert!(split_schedule("0 5 * *").is_none());
    }

    #[test]
    fn split_compound_schedule_preserves_spacing() {
        // Crontab fields can contain commas, slashes, ranges.
        let (sched, _) = split_schedule("*/15 0,12 * * 1-5 root job").unwrap();
        assert_eq!(sched, "*/15 0,12 * * 1-5");
    }

    // ---- is_var_assignment ----

    #[test]
    fn var_assignment_caught() {
        assert!(is_var_assignment("PATH=/usr/bin"));
        assert!(is_var_assignment("MAILTO=ops@example.com"));
        assert!(is_var_assignment("FOO=bar=baz"));
    }

    #[test]
    fn schedule_not_var_assignment() {
        assert!(!is_var_assignment("0 5 * * * root foo"));
        assert!(!is_var_assignment("@reboot /bin/foo"));
        assert!(!is_var_assignment("*/5 * * * * foo"));
    }

    // ---- strip_comment_marker ----

    #[test]
    fn strip_comment_disabled() {
        let (text, enabled) = strip_comment_marker("# 0 5 * * * root foo");
        assert!(!enabled);
        assert_eq!(text.trim(), "0 5 * * * root foo");
    }

    #[test]
    fn strip_comment_indented() {
        let (text, enabled) = strip_comment_marker("   # 0 5 * * * root foo");
        assert!(!enabled);
        assert_eq!(text.trim(), "0 5 * * * root foo");
    }

    #[test]
    fn strip_no_comment() {
        let (text, enabled) = strip_comment_marker("0 5 * * * root foo");
        assert!(enabled);
        assert_eq!(text, "0 5 * * * root foo");
    }

    // ---- parse_system_crontab ----

    #[test]
    fn parse_etc_crontab_basic() {
        let body = "\
# /etc/crontab
SHELL=/bin/sh
PATH=/usr/local/sbin:/usr/local/bin:/sbin:/bin:/usr/sbin:/usr/bin

17 *	* * *	root    cd / && run-parts --report /etc/cron.hourly
25 6	* * *	root	test -x /usr/sbin/anacron || /etc/cron.daily-deb run
";
        let jobs = parse_system_crontab("/etc/crontab", body, "system_crontab");
        assert_eq!(jobs.len(), 2);
        assert_eq!(jobs[0].user, "root");
        assert_eq!(jobs[0].schedule, "17 *	* * *");
        assert!(jobs[0].command.contains("run-parts"));
        assert_eq!(jobs[0].kind, "system_crontab");
        assert!(jobs[0].enabled);
    }

    #[test]
    fn parse_disabled_lines_marked() {
        let body = "\
# 0 5 * * * root /usr/bin/disabled-job
0 6 * * * root /usr/bin/active-job
";
        let jobs = parse_system_crontab("/etc/crontab", body, "system_crontab");
        assert_eq!(jobs.len(), 2);
        let disabled = jobs.iter().find(|j| !j.enabled).unwrap();
        assert!(disabled.command.contains("disabled-job"));
        let active = jobs.iter().find(|j| j.enabled).unwrap();
        assert!(active.command.contains("active-job"));
    }

    #[test]
    fn parse_skips_var_lines_and_blanks() {
        let body = "\
SHELL=/bin/sh

PATH=/usr/bin
0 5 * * * root /usr/bin/foo
";
        let jobs = parse_system_crontab("/etc/crontab", body, "system_crontab");
        assert_eq!(jobs.len(), 1);
    }

    #[test]
    fn parse_shorthand_in_system_crontab() {
        let body = "@reboot root /usr/sbin/onreboot.sh\n";
        let jobs = parse_system_crontab("/etc/crontab", body, "system_crontab");
        assert_eq!(jobs.len(), 1);
        assert_eq!(jobs[0].schedule, "@reboot");
        assert_eq!(jobs[0].user, "root");
        assert!(jobs[0].command.ends_with("onreboot.sh"));
    }

    // ---- parse_user_crontab ----

    #[test]
    fn parse_user_crontab_basic() {
        let body = "\
# alice's cron
0 8 * * * /home/alice/bin/morning.sh
@daily /home/alice/bin/cleanup.sh
";
        let jobs = parse_user_crontab(
            "/var/spool/cron/crontabs/alice",
            "alice",
            body,
        );
        assert_eq!(jobs.len(), 2);
        for j in &jobs {
            assert_eq!(j.user, "alice");
            assert_eq!(j.kind, "crontab");
        }
        assert_eq!(jobs[1].schedule, "@daily");
    }

    // ---- parse_anacrontab ----

    #[test]
    fn parse_anacrontab_basic() {
        let body = "\
SHELL=/bin/sh

1	5	cron.daily	run-parts --report /etc/cron.daily
7	25	cron.weekly	run-parts --report /etc/cron.weekly
";
        let jobs = parse_anacrontab(body);
        assert_eq!(jobs.len(), 2);
        assert_eq!(jobs[0].schedule, "1 (delay 5min)");
        assert!(jobs[0].command.starts_with("[cron.daily]"));
        assert_eq!(jobs[0].user, "root");
        assert_eq!(jobs[0].kind, "anacron");
    }

    #[test]
    fn parse_anacrontab_skips_short_lines() {
        let body = "1 5 cron.daily\n";
        // Only 3 tokens — no command. Should be skipped.
        assert!(parse_anacrontab(body).is_empty());
    }
}

#[cfg(test)]
mod listdir_page_tests {
    use super::*;

    // fake_dir serves pages over a sorted name list, using the last
    // name of a page as its cursor, like the host does.
    fn fake_dir(
        names: &[&str],
        calls: &mut Vec<usize>,
        cursor: &str,
        limit: usize,
    ) -> Result<ListdirPage<String>, String> {
        calls.push(limit);
        let rest: Vec<String> = names
            .iter()
            .filter(|n| cursor.is_empty() || **n > cursor)
            .map(|n| n.to_string())
            .collect();
        let more = rest.len() > limit;
        let entries: Vec<String> = rest.into_iter().take(limit).collect();
        let next_cursor = if more {
            entries.last().cloned().unwrap_or_default()
        } else {
            String::new()
        };
        Ok(ListdirPage {
            entries,
            next_cursor,
            order: String::new(),
        })
    }

    #[test]
    fn visit_by_name_sorts_and_stops() {
        let entries: Vec<DirEntryJSON> =
            serde_json::from_str(r#"[{"name":"c"},{"name":"a"},{"name":"b"}]"#).unwrap();
        let mut got = Vec::new();
        visit_by_name(entries, |e| {
            got.push(e.name);
            got.len() < 2
        });
        assert_eq!(got, vec!["a".to_string(), "b".to_string()]);
    }

    fn names(n: usize) -> Vec<String> {
        (0..n).map(|i| format!("n{i:05}")).collect()
    }

    // fake_stream serves `names` in filesystem order (here: reversed,
    // so not name order) with index cursors, like an agent with
    // listdir_stream. Every call is recorded as (cursor, limit); limit
    // 0 is a release.
    fn fake_stream(
        names: &[String],
        calls: &mut Vec<(String, usize)>,
        cursor: &str,
        limit: usize,
    ) -> Result<ListdirPage<String>, String> {
        calls.push((cursor.to_string(), limit));
        if limit == 0 {
            return Ok(ListdirPage { entries: Vec::new(), next_cursor: String::new(), order: ORDER_FS.to_string() });
        }
        let start: usize = if cursor.is_empty() { 0 } else { cursor.trim_start_matches("h:").parse().unwrap() };
        let rev: Vec<String> = names.iter().rev().cloned().collect();
        let end = (start + limit).min(rev.len());
        let next_cursor = if end < rev.len() { format!("h:{end}") } else { String::new() };
        Ok(ListdirPage { entries: rev[start..end].to_vec(), next_cursor, order: ORDER_FS.to_string() })
    }

    #[test]
    fn fs_order_walk_sees_every_entry_once() {
        let all = names(LISTDIR_PAGE_SIZE * 2 + 5);
        let mut calls = Vec::new();
        let mut got = Vec::new();
        let cursor = walk_dir_pages(
            usize::MAX,
            |c, l| fake_stream(&all, &mut calls, c, l),
            |e| {
                got.push(e);
                true
            },
        )
        .unwrap();
        assert_eq!(cursor, "");
        assert_eq!(calls.len(), 3);
        assert!(calls.iter().all(|(_, l)| *l > 0), "no release after a full walk");
        got.sort();
        assert_eq!(got, all);
    }

    #[test]
    fn fs_order_early_stop_releases_listing() {
        let all = names(LISTDIR_PAGE_SIZE * 2);
        let mut calls = Vec::new();
        let mut seen = 0;
        walk_dir_pages(
            usize::MAX,
            |c, l| fake_stream(&all, &mut calls, c, l),
            |_| {
                seen += 1;
                seen < 3
            },
        )
        .unwrap();
        assert_eq!(calls.last().unwrap(), &(format!("h:{LISTDIR_PAGE_SIZE}"), 0));
    }

    #[test]
    fn fs_order_max_entries_releases_listing() {
        let all = names(LISTDIR_PAGE_SIZE + 50);
        let mut calls = Vec::new();
        let cursor = walk_dir_pages(LISTDIR_PAGE_SIZE, |c, l| fake_stream(&all, &mut calls, c, l), |_| true).unwrap();
        assert!(!cursor.is_empty(), "a cut listing still reports more");
        assert_eq!(calls, vec![(String::new(), LISTDIR_PAGE_SIZE), (cursor, 0)]);
    }

    #[test]
    fn name_order_never_sends_release() {
        let all = names(LISTDIR_PAGE_SIZE * 2);
        let refs: Vec<&str> = all.iter().map(|s| s.as_str()).collect();
        let mut calls = Vec::new();
        let mut seen = 0;
        walk_dir_pages(
            LISTDIR_PAGE_SIZE + 1,
            |c, l| fake_dir(&refs, &mut calls, c, l),
            |_| {
                seen += 1;
                seen < 5
            },
        )
        .unwrap();
        assert_eq!(calls, vec![LISTDIR_PAGE_SIZE]);
    }

    #[test]
    fn walks_every_page_in_order() {
        let all = names(LISTDIR_PAGE_SIZE * 2 + 5);
        let refs: Vec<&str> = all.iter().map(|s| s.as_str()).collect();
        let mut calls = Vec::new();
        let mut got = Vec::new();
        let cursor = walk_dir_pages(
            usize::MAX,
            |c, l| fake_dir(&refs, &mut calls, c, l),
            |e| {
                got.push(e);
                true
            },
        )
        .unwrap();
        assert_eq!(got, all);
        assert_eq!(cursor, "");
        assert_eq!(calls.len(), 3);
    }

    #[test]
    fn stops_at_max_entries_with_resumable_cursor() {
        let all = names(LISTDIR_PAGE_SIZE + 50);
        let refs: Vec<&str> = all.iter().map(|s| s.as_str()).collect();
        let max = LISTDIR_PAGE_SIZE + 10;
        let mut calls = Vec::new();
        let mut got = Vec::new();
        let cursor = walk_dir_pages(
            max,
            |c, l| fake_dir(&refs, &mut calls, c, l),
            |e| {
                got.push(e);
                true
            },
        )
        .unwrap();
        assert_eq!(got.len(), max);
        assert_eq!(calls, vec![LISTDIR_PAGE_SIZE, 10]);
        assert_eq!(cursor, all[max - 1]);
    }

    #[test]
    fn visit_can_stop_early() {
        let all = names(LISTDIR_PAGE_SIZE * 3);
        let refs: Vec<&str> = all.iter().map(|s| s.as_str()).collect();
        let mut calls = Vec::new();
        let mut seen = 0;
        let cursor = walk_dir_pages(
            usize::MAX,
            |c, l| fake_dir(&refs, &mut calls, c, l),
            |_| {
                seen += 1;
                seen < 3
            },
        )
        .unwrap();
        assert_eq!(seen, 3);
        assert_eq!(calls.len(), 1);
        assert_eq!(cursor, "");
    }

    #[test]
    fn fetch_error_is_returned() {
        let mut visited = 0;
        let mut first = true;
        let err = walk_dir_pages(
            usize::MAX,
            |_, l| {
                if first {
                    first = false;
                    Ok(ListdirPage {
                        entries: (0..l).map(|i| i.to_string()).collect(),
                        next_cursor: "c".to_string(),
                        order: String::new(),
                    })
                } else {
                    Err("readdir: boom".to_string())
                }
            },
            |_| {
                visited += 1;
                true
            },
        )
        .unwrap_err();
        assert_eq!(err, "readdir: boom");
        assert_eq!(visited, LISTDIR_PAGE_SIZE);
    }

    #[test]
    fn stuck_cursor_ends_walk() {
        let mut calls = 0;
        walk_dir_pages(
            usize::MAX,
            |_, _| {
                calls += 1;
                Ok(ListdirPage::<String> {
                    entries: Vec::new(),
                    next_cursor: "same".to_string(),
                    order: String::new(),
                })
            },
            |_| true,
        )
        .unwrap();
        assert_eq!(calls, 2);
    }

    #[test]
    fn page_json_shape() {
        let req = serde_json::to_string(&ListdirPageRequest {
            path: "/etc",
            cursor: "",
            limit: 7,
            order: "",
            close: false,
        })
        .unwrap();
        assert_eq!(req, r#"{"path":"/etc","limit":7}"#);
        let req = serde_json::to_string(&ListdirPageRequest {
            path: "/etc",
            cursor: "c",
            limit: 0,
            order: ORDER_FS,
            close: true,
        })
        .unwrap();
        assert_eq!(req, r#"{"path":"/etc","cursor":"c","limit":0,"order":"fs","close":true}"#);
        let page: ListdirPage<String> =
            serde_json::from_str(r#"{"entries":["a"],"next_cursor":"x"}"#).unwrap();
        assert_eq!(page.entries, vec!["a".to_string()]);
        assert_eq!(page.next_cursor, "x");
    }
}
