//! The state of the files that a server watches (#466): owner, mode, checksum
//! and, for a file it asks for, the content. The server sends the list.

use crate::secrets;
use base64::{engine::general_purpose::STANDARD, Engine as _};
use collector::glob;
use collector::host::{Host, HostError, Stat, CHUNK};
use collector::page::Page;
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use std::collections::BTreeMap;

/// Files of a host, and what is read of them in all.
const MAX_FILES: usize = 2000;
const MAX_READ: u64 = 64 << 20;
/// Of a larger file only what stat says is known.
const MAX_FILE: u64 = 16 << 20;
/// Content leaves the host up to this size.
const MAX_CONTENT: usize = 256 << 10;
const MAX_DEPTH: usize = 8;
const MAX_IN_DIR: usize = 5000;
const MAX_PATH: usize = 4096;
const MAX_LINKS: usize = 8;

/// A file, or a directory with all that is below it.
#[derive(Deserialize, Default, Clone)]
pub struct Entry {
    /// `*` and `?` stay within a name.
    pub path: String,
    /// What to leave out: a name, or with a `/` a whole path.
    #[serde(default)]
    pub exclude: Vec<String>,
    /// Without it only owner and mode are looked at.
    #[serde(default)]
    pub content: bool,
}

impl Entry {
    /// covers says whether path is of this entry.
    fn covers(&self, path: &str) -> bool {
        let depth = self.path.matches('/').count();
        let ends = path.char_indices().filter(|(i, c)| *c == '/' && *i > 0);
        let ends: Vec<usize> = ends.map(|(i, _)| i).chain([path.len()]).collect();
        depth > 0
            && ends.len() >= depth
            && glob::matches(&self.path, &path[..ends[depth - 1]])
            && !ends[depth - 1..]
                .iter()
                .any(|end| self.excludes(&path[..*end]))
    }

    fn excludes(&self, path: &str) -> bool {
        let name = path.rsplit('/').next().unwrap_or_default();
        self.exclude.iter().any(|p| match p.contains('/') {
            true => glob::matches(p, path),
            false => glob::matches(p, name),
        })
    }
}

#[derive(Deserialize, Default)]
pub struct HashRequest {
    pub entries: Vec<Entry>,
    #[serde(default)]
    pub cursor: String,
    #[serde(default)]
    pub max_bytes: usize,
}

#[derive(Deserialize, Default)]
pub struct ContentRequest {
    pub paths: Vec<String>,
    #[serde(default)]
    pub max_bytes: usize,
}

#[derive(Serialize, Default, Debug, Clone, PartialEq)]
pub struct File {
    pub path: String,
    /// file, dir, link, other or missing; empty with an error.
    #[serde(rename = "type")]
    pub kind: &'static str,
    /// Where a link leads. What follows is of the file there.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub target: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub sha256: String,
    pub size: u64,
    pub mode: u32,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub uid: Option<u32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub gid: Option<u32>,
    pub mtime_unix: i64,
    /// Why the content must stay on the host.
    #[serde(skip_serializing_if = "str::is_empty")]
    pub private: &'static str,
    /// Why this, and what is below it, could not be looked at.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub error: String,
    /// The base64 of it, when asked for.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub content: Option<String>,
}

#[derive(Serialize, Debug)]
pub struct Files {
    pub items: Vec<File>,
    pub next_cursor: String,
    pub done: bool,
    /// Why what comes after the last item was not looked at.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub stopped: String,
}

/// Where the next page starts, and what the pages before had.
#[derive(Serialize, Deserialize, Default)]
struct Cursor {
    entry: usize,
    after: String,
    files: usize,
    read: u64,
}

pub fn hash_files(host: &dyn Host, req: &HashRequest) -> Result<Files, String> {
    let mut at = Cursor::default();
    if !req.cursor.is_empty() {
        at = serde_json::from_str(&req.cursor).map_err(|e| format!("bad cursor: {e}"))?;
    }
    let mut page = Page::new(host, 1000, req.max_bytes, too_large);
    let stopped = fill(&mut page, &req.entries, &mut at);
    let done = at.entry >= req.entries.len() || !stopped.is_empty();
    Ok(Files {
        items: page.items,
        next_cursor: match done {
            true => String::new(),
            false => serde_json::to_string(&at).unwrap_or_default(),
        },
        done,
        stopped,
    })
}

/// fill adds files from `at` on, which it moves, and says which limit of the
/// host it met.
fn fill(page: &mut Page<File>, entries: &[Entry], at: &mut Cursor) -> String {
    while let Some(entry) = entries.get(at.entry) {
        for (path, found) in candidates(page, entry) {
            // One path is of the first entry that covers it.
            if path <= at.after || entries[..at.entry].iter().any(|e| e.covers(&path)) {
                continue;
            }
            if page.worked() {
                return String::new();
            }
            if at.files >= MAX_FILES {
                return format!("more than {MAX_FILES} files");
            }
            if at.read > MAX_READ {
                return format!("more than {} MiB to read", MAX_READ >> 20);
            }
            let file = match found {
                Found::Unread(why) => Some(failed(&path, why)),
                Found::File { named, link } => {
                    let got = look(page, &path, named, link, entry.content);
                    at.read += got.read;
                    got.file
                }
            };
            if file.is_some_and(|f| page.push(f).is_err()) {
                return String::new();
            }
            at.files += 1;
            at.after = path;
        }
        at.entry += 1;
        at.after.clear();
    }
    String::new()
}

/// file_contents returns the first of the paths, as many as fit a page.
pub fn file_contents(host: &dyn Host, req: &ContentRequest) -> Files {
    let mut page = Page::new(host, 1000, req.max_bytes, too_large);
    let mut left = false;
    for path in &req.paths {
        let got = look(&page, path, true, true, true);
        let gone = || failed(path, "missing".into());
        let mut file = got.file.unwrap_or_else(gone);
        if let Some(data) = got.content.filter(|_| file.private.is_empty()) {
            file.content = Some(STANDARD.encode(data));
        }
        if page.push(file).is_err() || page.worked() {
            left = true;
            break;
        }
    }
    Files {
        items: page.items,
        next_cursor: String::new(),
        done: !left,
        stopped: String::new(),
    }
}

fn failed(path: &str, why: String) -> File {
    File {
        path: collector::text::cut(path, MAX_PATH).0.to_string(),
        error: why,
        ..Default::default()
    }
}

fn too_large(f: &File) -> File {
    failed(&f.path, "too large for a page of this size".into())
}

enum Found {
    /// named: an entry has this very path. link: it may be a link.
    File {
        named: bool,
        link: bool,
    },
    Unread(String),
}

/// candidates are the paths of an entry, in the order of their names.
fn candidates(page: &Page<File>, entry: &Entry) -> BTreeMap<String, Found> {
    let mut out = BTreeMap::new();
    let mut dirs = vec![String::new()];
    let names: Vec<&str> = entry.path.split('/').skip(1).collect();
    for (i, name) in names.iter().enumerate() {
        let mut next = Vec::new();
        for dir in dirs {
            if !name.contains(['*', '?']) {
                next.push(format!("{dir}/{name}"));
                continue;
            }
            for (path, _) in list(page, &dir, &mut out) {
                if glob::matches(&names[..=i].join("/"), &path[1..]) {
                    next.push(path);
                }
            }
        }
        dirs = next;
    }
    for path in dirs.into_iter().filter(|p| !entry.excludes(p)) {
        walk(page, entry, &path, 0, &mut out);
        let itself = Found::File {
            named: true,
            link: true,
        };
        out.entry(path).or_insert(itself);
    }
    out
}

/// list is what is in dir. That it cannot be read is a candidate of its own.
fn list(page: &Page<File>, dir: &str, out: &mut BTreeMap<String, Found>) -> Vec<(String, Stat)> {
    let at = if dir.is_empty() { "/" } else { dir };
    match page.list(at, MAX_IN_DIR) {
        Ok((entries, more)) => {
            if more {
                let why = format!("more than {MAX_IN_DIR} entries");
                out.insert(at.to_string(), Found::Unread(why));
            }
            let path = |name: String| format!("{dir}/{name}");
            entries
                .into_iter()
                .map(|e| (path(e.name), e.stat))
                .collect()
        }
        Err(HostError::NotFound) => Vec::new(),
        Err(e) => {
            out.insert(at.to_string(), Found::Unread(e.message()));
            Vec::new()
        }
    }
}

fn walk(
    page: &Page<File>,
    entry: &Entry,
    dir: &str,
    depth: usize,
    out: &mut BTreeMap<String, Found>,
) {
    if out.len() > 2 * MAX_FILES || (depth == 0 && !page.stat(dir).is_ok_and(|st| st.is_dir)) {
        return;
    }
    if depth > MAX_DEPTH {
        let why = format!("more than {MAX_DEPTH} levels deep");
        out.insert(dir.to_string(), Found::Unread(why));
        return;
    }
    for (path, st) in list(page, dir, out) {
        if entry.excludes(&path) {
            continue;
        }
        if st.is_dir {
            walk(page, entry, &path, depth + 1, out);
        }
        let found = Found::File {
            named: false,
            link: !st.is_dir && st.mode & 0o777 == 0o777,
        };
        out.entry(path).or_insert(found);
    }
}

#[derive(Default)]
struct Look {
    /// None: it is gone since it was listed.
    file: Option<File>,
    content: Option<Vec<u8>>,
    read: u64,
}

/// look reads the state of a path. A named one that is not there is missing.
fn look(page: &Page<File>, path: &str, named: bool, link: bool, content: bool) -> Look {
    if path.len() > MAX_PATH {
        return failed(path, "the path is too long".into()).into();
    }
    let mut file = File {
        path: path.to_string(),
        ..Default::default()
    };
    let chain = match link {
        true => links(page, path),
        false => Vec::new(),
    };
    if let Some((target, leads)) = chain.first() {
        file.kind = "link";
        file.target = collector::text::cut(target, MAX_PATH).0.to_string();
        if !named && !leads.starts_with("/etc/") {
            return file.into();
        }
    }
    let st = match page.stat(path) {
        Ok(st) => st,
        Err(HostError::NotFound) if !chain.is_empty() => return file.into(),
        Err(HostError::NotFound) if named => {
            file.kind = "missing";
            return file.into();
        }
        Err(HostError::NotFound) => return Look::default(),
        Err(e) => return failed(path, e.message()).into(),
    };
    let names = std::iter::once(path).chain(chain.iter().map(|(_, leads)| leads.as_str()));
    file.private = names
        .filter_map(secrets::by_path)
        .next()
        .unwrap_or_default();
    (file.mode, file.uid, file.gid) = (st.mode, st.uid, st.gid);
    if st.is_dir {
        file.private = "";
        if chain.is_empty() {
            file.kind = "dir";
        }
        return file.into();
    }
    if chain.is_empty() {
        file.kind = "file";
    }
    (file.size, file.mtime_unix) = (st.size, st.mtime_unix);
    if !content || st.size > MAX_FILE {
        return file.into();
    }
    match read(page, path, st) {
        Ok(got) => {
            file.sha256 = got.sha256;
            (file.size, file.mtime_unix) = (got.st.size, got.st.mtime_unix);
            (file.mode, file.uid, file.gid) = (got.st.mode, got.st.uid, got.st.gid);
            if let Some(why) = got.start.as_deref().and_then(secrets::by_content) {
                file.private = why;
            }
            Look {
                read: file.size,
                file: Some(file),
                content: got.start,
            }
        }
        Err(HostError::Other(e)) if e.contains("not_regular_file") => {
            file.kind = "other";
            file.into()
        }
        // The link leads nowhere, and what was looked at is the link itself.
        Err(HostError::NotFound) if !chain.is_empty() => File {
            path: file.path,
            kind: file.kind,
            target: file.target,
            ..Default::default()
        }
        .into(),
        Err(e) => failed(path, e.message()).into(),
    }
}

impl From<File> for Look {
    fn from(file: File) -> Self {
        Look {
            file: Some(file),
            ..Default::default()
        }
    }
}

/// links is what each link says from path on, and the path that it leads to.
fn links(page: &Page<File>, path: &str) -> Vec<(String, String)> {
    let mut out: Vec<(String, String)> = Vec::new();
    let mut at = path.to_string();
    while out.len() < MAX_LINKS {
        let Ok(target) = page.readlink(&at) else {
            break;
        };
        let dir = at.rsplit_once('/').map_or("", |(dir, _)| dir);
        at = match target.starts_with('/') {
            true => clean(&target),
            false => clean(&format!("{dir}/{target}")),
        };
        out.push((target, at.clone()));
    }
    out
}

/// clean takes `.` and `..` out of a path.
fn clean(path: &str) -> String {
    let mut parts: Vec<&str> = Vec::new();
    for part in path.split('/') {
        match part {
            "" | "." => {}
            ".." => {
                parts.pop();
            }
            _ => parts.push(part),
        }
    }
    format!("/{}", parts.join("/"))
}

struct Read {
    sha256: String,
    /// All of it, unless it is larger than MAX_CONTENT.
    start: Option<Vec<u8>>,
    st: Stat,
}

/// read hashes a file. One that changes meanwhile is read once more.
fn read(page: &Page<File>, path: &str, mut st: Stat) -> Result<Read, HostError> {
    for _ in 0..2 {
        let (sha256, start, size) = read_once(page, path, &st)?;
        let now = page.stat(path)?;
        let same = |a: &Stat, b: &Stat| (a.size, a.mtime_unix) == (b.size, b.mtime_unix);
        if same(&st, &now) && size == now.size {
            return Ok(Read {
                sha256,
                start,
                st: now,
            });
        }
        st = now;
    }
    Err(HostError::Other("it changed while it was read".into()))
}

type Once = (String, Option<Vec<u8>>, u64);

fn read_once(page: &Page<File>, path: &str, st: &Stat) -> Result<Once, HostError> {
    let (mut sha, mut size) = (Sha256::new(), 0u64);
    let mut start = Some(Vec::new());
    // A file of size 0 is not opened: it may be a FIFO.
    while st.size > 0 && size <= MAX_FILE {
        let (chunk, eof) = page.host.read_range(path, size, CHUNK)?;
        sha.update(&chunk);
        size += chunk.len() as u64;
        match &mut start {
            Some(s) if s.len() + chunk.len() <= MAX_CONTENT => s.extend(&chunk),
            _ => start = None,
        }
        if eof || chunk.is_empty() {
            break;
        }
    }
    page.charge(size as usize);
    let sha = sha.finalize();
    let hex = sha.iter().map(|b| format!("{b:02x}")).collect();
    Ok((hex, start, size))
}

#[cfg(test)]
#[path = "integrity_test.rs"]
mod tests;
