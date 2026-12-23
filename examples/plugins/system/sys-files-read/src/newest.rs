//! newest_files: the newest files that match a path, to see whether a backup
//! is there and how old it is (#585). It lists directories; no file is opened.

use crate::{join_child, ListEntryFull, StatRespFull};
use collector::glob;
use collector::host::{Host, HostError};
use collector::page::Page;
use serde::{Deserialize, Serialize};

/// The newest, and those before it to compare it with.
const NEWEST: usize = 6;
const MAX_DIRS: usize = 100;
const MAX_ENTRIES: usize = 100_000;
const MAX_PATH: usize = 4096;

#[derive(Deserialize, Default)]
pub struct Request {
    pub checks: Vec<Wanted>,
    #[serde(default)]
    pub cursor: String,
    #[serde(default)]
    pub max_bytes: usize,
}

#[derive(Deserialize)]
pub struct Wanted {
    /// Absolute. `*` and `?` stay within a name, and as in a shell they leave
    /// out names that start with a dot.
    pub path: String,
}

#[derive(Serialize, Debug, PartialEq, Clone, Copy, Default)]
#[serde(rename_all = "snake_case")]
pub enum Status {
    /// All was read; there may still be no file.
    #[default]
    Ok,
    /// The directory is not there.
    Missing,
    /// Something could not be read, so there may be newer files.
    Unreadable,
    /// Over a limit, not checked.
    TooMany,
    /// Not a path.
    Invalid,
}

#[derive(Serialize, Debug, Default, Clone)]
pub struct Checked {
    pub path: String,
    pub status: Status,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub message: String,
    /// Only directories match, so what follows is about them. Their size says
    /// nothing.
    pub is_dir: bool,
    pub matched: usize,
    /// The newest first.
    pub files: Vec<File>,
    /// Links that a `*` met. They are left out: a link like `latest` would
    /// count a file twice.
    pub links: usize,
}

#[derive(Serialize, Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub struct File {
    pub mtime_unix: i64,
    pub path: String,
    pub size: i64,
}

/// One for each check, in their order.
#[derive(Serialize)]
pub struct Response {
    pub items: Vec<Checked>,
    /// Pass it back as cursor, until done.
    pub next_cursor: String,
    pub done: bool,
}

/// What this needs of a host. A trait, so that tests run without the agent.
pub trait Files {
    /// visits up to max entries of a directory in any order, and says whether
    /// it has more.
    fn list(
        &self,
        dir: &str,
        max: usize,
        visit: &mut dyn FnMut(ListEntryFull),
    ) -> Result<bool, HostError>;
    /// stat follows links.
    fn stat(&self, path: &str) -> Result<StatRespFull, HostError>;
    fn host(&self) -> &dyn Host;
}

pub fn newest_files(files: &dyn Files, req: &Request) -> Result<Response, String> {
    let mut at = match req.cursor.as_str() {
        "" => 0,
        c => c.parse().map_err(|e| format!("bad cursor: {e}"))?,
    };
    let mut page = Page::new(files.host(), 0, req.max_bytes, too_large);
    while let Some(wanted) = req.checks.get(at) {
        let mut search = Search::new(files, &page);
        let result = search.run(&wanted.path);
        if page.push(search.finish(&wanted.path, result)).is_err() {
            break;
        }
        at += 1;
        if page.worked() {
            break;
        }
    }
    let done = at >= req.checks.len();
    Ok(Response {
        items: page.items,
        next_cursor: if done { String::new() } else { at.to_string() },
        done,
    })
}

fn too_large(c: &Checked) -> Checked {
    Checked {
        path: c.path.clone(),
        status: Status::TooMany,
        message: "the answer is too large for a page of this size".into(),
        ..Default::default()
    }
}

/// Why a check ends before all is read.
type Stop = (Status, String);

struct Search<'a> {
    files: &'a dyn Files,
    page: &'a Page<'a, Checked>,
    found: Newest,
    found_dirs: Newest,
    links: usize,
    /// Directories that exist, and the first one that does not.
    dirs: usize,
    missing: String,
    unread: String,
}

#[derive(Default)]
struct Newest {
    files: Vec<File>,
    matched: usize,
}

impl Newest {
    fn add(&mut self, path: String, size: i64, mtime_unix: i64) {
        self.matched += 1;
        let file = File {
            mtime_unix,
            path,
            size,
        };
        let at = self.files.partition_point(|f| *f > file);
        if at < NEWEST {
            self.files.insert(at, file);
            self.files.truncate(NEWEST);
        }
    }
}

impl<'a> Search<'a> {
    fn new(files: &'a dyn Files, page: &'a Page<'a, Checked>) -> Self {
        Search {
            files,
            page,
            found: Newest::default(),
            found_dirs: Newest::default(),
            links: 0,
            dirs: 0,
            missing: String::new(),
            unread: String::new(),
        }
    }

    fn run(&mut self, path: &str) -> Result<(), Stop> {
        let names: Vec<&str> = path.split('/').filter(|n| !n.is_empty()).collect();
        let plain = path.len() <= MAX_PATH && !names.iter().any(|n| matches!(*n, "." | ".."));
        let (Some((last, parents)), true, true) =
            (names.split_last(), path.starts_with('/'), plain)
        else {
            return Err((Status::Invalid, "not an absolute path".into()));
        };
        let mut dirs = vec!["/".to_string()];
        for name in parents {
            if !is_pattern(name) {
                dirs.iter_mut().for_each(|d| *d = join_child(d, name));
                continue;
            }
            let mut next = Vec::new();
            for dir in dirs {
                self.list(&dir, name, &mut |_, path, e| {
                    if e.is_dir && next.len() <= MAX_DIRS {
                        next.push(path);
                    }
                })?;
                if next.len() > MAX_DIRS {
                    let why = format!("more than {MAX_DIRS} directories");
                    return Err((Status::TooMany, why));
                }
            }
            dirs = next;
            // Those above do not count: their children have to exist.
            self.dirs = 0;
        }
        for dir in dirs {
            if is_pattern(last) {
                self.list(&dir, last, &mut |s, path, e| {
                    s.add(e.is_dir, path, e.size, e.mtime_unix)
                })?;
            } else {
                self.one(&dir, last);
            }
        }
        Ok(())
    }

    fn add(&mut self, is_dir: bool, path: String, size: i64, mtime_unix: i64) {
        match is_dir {
            true => self.found_dirs.add(path, 0, mtime_unix),
            false => self.found.add(path, size, mtime_unix),
        }
    }

    /// list gives what is in dir and matches the name, but for links.
    fn list(
        &mut self,
        dir: &str,
        name: &str,
        each: &mut dyn FnMut(&mut Self, String, ListEntryFull),
    ) -> Result<(), Stop> {
        let mut entries = 0;
        let files = self.files;
        let more = files.list(dir, MAX_ENTRIES, &mut |e| {
            entries += 1;
            if !matches(name, &e.name) {
                return;
            }
            let path = join_child(dir, &e.name);
            match self.is_link(&path, &e) {
                true => self.links += 1,
                false => each(self, path, e),
            }
        });
        self.page.charge(entries * 200);
        match more {
            Ok(true) => {
                let why = format!("more than {MAX_ENTRIES} entries in {dir}");
                return Err((Status::TooMany, why));
            }
            Ok(false) => self.dirs += 1,
            Err(e) => self.failed(dir, e),
        }
        Ok(())
    }

    /// one looks at a path without a pattern, where a link is followed.
    fn one(&mut self, dir: &str, name: &str) {
        let path = join_child(dir, name);
        self.page.charge(0);
        match self.files.stat(&path) {
            // A link that leads nowhere is no file.
            Ok(st) if !st.link_target.is_empty() => self.dirs += 1,
            Ok(st) => self.add(st.is_dir, path, st.size, st.mtime_unix),
            Err(HostError::NotFound) => match self.files.stat(dir) {
                Ok(_) => self.dirs += 1,
                Err(e) => self.failed(dir, e),
            },
            Err(e) => self.failed(&path, e),
        }
    }

    fn failed(&mut self, path: &str, e: HostError) {
        match e {
            HostError::NotFound if self.missing.is_empty() => self.missing = path.to_string(),
            HostError::NotFound => {}
            e if self.unread.is_empty() => self.unread = format!("{path}: {}", e.message()),
            _ => {}
        }
    }

    /// is_link: agents before #566 do not say it, but a link has mode 0777.
    fn is_link(&self, path: &str, e: &ListEntryFull) -> bool {
        e.is_link.unwrap_or_else(|| {
            !e.is_dir && e.mode == Some(0o777) && self.page.readlink(path).is_ok()
        })
    }

    fn finish(self, path: &str, result: Result<(), Stop>) -> Checked {
        let mut out = Checked {
            path: collector::text::cut(path, MAX_PATH).0.to_string(),
            ..Default::default()
        };
        if let Err((status, message)) = result {
            return Checked {
                status,
                message,
                ..out
            };
        }
        out.is_dir = self.found.matched == 0 && self.found_dirs.matched > 0;
        let found = match out.is_dir {
            true => self.found_dirs,
            false => self.found,
        };
        (out.matched, out.files, out.links) = (found.matched, found.files, self.links);
        if !self.unread.is_empty() {
            (out.status, out.message) = (Status::Unreadable, self.unread);
        } else if out.matched == 0 && self.dirs == 0 && !self.missing.is_empty() {
            (out.status, out.message) = (Status::Missing, self.missing);
        }
        out
    }
}

fn is_pattern(name: &str) -> bool {
    name.contains(['*', '?'])
}

fn matches(pattern: &str, name: &str) -> bool {
    (pattern.starts_with('.') || !name.starts_with('.')) && glob::matches(pattern, name)
}

#[cfg(test)]
#[path = "newest_test.rs"]
mod tests;
