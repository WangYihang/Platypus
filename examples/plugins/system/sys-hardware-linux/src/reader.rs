//! Reading the small files of /proc and /sys.

use crate::item::Item;
use collector::host::HostError;
use collector::page::Page;
use collector::text::{clean, Warning};
use std::str::FromStr;

const MAX_VALUE: usize = 256;

/// Reader reads for one source of items and keeps what to say about it.
pub struct Reader<'a> {
    pub page: &'a Page<'a, Item>,
    pub items: Vec<Item>,
    denied: Vec<String>,
}

impl<'a> Reader<'a> {
    pub fn new(page: &'a Page<'a, Item>) -> Self {
        Reader {
            page,
            items: Vec::new(),
            denied: Vec::new(),
        }
    }

    pub fn finish(mut self) -> Vec<Item> {
        if let Some(first) = self.denied.first() {
            let msg = format!("not readable, with {} files in all", self.denied.len());
            let note = Warning::new("permission_denied", first, 0, &msg);
            self.items.push(Item::Warning(note));
        }
        self.items
    }

    /// raw is a file as it is, empty when it is not there. Many files of
    /// /sys answer with an error when the device has no such value, so only
    /// a refusal is reported.
    pub fn raw(&mut self, path: &str) -> String {
        match self.page.read_text(path) {
            Ok(text) => text,
            Err(e) => {
                self.refused(path, &e);
                String::new()
            }
        }
    }

    fn refused(&mut self, path: &str, e: &HostError) {
        match e {
            HostError::PermissionDenied => self.denied.push(path.to_string()),
            HostError::OutOfScope => self.warn(e.code(), path, &e.message()),
            _ => {}
        }
    }

    pub fn warn(&mut self, code: &'static str, path: &str, message: &str) {
        let note = Warning::new(code, path, 0, message);
        self.items.push(Item::Warning(note));
    }

    /// text is the value of a file.
    pub fn text(&mut self, path: &str) -> String {
        let raw = self.raw(path);
        clean(
            raw.trim_matches(|c: char| c.is_whitespace() || c == '\0'),
            MAX_VALUE,
        )
    }

    pub fn number<T: FromStr + Default>(&mut self, path: &str) -> T {
        self.raw(path).trim().parse().unwrap_or_default()
    }

    /// bytes reads up to max bytes of a file that is no text.
    pub fn bytes(&mut self, path: &str, max: usize) -> Vec<u8> {
        match self.page.host.read_range(path, 0, max) {
            Ok((data, _)) => data,
            Err(e) => {
                self.refused(path, &e);
                Vec::new()
            }
        }
    }

    /// names are the entries of a directory in name order, none when it is
    /// not there.
    pub fn names(&mut self, dir: &str, max: usize) -> Vec<String> {
        let (entries, more) = match self.page.list(dir, max) {
            Ok(listed) => listed,
            Err(e) => {
                self.refused(dir, &e);
                return Vec::new();
            }
        };
        if more {
            let msg = format!("only the first {max} entries were read");
            self.warn("directory_too_large", dir, &msg);
        }
        entries.into_iter().map(|e| e.name).collect()
    }

    /// real is where the link of a device leads. Files are read there: the
    /// agent takes one that is missing behind a link for one out of scope.
    pub fn real(&self, link: &str) -> String {
        match self.page.readlink(link) {
            Ok(target) => join(link.rsplit_once('/').map_or("", |(dir, _)| dir), &target),
            Err(_) => link.to_string(),
        }
    }

    /// link_name is the last part of where a link leads, such as the driver
    /// of a device.
    pub fn link_name(&self, path: &str) -> String {
        let target = self.page.readlink(path).unwrap_or_default();
        clean(target.rsplit('/').next().unwrap_or_default(), MAX_VALUE)
    }
}

/// join follows a relative link from the directory it is in.
fn join(dir: &str, target: &str) -> String {
    if target.starts_with('/') {
        return target.to_string();
    }
    let mut parts: Vec<&str> = dir.split('/').collect();
    for part in target.split('/') {
        match part {
            ".." => {
                parts.pop();
            }
            "." | "" => {}
            _ => parts.push(part),
        }
    }
    parts.join("/")
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn links() {
        assert_eq!(
            join("/sys/class/block", "../../devices/virtual/block/md0"),
            "/sys/devices/virtual/block/md0"
        );
        assert_eq!(join("/sys/class", "/x"), "/x");
        assert_eq!(join("/a", "../../../b"), "b");
    }
}
