//! Environment variables of processes and of the files that set them, in
//! pages: what the collectors of macOS and Windows have in common. The
//! answers are those of sys-env-linux.

use crate::history::{read, Notes};
use crate::host::{Host, HostError};
use crate::text::json_len;
use serde::{Deserialize, Serialize};
use std::collections::BTreeMap;

pub type Variables = BTreeMap<String, String>;

const DEFAULT_MAX_ITEMS: usize = 64;
const MAX_ITEMS: usize = 256;
const DEFAULT_MAX_BYTES: usize = 400_000;
const MIN_MAX_BYTES: usize = 16_384;
const MAX_MAX_BYTES: usize = 700_000;
/// Room kept for the answer's own fields, without its errors.
const ENVELOPE: usize = 256;

#[derive(Deserialize, Default)]
pub struct Request {
    /// For processes: only those with a higher pid.
    #[serde(default)]
    pub after_pid: u32,
    /// For files: how many were looked at before.
    #[serde(default)]
    pub offset: usize,
    #[serde(default)]
    pub max_items: usize,
    #[serde(default)]
    pub max_bytes: usize,
}

#[derive(Serialize, Default, Clone)]
pub struct Process {
    pub pid: u32,
    pub ppid: u32,
    // macOS has the user nobody as -2.
    pub uid: i64,
    pub gid: i64,
    pub user: String,
    pub name: String,
    pub cmdline: Vec<String>,
    pub cmdline_truncated: bool,
    pub executable: String,
    pub cwd: String,
    /// Always 0: not known.
    pub started_at_unix: i64,
    pub environment: Variables,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub environment_error: String,
    pub environment_truncated: bool,
    pub omitted_variables: usize,
}

#[derive(Serialize)]
pub struct ProcessPage {
    pub processes: Vec<Process>,
    pub next_after_pid: u32,
    pub done: bool,
    pub truncated: bool,
    pub agent_pid: u32,
    pub errors: Vec<String>,
}

#[derive(Serialize, Default, Clone)]
pub struct EnvFile {
    pub path: String,
    pub kind: &'static str,
    pub user: String,
    pub variables: Variables,
    pub truncated: bool,
    pub omitted_variables: usize,
}

#[derive(Serialize)]
pub struct FilePage {
    pub files: Vec<EnvFile>,
    pub next_offset: usize,
    pub total: usize,
    pub done: bool,
    pub errors: Vec<String>,
}

/// Page takes items until it is full.
struct Page<T> {
    items: Vec<T>,
    max_items: usize,
    room: usize,
    truncated: bool,
}

impl<T: Serialize> Page<T> {
    fn new(req: &Request) -> Self {
        let or_default = |v: usize, default: usize| if v == 0 { default } else { v };
        let max_bytes = or_default(req.max_bytes, DEFAULT_MAX_BYTES);
        Page {
            items: Vec::new(),
            max_items: or_default(req.max_items, DEFAULT_MAX_ITEMS).min(MAX_ITEMS),
            room: max_bytes.clamp(MIN_MAX_BYTES, MAX_MAX_BYTES) - ENVELOPE,
            truncated: false,
        }
    }

    /// push says whether item is on the page. One that does not fit an empty
    /// page is cut to a size.
    fn push(&mut self, mut item: T, cut: impl Fn(&mut T, usize)) -> bool {
        if self.items.len() >= self.max_items {
            return false;
        }
        let mut size = json_len(&item);
        if size > self.room {
            if !self.items.is_empty() {
                return false;
            }
            cut(&mut item, self.room);
            self.truncated = true;
            size = json_len(&item);
        }
        self.room = self.room.saturating_sub(size);
        self.items.push(item);
        true
    }
}

/// keep_variables drops those that do not fit size together, and counts them.
fn keep_variables(variables: &mut Variables, size: usize) -> usize {
    let before = variables.len();
    let mut used = 0;
    variables.retain(|k, v| {
        // With the colon; json_len has the comma.
        let len = json_len(k) + json_len(v);
        let fits = used + len <= size;
        used += if fits { len } else { 0 };
        fits
    });
    before - variables.len()
}

fn cut_process(p: &mut Process, size: usize) {
    // Digits that omitted_variables gets.
    let size = size - 16;
    let variables = std::mem::take(&mut p.environment);
    if json_len(p) > size {
        p.cmdline.clear();
        p.cmdline_truncated = true;
    }
    let left = size.saturating_sub(json_len(p));
    p.environment = variables;
    p.omitted_variables = keep_variables(&mut p.environment, left);
    p.environment_truncated = p.omitted_variables > 0;
}

fn cut_file(f: &mut EnvFile, size: usize) {
    let variables = std::mem::take(&mut f.variables);
    let left = (size - 16).saturating_sub(json_len(f));
    f.variables = variables;
    f.omitted_variables = keep_variables(&mut f.variables, left);
    f.truncated = f.omitted_variables > 0;
}

/// process_page answers one request from all processes. errors are for the
/// first page.
pub fn process_page(
    req: &Request,
    agent_pid: u32,
    mut processes: Vec<Process>,
    errors: Vec<String>,
) -> ProcessPage {
    processes.sort_by_key(|p| p.pid);
    let mut page = Page::new(req);
    let mut last = req.after_pid;
    let mut done = true;
    for p in processes.into_iter().filter(|p| p.pid > req.after_pid) {
        let pid = p.pid;
        if !page.push(p, cut_process) {
            done = false;
            break;
        }
        last = pid;
    }
    ProcessPage {
        processes: page.items,
        next_after_pid: last,
        done,
        truncated: page.truncated,
        agent_pid,
        errors: if req.after_pid == 0 { errors } else { vec![] },
    }
}

/// Target is a file to look at, or another place with variables.
pub struct Target {
    pub path: String,
    pub kind: &'static str,
    /// Whose it is, "" for the system.
    pub user: String,
    pub home: String,
}

impl Target {
    pub fn of_system(path: &str, kind: &'static str) -> Self {
        Target {
            path: path.to_string(),
            kind,
            user: String::new(),
            home: String::new(),
        }
    }
}

/// file_page answers one request from targets, which are the same in every
/// request of a collection. errors are for the first page.
pub fn file_page(
    req: &Request,
    targets: &[Target],
    errors: &[String],
    variables_of: impl Fn(&Target) -> Result<Variables, HostError>,
) -> FilePage {
    let mut notes = Notes::default();
    if req.offset == 0 {
        errors.iter().for_each(|e| notes.push(e, e));
    }
    let mut page = Page::new(req);
    let mut next = targets.len();
    for (i, t) in targets.iter().enumerate().skip(req.offset) {
        let variables = variables_of(t).unwrap_or_else(|e| {
            notes.failed(&t.home, &t.user, &t.path, "environment", &e);
            Variables::new()
        });
        let file = EnvFile {
            path: t.path.clone(),
            kind: t.kind,
            user: t.user.clone(),
            variables,
            ..Default::default()
        };
        if !file.variables.is_empty() && !page.push(file, cut_file) {
            next = i;
            break;
        }
    }
    FilePage {
        files: page.items,
        next_offset: next,
        total: targets.len(),
        done: next == targets.len(),
        errors: notes.errors,
    }
}

/// parse_file reads a target that is a file.
pub fn parse_file(
    host: &dyn Host,
    path: &str,
    parse: impl Fn(&[u8]) -> Result<Variables, HostError>,
) -> Result<Variables, HostError> {
    parse(&read(host, path)?)
}

/// unquote takes off one pair of quotes.
pub fn unquote(value: &str) -> &str {
    let v = value.trim();
    let inner = |q: char| v.strip_prefix(q)?.strip_suffix(q);
    inner('"').or_else(|| inner('\'')).unwrap_or(v)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn process(pid: u32, variables: usize, value: usize) -> Process {
        let var = |i| (format!("V{i:04}"), "é\"".repeat(value / 2));
        Process {
            pid,
            cmdline: vec!["a".into()],
            environment: (0..variables).map(var).collect(),
            ..Default::default()
        }
    }

    #[test]
    fn processes_go_on_the_next_page_and_only_the_largest_are_cut() {
        let mut long = process(4, 2, 10);
        long.cmdline = vec!["x".repeat(20_000)];
        let all = vec![
            process(3, 100, 400),
            process(1, 10, 10),
            process(2, 15, 400),
            long,
        ];
        let mut req = Request {
            max_bytes: 1,
            ..Default::default()
        };
        let mut got = vec![];
        loop {
            let page = process_page(&req, 7, all.clone(), vec!["note".into()]);
            assert_eq!(page.errors.len(), usize::from(req.after_pid == 0));
            assert!(serde_json::to_string(&page).unwrap().len() <= MIN_MAX_BYTES);
            assert_eq!(page.truncated, page.processes[0].pid > 2);
            req.after_pid = page.next_after_pid;
            got.extend(page.processes);
            if page.done {
                break;
            }
        }
        let pids: Vec<_> = got.iter().map(|p| p.pid).collect();
        assert_eq!(pids, [1, 2, 3, 4]);
        assert!(!got[1].environment_truncated && got[1].environment.len() == 15);
        assert!(got[2].environment_truncated && got[2].environment.len() > 10);
        assert_eq!(got[2].environment.len() + got[2].omitted_variables, 100);
        assert!(got[3].cmdline_truncated && got[3].environment.len() == 2);
    }

    #[test]
    fn files_page_over_empty_ones_and_say_what_failed() {
        let target = |i: usize| Target {
            path: format!("/h/f{i}"),
            kind: "shell",
            user: "ann".into(),
            home: "/h".into(),
        };
        let targets: Vec<_> = (0..6).map(target).collect();
        let read = |t: &Target| match &t.path[4..] {
            "0" => Err(HostError::NotFound),
            "1" | "2" => Err(HostError::PermissionDenied),
            "3" => Ok(Variables::new()),
            _ => Ok([("A".to_string(), t.path.clone())].into()),
        };
        let mut req = Request {
            max_items: 1,
            ..Default::default()
        };
        let page = file_page(&req, &targets, &["first".into()], read);
        assert_eq!(
            (page.next_offset, page.done, page.files.len()),
            (5, false, 1)
        );
        let denied = "/h (user ann): permission denied, environment not collected";
        assert_eq!(page.errors, ["first", denied]);
        req.offset = page.next_offset;
        let page = file_page(&req, &targets, &["first".into()], read);
        assert_eq!(
            (page.next_offset, page.done, page.errors.len()),
            (6, true, 0)
        );
        assert_eq!(page.files[0].path, "/h/f5");
    }

    #[test]
    fn unquote_takes_one_pair() {
        assert_eq!(unquote(" 'a b' "), "a b");
        assert_eq!(unquote("\"'a'\""), "'a'");
        assert_eq!(unquote("\""), "\"");
        assert_eq!(unquote("'a\""), "'a\"");
    }
}
