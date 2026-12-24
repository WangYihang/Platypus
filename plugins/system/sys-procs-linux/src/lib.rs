// sys-procs v2 — real implementation. Enumerates /proc/<pid>
// entries and reads /proc/<pid>/{stat,status,cmdline} directly via
// host_fs_read + host_fs_listdir_page. The agent-side host_process_list
// + the gopsutil-backed CollectProcessList are no longer in the
// path; this plugin owns the data collection.
//
// Capability: fs.read of /proc.
//
// Coverage vs gopsutil baseline:
//   - pid, ppid, name, cmdline, status (single char from
//     /proc/<pid>/stat field 3)
//   - rss_bytes (from /proc/<pid>/statm field 2 × pagesize=4096)
//   - num_threads (from /proc/<pid>/status: "Threads:")
//   - user (from /proc/<pid>/status: "Uid:" → numeric uid mapped via
//     /etc/passwd; left empty if the lookup fails)
//   - created_at_unix (left at 0 — requires boot_time + jiffies math
//     which gopsutil also approximates; v3 work)
//   - cpu_percent / mem_percent (left at 0 — requires sampling
//     /proc/stat across two readings; per-call, single-shot can't do
//     it)
//
// Sort order honours request.sort_by ("cpu" default, "mem", "rss",
// "pid"). top_n=0 means "all" (capped at 500 to match the legacy
// handler's wire-bound).

// The plugin entry points and host calls only exist on wasm32, so a
// native `cargo test` build sees everything they use as dead code.
// The wasm build still reports real dead code.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code, unused_imports))]

use extism_pdk::*;
use serde::{Deserialize, Serialize};
use std::collections::HashMap;

const PROC_LIST_CAP: u32 = 500;
// USER_HZ: the unit of the tick counts in /proc/<pid>/stat. It is
// part of the kernel's userspace ABI and 100 on every architecture
// Linux still supports for this agent (x86, arm, arm64, riscv, ...).
const CLK_TCK: u64 = 100;

// Plain imports, not #[host_fn]: that one never frees what the host
// returns, and extism goes through all blocks on each call, so 2,000
// processes took seconds.
#[cfg(target_arch = "wasm32")]
#[link(wasm_import_module = "platypus")]
extern "C" {
    fn host_fs_read(path: u64) -> u64;
    fn host_fs_listdir_page(req: u64) -> u64;
}

#[cfg(target_arch = "wasm32")]
fn call_host(f: unsafe extern "C" fn(u64) -> u64, arg: &str) -> Result<Envelope, String> {
    let arg = ManagedMemory::new(Memory::new(&arg).map_err(|e| e.to_string())?);
    let reply = ManagedMemory::new(Memory::from(unsafe { f(arg.offset()) }));
    serde_json::from_slice(&reply.0.to_vec()).map_err(|e| e.to_string())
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

#[derive(Deserialize)]
struct DirEntryJSON {
    name: String,
    is_dir: bool,
}

#[derive(Deserialize)]
struct ProcessListRequest {
    #[serde(default)]
    top_n: u32,
    #[serde(default)]
    sort_by: String,
}

// ProcessInfo mirrors v2pb.ProcessInfo's protojson encoding.
#[derive(Serialize)]
struct ProcessInfo {
    pid: u32,
    ppid: u32,
    user: String,
    name: String,
    cmdline: String,
    status: String,
    #[serde(rename = "cpuPercent")]
    cpu_percent: f64,
    #[serde(rename = "memPercent")]
    mem_percent: f64,
    #[serde(rename = "rssBytes")]
    rss_bytes: u64,
    #[serde(rename = "numThreads")]
    num_threads: u32,
    #[serde(rename = "createdAtUnix")]
    created_at_unix: i64,
}

#[derive(Serialize)]
struct ProcessListResponse {
    processes: Vec<ProcessInfo>,
    #[serde(rename = "totalCount")]
    total_count: u32,
    #[serde(skip_serializing_if = "String::is_empty")]
    error: String,
}

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn process_list(req: Json<ProcessListRequest>) -> FnResult<String> {
    let pids = list_pids();
    let total = pids.len() as u32;
    let user_map = read_passwd_map();
    let sys = read_system_times();

    let mut procs: Vec<ProcessInfo> = pids
        .into_iter()
        .filter_map(|pid| read_one_process(pid, &user_map, &sys))
        .collect();

    let sort_by = req.0.sort_by.as_str();
    procs.sort_by(|a, b| match sort_by {
        "mem" | "rss" => b.rss_bytes.cmp(&a.rss_bytes),
        "pid" => a.pid.cmp(&b.pid),
        // Default ("cpu" or empty): heaviest CPU users first, RSS
        // breaking ties so the order is deterministic.
        _ => b
            .cpu_percent
            .total_cmp(&a.cpu_percent)
            .then_with(|| b.rss_bytes.cmp(&a.rss_bytes)),
    });

    let mut top_n = req.0.top_n;
    if top_n == 0 || top_n > PROC_LIST_CAP {
        top_n = PROC_LIST_CAP;
    }
    if procs.len() > top_n as usize {
        procs.truncate(top_n as usize);
    }

    Ok(serde_json::to_string(&ProcessListResponse {
        processes: procs,
        total_count: total,
        error: String::new(),
    })?)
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

// MAX_PROC_ENTRIES caps the /proc walk. Only numeric names are kept
// (as u32), so the listing itself costs one page of memory; the cap
// bounds runtime on hosts with an extreme number of PIDs.
const MAX_PROC_ENTRIES: usize = 100_000;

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
    let env = call_host(host_fs_listdir_page, &req)?;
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

// list_pids walks /proc and returns each numeric subdir name as u32.
// Sorted ascending so the post-sort step has a stable input order.
#[cfg(target_arch = "wasm32")]
fn list_pids() -> Vec<u32> {
    let mut out: Vec<u32> = Vec::new();
    for_each_dir_entry("/proc", MAX_PROC_ENTRIES, |e| {
        if e.is_dir {
            if let Ok(pid) = e.name.parse::<u32>() {
                out.push(pid);
            }
        }
        true
    });
    out.sort_unstable();
    out
}

// read_one_process pulls /proc/<pid>/stat + /status + /cmdline in
// one shot. None when the process disappeared between listdir and
// the per-pid reads (the common race that all /proc walkers hit).
#[cfg(target_arch = "wasm32")]
fn read_one_process(
    pid: u32,
    user_map: &HashMap<u32, String>,
    sys: &SystemTimes,
) -> Option<ProcessInfo> {
    // /proc/<pid>/stat: see parse_proc_stat for the format.
    let stat = parse_proc_stat(&read_string(&format!("/proc/{}/stat", pid))?)?;

    // /proc/<pid>/cmdline: NUL-separated argv; gopsutil truncates at
    // 512 bytes for the wire and we mirror that.
    let cmdline_raw = read_string(&format!("/proc/{}/cmdline", pid)).unwrap_or_default();
    let cmdline_joined: String = cmdline_raw
        .replace('\0', " ")
        .trim()
        .chars()
        .take(512)
        .collect();

    // /proc/<pid>/status: Threads + the real Uid, mapped to a name.
    let status = read_string(&format!("/proc/{}/status", pid)).unwrap_or_default();
    let status = parse_proc_status(&status);
    let user = status
        .uid
        .map(|uid| user_map.get(&uid).cloned().unwrap_or_else(|| uid.to_string()))
        .unwrap_or_default();

    let cpu_percent = cpu_percent(&stat, sys.uptime_secs);
    let created_at_unix = created_at_unix(&stat, sys.boot_time_unix);
    Some(ProcessInfo {
        pid: stat.pid,
        ppid: stat.ppid,
        user,
        name: stat.comm,
        cmdline: cmdline_joined,
        status: stat.state,
        cpu_percent,
        mem_percent: mem_percent(status.rss_kb, sys.mem_total_kb),
        rss_bytes: status.rss_kb.saturating_mul(1024),
        num_threads: status.threads,
        created_at_unix,
    })
}

// read_passwd_map parses /etc/passwd into a {uid -> username} map.
// One read per process_list call (the map is held only across the
// inner read_one_process loop). Best-effort — a missing /etc/passwd
// (containers without a real userdb) leaves user fields as numeric
// uid strings.
#[cfg(target_arch = "wasm32")]
fn read_passwd_map() -> HashMap<u32, String> {
    let mut out = HashMap::new();
    let s = match read_string("/etc/passwd") {
        Some(v) => v,
        None => return out,
    };
    for (uid, name) in s.lines().filter_map(parse_passwd_line) {
        out.insert(uid, name);
    }
    out
}

// read_system_times reads the host-wide values the per-process maths
// needs, once per process_list call. Missing files leave zeros, which
// turn the derived fields back into 0.
#[cfg(target_arch = "wasm32")]
fn read_system_times() -> SystemTimes {
    SystemTimes {
        boot_time_unix: read_string("/proc/stat").map(|s| parse_boot_time(&s)).unwrap_or(0),
        uptime_secs: read_string("/proc/uptime").map(|s| parse_uptime(&s)).unwrap_or(0.0),
        mem_total_kb: read_string("/proc/meminfo").map(|s| parse_mem_total_kb(&s)).unwrap_or(0),
    }
}

#[cfg(target_arch = "wasm32")]
fn read_string(path: &str) -> Option<String> {
    let env = call_host(host_fs_read, path).ok()?;
    if !env.ok {
        log_host_error("fs_read", path, &env.error);
        return None;
    }
    env.data.as_str().map(|s| s.to_string())
}

// ============================================================
// Pure /proc parsers (testable on host)
// ============================================================

// ProcStat carries the four fields we actually use from /proc/<pid>/stat:
// the pid (which proc(5) repeats so we can validate), the command name
// (extracted from between the matched parens — may contain spaces +
// embedded parens), the state character, and the ppid.
#[derive(Default, Debug, PartialEq, Eq)]
pub(crate) struct ProcStat {
    pub pid: u32,
    pub comm: String,
    pub state: String,
    pub ppid: u32,
    // CPU time in user / kernel mode and the start time after boot,
    // all in USER_HZ ticks (proc(5) fields 14, 15 and 22).
    pub utime: u64,
    pub stime: u64,
    pub starttime: u64,
}

// parse_proc_stat splits a /proc/<pid>/stat content string. The format
// is documented in proc(5):
//
//   <pid> (<comm>) <state> <ppid> <pgrp> <session> ...
//
// `<comm>` is enclosed in literal parens AND can itself contain
// parens or spaces (e.g. "(my (cool) proc)"), so we anchor on the
// FIRST '(' and the LAST ')' to extract it cleanly.
//
// Returns None when the format isn't recognisable. A return of None
// means "fall through to the missing-process path" — never panic.
pub(crate) fn parse_proc_stat(content: &str) -> Option<ProcStat> {
    let lparen = content.find('(')?;
    let rparen = content.rfind(')')?;
    if rparen < lparen {
        return None;
    }
    let pid = content[..lparen].trim().parse::<u32>().ok()?;
    let comm = content[lparen + 1..rparen].to_string();
    let after = content[rparen + 1..].trim();
    // rest[0] is field 3 (state), so field N is rest[N - 3].
    let rest: Vec<&str> = after.split_whitespace().collect();
    let field = |n: usize| rest.get(n - 3).and_then(|s| s.parse::<u64>().ok()).unwrap_or(0);
    let state = rest.first().copied().unwrap_or("?").to_string();
    let ppid = field(4) as u32;
    Some(ProcStat {
        pid,
        comm,
        state,
        ppid,
        utime: field(14),
        stime: field(15),
        starttime: field(22),
    })
}

// ProcStatus is what process_list uses from /proc/<pid>/status.
#[derive(Default, Debug, PartialEq, Eq)]
pub(crate) struct ProcStatus {
    pub threads: u32,
    // Real uid: first of "Uid: <real> <eff> <saved> <fs>".
    pub uid: Option<u32>,
    // Resident set size from "VmRSS: <n> kB". Kernel threads have
    // no VmRSS line and report 0.
    pub rss_kb: u64,
}

// parse_proc_status pulls Threads, the real Uid and VmRSS out of
// /proc/<pid>/status. Missing fields keep their zero values.
pub(crate) fn parse_proc_status(content: &str) -> ProcStatus {
    let mut out = ProcStatus::default();
    for line in content.lines() {
        if let Some(rest) = line.strip_prefix("Threads:") {
            out.threads = rest.trim().parse().unwrap_or(0);
        } else if let Some(rest) = line.strip_prefix("Uid:") {
            out.uid = rest.split_whitespace().next().and_then(|s| s.parse().ok());
        } else if let Some(rest) = line.strip_prefix("VmRSS:") {
            out.rss_kb = rest.split_whitespace().next().and_then(|s| s.parse().ok()).unwrap_or(0);
        }
    }
    out
}

// SystemTimes holds the host-wide inputs for the derived fields.
#[derive(Default, Debug, PartialEq)]
pub(crate) struct SystemTimes {
    pub boot_time_unix: u64,
    pub uptime_secs: f64,
    pub mem_total_kb: u64,
}

// parse_boot_time reads "btime <unix seconds>" from /proc/stat.
pub(crate) fn parse_boot_time(content: &str) -> u64 {
    content
        .lines()
        .find_map(|l| l.strip_prefix("btime ")?.trim().parse().ok())
        .unwrap_or(0)
}

// parse_uptime reads the first number of /proc/uptime (seconds since
// boot, with a fractional part).
pub(crate) fn parse_uptime(content: &str) -> f64 {
    content
        .split_whitespace()
        .next()
        .and_then(|s| s.parse().ok())
        .unwrap_or(0.0)
}

// parse_mem_total_kb reads "MemTotal: <n> kB" from /proc/meminfo.
pub(crate) fn parse_mem_total_kb(content: &str) -> u64 {
    content
        .lines()
        .find_map(|l| l.strip_prefix("MemTotal:")?.split_whitespace().next()?.parse().ok())
        .unwrap_or(0)
}

// cpu_percent is CPU time over wall time since the process started,
// the same lifetime average `ps` prints as %CPU. A single read cannot
// give the current rate, which needs two samples. Can exceed 100 for
// multi-threaded processes, as in ps.
pub(crate) fn cpu_percent(stat: &ProcStat, uptime_secs: f64) -> f64 {
    let started = stat.starttime as f64 / CLK_TCK as f64;
    let elapsed = uptime_secs - started;
    if elapsed <= 0.0 {
        return 0.0;
    }
    let cpu = (stat.utime + stat.stime) as f64 / CLK_TCK as f64;
    cpu / elapsed * 100.0
}

// mem_percent is RSS as a share of physical memory.
pub(crate) fn mem_percent(rss_kb: u64, mem_total_kb: u64) -> f64 {
    if mem_total_kb == 0 {
        return 0.0;
    }
    rss_kb as f64 / mem_total_kb as f64 * 100.0
}

// created_at_unix converts the start time after boot to unix seconds.
pub(crate) fn created_at_unix(stat: &ProcStat, boot_time_unix: u64) -> i64 {
    if boot_time_unix == 0 {
        return 0;
    }
    (boot_time_unix + stat.starttime / CLK_TCK) as i64
}

// parse_passwd_line returns (uid, username) for a single /etc/passwd
// row. Lines look like "<name>:<x>:<uid>:<gid>:..."; missing or
// malformed numeric uid → None.
pub(crate) fn parse_passwd_line(line: &str) -> Option<(u32, String)> {
    let mut parts = line.split(':');
    let name = parts.next()?.to_string();
    let _x = parts.next()?;
    let uid_str = parts.next()?;
    let uid = uid_str.parse::<u32>().ok()?;
    Some((uid, name))
}

// ============================================================
// Pure-function unit tests (host build, not wasm)
// ============================================================

#[cfg(test)]
mod tests {
    use super::*;

    // ---- parse_proc_stat -------------------------------------

    #[test]
    fn parse_proc_stat_basic() {
        let line = "1234 (bash) S 1000 1234 1234 0 -1 4194304 ...";
        let got = parse_proc_stat(line).unwrap();
        assert_eq!(got.pid, 1234);
        assert_eq!(got.comm, "bash");
        assert_eq!(got.state, "S");
        assert_eq!(got.ppid, 1000);
    }

    #[test]
    fn parse_proc_stat_comm_with_parens_and_spaces() {
        // proc(5) allows the command to contain parens/spaces.
        let line = "42 (my (weird) proc) R 1 ...";
        let got = parse_proc_stat(line).unwrap();
        assert_eq!(got.pid, 42);
        // Anchored on first '(' + last ')', so the inner parens stay.
        assert_eq!(got.comm, "my (weird) proc");
        assert_eq!(got.state, "R");
        assert_eq!(got.ppid, 1);
    }

    #[test]
    fn parse_proc_stat_cpu_and_start_ticks() {
        // Real /proc/<pid>/stat layout: utime=150 (field 14),
        // stime=50 (15), starttime=1000 (22).
        let line = "7 (worker) S 1 7 7 0 -1 4194560 100 0 0 0 150 50 0 0 20 0 3 0 1000 1000000 250";
        let got = parse_proc_stat(line).unwrap();
        assert_eq!(got.ppid, 1);
        assert_eq!(got.utime, 150);
        assert_eq!(got.stime, 50);
        assert_eq!(got.starttime, 1000);
    }

    // ---- derived fields --------------------------------------

    #[test]
    fn system_times_parse() {
        assert_eq!(parse_boot_time("cpu  1 2 3\nbtime 1700000000\nprocesses 9\n"), 1_700_000_000);
        assert_eq!(parse_boot_time("cpu 1\n"), 0);
        assert_eq!(parse_uptime("12345.67 54321.00\n"), 12345.67);
        assert_eq!(parse_uptime(""), 0.0);
        assert_eq!(parse_mem_total_kb("MemTotal:       16384000 kB\nMemFree: 1 kB\n"), 16_384_000);
        assert_eq!(parse_mem_total_kb("MemFree: 1 kB\n"), 0);
    }

    #[test]
    fn cpu_percent_is_lifetime_average() {
        // Started 10s after boot, now 30s after boot: 20s elapsed,
        // 2s of CPU (200 ticks) → 10%.
        let stat = ProcStat { utime: 150, stime: 50, starttime: 1000, ..Default::default() };
        assert!((cpu_percent(&stat, 30.0) - 10.0).abs() < 1e-9);
        // Clock not past the start yet → 0, never negative or NaN.
        assert_eq!(cpu_percent(&stat, 5.0), 0.0);
    }

    #[test]
    fn mem_percent_and_created_at() {
        assert!((mem_percent(512, 2048) - 25.0).abs() < 1e-9);
        assert_eq!(mem_percent(512, 0), 0.0);
        let stat = ProcStat { starttime: 1000, ..Default::default() };
        assert_eq!(created_at_unix(&stat, 1_700_000_000), 1_700_000_010);
        assert_eq!(created_at_unix(&stat, 0), 0);
    }

    #[test]
    fn parse_proc_stat_malformed_returns_none() {
        assert!(parse_proc_stat("no parens here").is_none());
        // pid not numeric → None
        assert!(parse_proc_stat("abc (bash) S 1").is_none());
    }

    #[test]
    fn parse_proc_stat_missing_after_paren_defaults() {
        let got = parse_proc_stat("1 (init)").unwrap();
        assert_eq!(got.state, "?");
        assert_eq!(got.ppid, 0);
    }

    // ---- parse_proc_status -----------------------------------

    #[test]
    fn parse_proc_status_threads_and_uid() {
        let s = "\
Name:   bash
Uid:    1000    1000    1000    1000
Gid:    1000    1000    1000    1000
Threads:        4
VmRSS:      5120 kB
";
        let got = parse_proc_status(s);
        assert_eq!(got.threads, 4);
        assert_eq!(got.uid, Some(1000));
        assert_eq!(got.rss_kb, 5120);
    }

    #[test]
    fn parse_proc_status_missing_threads() {
        let s = "Uid: 0 0 0 0\n";
        let got = parse_proc_status(s);
        assert_eq!(got.threads, 0);
        assert_eq!(got.uid, Some(0));
        // Kernel threads have no VmRSS line.
        assert_eq!(got.rss_kb, 0);
    }

    #[test]
    fn parse_proc_status_missing_uid_returns_none() {
        let s = "Name: foo\nThreads: 1\n";
        let got = parse_proc_status(s);
        assert_eq!(got.threads, 1);
        assert_eq!(got.uid, None);
    }

    // ---- parse_passwd_line -----------------------------------

    #[test]
    fn parse_passwd_line_typical() {
        let line = "alice:x:1000:1000:Alice,,,:/home/alice:/bin/bash";
        let (uid, name) = parse_passwd_line(line).unwrap();
        assert_eq!(uid, 1000);
        assert_eq!(name, "alice");
    }

    #[test]
    fn parse_passwd_line_root() {
        let (uid, name) = parse_passwd_line("root:x:0:0:root:/root:/bin/bash").unwrap();
        assert_eq!(uid, 0);
        assert_eq!(name, "root");
    }

    #[test]
    fn parse_passwd_line_too_few_fields() {
        assert!(parse_passwd_line("alice:x").is_none());
    }

    #[test]
    fn parse_passwd_line_non_numeric_uid() {
        assert!(parse_passwd_line("alice:x:notanumber:1000::/home/alice:/bin/bash").is_none());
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
