// sys-users-linux — read /etc/passwd + /etc/group + /etc/sudoers
// (and sudoers.d/*) and return a UserListResponse.
//
// /etc/passwd: name:passwd:uid:gid:gecos:home:shell
// /etc/group:  name:passwd:gid:member1,member2,...
// /etc/sudoers: free-form; we extract `who    target=command` rows.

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
    include_system: bool,
}

#[derive(Serialize, Default)]
struct ListResponse {
    users: Vec<User>,
    groups: Vec<Group>,
    sudoers: Vec<SudoEntry>,
    #[serde(skip_serializing_if = "String::is_empty")]
    error: String,
}

#[derive(Serialize, Default, Debug, PartialEq)]
struct User {
    username: String,
    uid: u32,
    gid: u32,
    #[serde(rename = "fullName", skip_serializing_if = "String::is_empty")]
    full_name: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    home: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    shell: String,
    #[serde(rename = "isSystem", skip_serializing_if = "is_false")]
    is_system: bool,
    #[serde(rename = "isLocked", skip_serializing_if = "is_false")]
    is_locked: bool,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    groups: Vec<String>,
}

#[derive(Serialize, Default, Debug, PartialEq)]
struct Group {
    name: String,
    gid: u32,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    members: Vec<String>,
}

#[derive(Serialize, Default, Debug, PartialEq)]
struct SudoEntry {
    source: String,
    who: String,
    how: String,
}

fn is_false(b: &bool) -> bool { !*b }

const SYSTEM_UID_THRESHOLD: u32 = 1000;
const NOLOGIN_SHELLS: &[&str] = &["/sbin/nologin", "/usr/sbin/nologin", "/bin/false", "/usr/bin/false"];

// ---- entry point ----

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn list_users(req: Json<ListRequest>) -> FnResult<String> {
    let r = req.0;

    let passwd = read_string("/etc/passwd").unwrap_or_default();
    let group_raw = read_string("/etc/group").unwrap_or_default();

    let groups = parse_group(&group_raw);
    let group_names_by_gid: std::collections::HashMap<u32, String> = groups
        .iter()
        .map(|g| (g.gid, g.name.clone()))
        .collect();
    let groups_by_user: std::collections::HashMap<String, Vec<String>> = build_user_to_groups(&groups);

    let mut users = parse_passwd(&passwd, &group_names_by_gid, &groups_by_user);
    if !r.include_system {
        users.retain(|u| !u.is_system);
    }

    let mut sudoers = Vec::new();
    if let Some(body) = read_string("/etc/sudoers") {
        sudoers.extend(parse_sudoers("/etc/sudoers", &body));
    }
    for_each_dir_entry_sorted("/etc/sudoers.d", MAX_DIR_ENTRIES, |e| {
        if !e.is_dir && !e.name.starts_with('.') {
            let path = format!("/etc/sudoers.d/{}", e.name);
            if let Some(body) = read_string(&path) {
                sudoers.extend(parse_sudoers(&path, &body));
            }
        }
        true
    });

    Ok(serde_json::to_string(&ListResponse {
        users,
        groups,
        sudoers,
        error: String::new(),
    })?)
}

// ---- pure parsers ----

fn parse_passwd(
    body: &str,
    group_names_by_gid: &std::collections::HashMap<u32, String>,
    groups_by_user: &std::collections::HashMap<String, Vec<String>>,
) -> Vec<User> {
    let mut out = Vec::new();
    for line in body.lines() {
        let trimmed = line.trim();
        if trimmed.is_empty() || trimmed.starts_with('#') {
            continue;
        }
        let parts: Vec<&str> = trimmed.split(':').collect();
        if parts.len() < 7 {
            continue;
        }
        let uid: u32 = parts[2].parse().unwrap_or(0);
        let gid: u32 = parts[3].parse().unwrap_or(0);
        let username = parts[0].to_string();
        let shell = parts[6].to_string();
        let mut groups: Vec<String> = Vec::new();
        if let Some(primary) = group_names_by_gid.get(&gid) {
            groups.push(primary.clone());
        }
        if let Some(supp) = groups_by_user.get(&username) {
            for g in supp {
                if !groups.iter().any(|x| x == g) {
                    groups.push(g.clone());
                }
            }
        }
        let is_system = uid < SYSTEM_UID_THRESHOLD;
        let is_locked = NOLOGIN_SHELLS.iter().any(|s| *s == shell);
        out.push(User {
            username,
            uid,
            gid,
            full_name: parts[4].split(',').next().unwrap_or("").to_string(),
            home: parts[5].to_string(),
            shell,
            is_system,
            is_locked,
            groups,
        });
    }
    out
}

fn parse_group(body: &str) -> Vec<Group> {
    let mut out = Vec::new();
    for line in body.lines() {
        let trimmed = line.trim();
        if trimmed.is_empty() || trimmed.starts_with('#') {
            continue;
        }
        let parts: Vec<&str> = trimmed.split(':').collect();
        if parts.len() < 4 {
            continue;
        }
        let gid: u32 = parts[2].parse().unwrap_or(0);
        let members: Vec<String> = if parts[3].is_empty() {
            Vec::new()
        } else {
            parts[3].split(',').map(|s| s.trim().to_string()).collect()
        };
        out.push(Group {
            name: parts[0].to_string(),
            gid,
            members,
        });
    }
    out
}

fn build_user_to_groups(groups: &[Group]) -> std::collections::HashMap<String, Vec<String>> {
    let mut out: std::collections::HashMap<String, Vec<String>> = std::collections::HashMap::new();
    for g in groups {
        for m in &g.members {
            out.entry(m.clone()).or_default().push(g.name.clone());
        }
    }
    out
}

// parse_sudoers extracts user/group escalation rows. Skips
// `Defaults` lines, alias defs, includes. Rules look like:
//   alice  ALL=(ALL:ALL) ALL
//   %wheel ALL=(ALL) NOPASSWD: ALL
//   bob ALL=(root) NOPASSWD: /usr/bin/systemctl restart nginx
fn parse_sudoers(source: &str, body: &str) -> Vec<SudoEntry> {
    let mut out = Vec::new();
    for line in body.lines() {
        let trimmed = line.trim();
        if trimmed.is_empty() || trimmed.starts_with('#') {
            continue;
        }
        // Skip Defaults / Cmnd_Alias / User_Alias / Host_Alias /
        // include / includedir / @include directives.
        let lower = trimmed.to_ascii_lowercase();
        if lower.starts_with("defaults")
            || lower.starts_with("cmnd_alias")
            || lower.starts_with("user_alias")
            || lower.starts_with("host_alias")
            || lower.starts_with("runas_alias")
            || lower.starts_with("@include")
            || lower.starts_with("#include")
            || lower.starts_with("include")
        {
            continue;
        }
        // First whitespace-separated token is the principal; rest is
        // the spec. A valid spec contains "ALL=" or "()=" — use that
        // as the rule signature.
        let space = match trimmed.find(char::is_whitespace) {
            Some(i) => i,
            None => continue,
        };
        let who = trimmed[..space].trim().to_string();
        let how = trimmed[space..].trim().to_string();
        if how.is_empty() || !how.contains('=') {
            continue;
        }
        out.push(SudoEntry {
            source: source.to_string(),
            who,
            how,
        });
    }
    out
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
    use std::collections::HashMap;

    #[test]
    fn parse_passwd_basic() {
        let body = "\
root:x:0:0:root:/root:/bin/bash
daemon:x:1:1:daemon:/usr/sbin:/usr/sbin/nologin
alice:x:1000:1000:Alice Smith,,,:/home/alice:/bin/bash
";
        let groups = HashMap::from([(0, "root".to_string()), (1, "daemon".to_string()), (1000, "alice".to_string())]);
        let groups_by_user = HashMap::new();
        let users = parse_passwd(body, &groups, &groups_by_user);
        assert_eq!(users.len(), 3);

        assert_eq!(users[0].username, "root");
        assert_eq!(users[0].uid, 0);
        assert_eq!(users[0].full_name, "root");
        assert!(users[0].is_system);
        assert!(!users[0].is_locked);

        assert!(users[1].is_system);
        assert!(users[1].is_locked); // /usr/sbin/nologin

        assert!(!users[2].is_system);
        assert_eq!(users[2].full_name, "Alice Smith"); // GECOS first field only
        assert_eq!(users[2].groups, vec!["alice"]);
    }

    #[test]
    fn parse_passwd_skips_garbage() {
        let body = "\
# comment
malformed:line:without:enough:fields
root:x:0:0:root:/root:/bin/bash
";
        let users = parse_passwd(body, &HashMap::new(), &HashMap::new());
        assert_eq!(users.len(), 1);
    }

    #[test]
    fn parse_group_basic() {
        let body = "\
root:x:0:
sudo:x:27:alice,bob
docker:x:999:alice
";
        let groups = parse_group(body);
        assert_eq!(groups.len(), 3);
        assert_eq!(groups[0].name, "root");
        assert!(groups[0].members.is_empty());
        assert_eq!(groups[1].members, vec!["alice", "bob"]);
        assert_eq!(groups[2].gid, 999);
    }

    #[test]
    fn build_user_to_groups_indexes_membership() {
        let groups = vec![
            Group { name: "sudo".to_string(), gid: 27, members: vec!["alice".to_string(), "bob".to_string()] },
            Group { name: "docker".to_string(), gid: 999, members: vec!["alice".to_string()] },
        ];
        let by_user = build_user_to_groups(&groups);
        assert_eq!(by_user["alice"].len(), 2);
        assert!(by_user["alice"].contains(&"sudo".to_string()));
        assert!(by_user["alice"].contains(&"docker".to_string()));
        assert_eq!(by_user["bob"], vec!["sudo"]);
    }

    #[test]
    fn parse_sudoers_basic() {
        let body = "\
# /etc/sudoers
Defaults env_reset
Defaults mail_badpass
root ALL=(ALL:ALL) ALL
%sudo ALL=(ALL:ALL) ALL
%admin ALL=(ALL) NOPASSWD: ALL
alice ALL=(root) NOPASSWD: /usr/bin/systemctl restart nginx
@includedir /etc/sudoers.d
";
        let entries = parse_sudoers("/etc/sudoers", body);
        assert_eq!(entries.len(), 4);
        assert_eq!(entries[0].who, "root");
        assert_eq!(entries[1].who, "%sudo");
        assert_eq!(entries[2].who, "%admin");
        assert!(entries[2].how.contains("NOPASSWD"));
        assert_eq!(entries[3].who, "alice");
    }

    #[test]
    fn parse_sudoers_skips_aliases() {
        let body = "\
Cmnd_Alias REBOOT = /sbin/reboot, /sbin/halt
User_Alias OPS = alice, bob
alice ALL=(ALL) ALL
";
        let entries = parse_sudoers("/etc/sudoers", body);
        assert_eq!(entries.len(), 1);
        assert_eq!(entries[0].who, "alice");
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
