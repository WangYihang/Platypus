//! Reading for one source: what goes wrong becomes a warning among its
//! items, and what one source may read is bounded.

use crate::entry::{Entry, Item};
use collector::host::{DirEntry, HostError, Stat};
use collector::page::Page;
use collector::text::{holds_private_key, Warning};

const MAX_FILE: usize = 1 << 20;
const MAX_READ: usize = 32 << 20;

pub struct Source<'a> {
    page: &'a Page<'a, Item>,
    pub items: Vec<Item>,
    read: usize,
}

impl<'a> Source<'a> {
    pub fn new(page: &'a Page<'a, Item>) -> Self {
        Source {
            page,
            items: Vec::new(),
            read: 0,
        }
    }

    pub fn push(&mut self, entry: Entry) {
        self.items.push(entry.finish());
    }

    pub fn warn(&mut self, code: &'static str, path: &str, line: usize, message: &str) {
        let w = Warning::new(code, path, line, message);
        self.items.push(Item::Warning(w));
    }

    /// count says how much was left out on purpose.
    pub fn count(&mut self, name: &'static str, value: usize) {
        self.items.push(Item::Count { name, value });
    }

    /// ok turns an error into a warning. A file that is not there is none.
    fn ok<T>(&mut self, path: &str, got: Result<T, HostError>) -> Option<T> {
        match got {
            Ok(v) => Some(v),
            Err(HostError::NotFound) => None,
            Err(e) => {
                let mut message = e.message();
                if e == HostError::OutOfScope {
                    if let Ok(target) = self.page.readlink(path) {
                        message = format!("links to {target}, {message}");
                    }
                }
                self.warn(e.code(), path, 0, &message);
                None
            }
        }
    }

    /// file is the state of a file, None for anything else.
    pub fn file(&mut self, path: &str) -> Option<Stat> {
        let st = self.page.stat(path);
        self.ok(path, st).filter(|st| !st.is_dir)
    }

    pub fn exists(&self, path: &str) -> bool {
        self.page.stat(path).is_ok()
    }

    /// list returns what is in a directory, by name.
    pub fn list(&mut self, dir: &str, max: usize) -> Vec<DirEntry> {
        let listed = self.page.list(dir, max);
        let Some((entries, more)) = self.ok(dir, listed) else {
            return Vec::new();
        };
        if more {
            let msg = format!("only the first {max} entries were read");
            self.warn("directory_too_large", dir, 0, &msg);
        }
        entries
    }

    pub fn link_target(&self, path: &str, entry: &DirEntry) -> Option<String> {
        entry.may_be_link().then(|| self.page.readlink(path).ok())?
    }

    /// text reads a file, None when it is empty. A file of size 0 is not
    /// opened: it may be a FIFO, which would block the agent.
    pub fn text(&mut self, path: &str, st: &Stat) -> Option<String> {
        if st.size == 0 {
            return None;
        }
        if self.read > MAX_READ {
            self.warn(
                "not_read",
                path,
                0,
                "not read: 32 MiB were read for this source",
            );
            return None;
        }
        let read = self.page.read(path, st, MAX_FILE);
        let (data, more) = self.ok(path, read)?;
        self.read += data.len();
        if more {
            self.warn("file_too_large", path, 0, "only the first 1 MiB was read");
        }
        if holds_private_key(&data) {
            self.warn("private_key", path, 0, "not parsed: it holds a private key");
            return None;
        }
        Some(String::from_utf8_lossy(&data).into_owned())
    }
}
