//! One page of a paged collector, see docs/plugins/COLLECTORS.md.

use crate::host::{read_file, Host, HostError, Stat};
use crate::text::json_len;
use serde::Serialize;
use std::cell::Cell;

const DEFAULT_MAX_ITEMS: usize = 500;
const MAX_MAX_ITEMS: usize = 1000;
const DEFAULT_MAX_BYTES: usize = 400_000;
const MIN_MAX_BYTES: usize = 16_384;
const MAX_MAX_BYTES: usize = 700_000;
/// Room kept for the response's own fields.
const ENVELOPE: usize = 6 * 1024;

/// Work a page may do before it ends without being full, so that it also
/// ends in time on a host with much to read and little to report.
const MAX_COST: usize = 16 << 20;
const HOST_CALL_COST: usize = 2048;

/// The answer to push when an item does not fit.
#[derive(Debug, PartialEq)]
pub struct Full;

pub struct Page<'a, T> {
    pub host: &'a dyn Host,
    pub items: Vec<T>,
    pub truncated: bool,
    /// The agent did not say who owns something.
    owner_missing: Cell<bool>,
    used: usize,
    max_items: usize,
    max_bytes: usize,
    cost: Cell<usize>,
    too_large: fn(&T) -> T,
}

impl<'a, T: Serialize> Page<'a, T> {
    /// new makes a page for a request, where 0 means the default.
    /// too_large gives what replaces an item that does not fit an empty
    /// page: a warning that names it.
    pub fn new(
        host: &'a dyn Host,
        max_items: usize,
        max_bytes: usize,
        too_large: fn(&T) -> T,
    ) -> Self {
        let or_default = |v: usize, default: usize| if v == 0 { default } else { v };
        Page {
            host,
            items: Vec::new(),
            truncated: false,
            owner_missing: Cell::new(false),
            used: ENVELOPE,
            max_items: or_default(max_items, DEFAULT_MAX_ITEMS).min(MAX_MAX_ITEMS),
            max_bytes: or_default(max_bytes, DEFAULT_MAX_BYTES).clamp(MIN_MAX_BYTES, MAX_MAX_BYTES),
            cost: Cell::new(0),
            too_large,
        }
    }

    /// push adds an item, or says that it belongs on the next page. An
    /// empty page always takes something, so every page makes progress.
    pub fn push(&mut self, item: T) -> Result<(), Full> {
        let size = json_len(&item);
        let fits = self.used + size <= self.max_bytes;
        if self.items.len() >= self.max_items || (!fits && !self.items.is_empty()) {
            return Err(Full);
        }
        if fits {
            self.used += size;
            self.items.push(item);
        } else {
            self.truncated = true;
            self.items.push((self.too_large)(&item));
        }
        Ok(())
    }

    /// worked says that the page did enough and should end.
    pub fn worked(&self) -> bool {
        self.cost.get() > MAX_COST
    }

    pub fn owner_missing(&self) -> bool {
        self.owner_missing.get()
    }

    /// charge counts what a plugin read by itself.
    pub fn charge(&self, bytes: usize) {
        self.cost.set(self.cost.get() + HOST_CALL_COST + bytes);
    }

    pub fn stat(&self, path: &str) -> Result<Stat, HostError> {
        self.charge(0);
        let st = self.host.stat(path)?;
        if st.uid.is_none() {
            self.owner_missing.set(true);
        }
        Ok(st)
    }

    /// list returns the entries in name order and whether there are more
    /// than max.
    pub fn list(
        &self,
        path: &str,
        max: usize,
    ) -> Result<(Vec<crate::host::DirEntry>, bool), HostError> {
        let listed = self.host.list(path, max)?;
        self.charge(listed.0.len() * 200);
        Ok(listed)
    }

    /// read_text reads a whole file, whatever its size says.
    pub fn read_text(&self, path: &str) -> Result<String, HostError> {
        let text = self.host.read_text(path);
        self.charge(text.as_ref().map_or(0, String::len));
        text
    }

    pub fn readlink(&self, path: &str) -> Result<String, HostError> {
        self.charge(0);
        self.host.readlink(path)
    }

    /// read returns up to max bytes of a file as stat_file described it,
    /// and whether it has more.
    pub fn read(&self, path: &str, st: &Stat, max: usize) -> Result<(Vec<u8>, bool), HostError> {
        let read = read_file(self.host, path, st.size, max)?;
        self.charge(read.0.len());
        Ok(read)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::fake::FakeHost;

    #[test]
    fn a_page_is_bounded_and_always_moves() {
        let host = FakeHost::new(|_| true);
        let mut page = Page::new(&host, 2, 1, |s: &String| format!("cut {}", s.len()));
        assert_eq!(page.push("x".repeat(20_000)), Ok(()));
        assert_eq!(
            (page.items[0].as_str(), page.truncated),
            ("cut 20000", true)
        );
        assert_eq!(page.push("y".repeat(20_000)), Err(Full));
        assert_eq!(page.push("y".into()), Ok(()));
        assert_eq!(page.push("z".into()), Err(Full));
    }
}
