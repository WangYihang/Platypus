//! Reading for one source: what goes wrong becomes a warning among its
//! items, and what one source may read is bounded.

use crate::host::{DirEntry, HostError, Stat};
use crate::page::Page;
use crate::text::{holds_private_key, Warning};
use serde::Serialize;

const MAX_FILE: usize = 1 << 20;
const MAX_READ: usize = 32 << 20;

/// Something left out on purpose, and how much of it.
#[derive(Serialize, Debug, Clone, PartialEq)]
pub struct Count {
    pub name: &'static str,
    pub value: usize,
}

/// Source collects the items of one source; I is the plugin's own type.
pub struct Source<'a, I> {
    page: &'a Page<'a, I>,
    pub items: Vec<I>,
    read: usize,
}

impl<'a, I: Serialize + From<Warning> + From<Count>> Source<'a, I> {
    pub fn new(page: &'a Page<'a, I>) -> Self {
        Source {
            page,
            items: Vec::new(),
            read: 0,
        }
    }

    pub fn push(&mut self, item: impl Into<I>) {
        self.items.push(item.into());
    }

    pub fn warn(&mut self, code: &'static str, path: &str, line: usize, message: &str) {
        self.push(Warning::new(code, path, line, message));
    }

    /// count says how much was left out on purpose.
    pub fn count(&mut self, name: &'static str, value: usize) {
        self.push(Count { name, value });
    }

    /// ok turns an error into a warning. A file that is not there is none.
    pub fn ok<T>(&mut self, path: &str, got: Result<T, HostError>) -> Option<T> {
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

    pub fn stat(&self, path: &str) -> Result<Stat, HostError> {
        self.page.stat(path)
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
        let listed = self.list_or_error(dir, max);
        self.ok(dir, listed).unwrap_or_default()
    }

    /// list_or_error is list for a caller that reports the error itself.
    pub fn list_or_error(&mut self, dir: &str, max: usize) -> Result<Vec<DirEntry>, HostError> {
        let (entries, more) = self.page.list(dir, max)?;
        if more {
            let msg = format!("only the first {max} entries were read");
            self.warn("directory_too_large", dir, 0, &msg);
        }
        Ok(entries)
    }

    pub fn is_link(&self, path: &str) -> bool {
        self.link(path).is_some()
    }

    /// link is what a symlink says, None for anything else.
    pub fn link(&self, path: &str) -> Option<String> {
        self.page.readlink(path).ok()
    }

    pub fn link_target(&self, path: &str, entry: &DirEntry) -> Option<String> {
        entry.may_be_link().then(|| self.link(path))?
    }

    /// text reads a configuration, None when it is empty or holds a private
    /// key.
    pub fn text(&mut self, path: &str, st: &Stat) -> Option<String> {
        let data = self.bytes(path, st)?;
        if holds_private_key(&data) {
            self.warn("private_key", path, 0, "not parsed: it holds a private key");
            return None;
        }
        Some(String::from_utf8_lossy(&data).into_owned())
    }

    /// bytes reads a file, None when it is empty. A file of size 0 is not
    /// opened: it may be a FIFO, which would block the agent.
    pub fn bytes(&mut self, path: &str, st: &Stat) -> Option<Vec<u8>> {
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
        Some(data)
    }
}
