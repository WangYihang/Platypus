//! Paging over named sources, see docs/plugins/COLLECTORS.md.
//!
//! A collector has groups, read in order, each a list of sources by name: a
//! file, a part of the system or an account. A source gives its items in one
//! go; the cursor names the source and the next item in it.

use crate::accounts::{read_accounts, Account, Accounts};
use crate::host::Host;
use crate::page::{Full, Page};
use crate::text::Warning;
use serde::{Deserialize, Serialize};
use std::collections::{BTreeMap, BTreeSet};

#[derive(Deserialize, Default)]
pub struct Request {
    #[serde(default)]
    pub cursor: String,
    #[serde(default)]
    pub max_items: usize,
    #[serde(default)]
    pub max_bytes: usize,
}

#[derive(Serialize)]
pub struct Response<I> {
    pub items: Vec<I>,
    /// Pass it back as cursor, until done.
    pub next_cursor: String,
    pub done: bool,
    /// An item was replaced by a warning because it does not fit a page.
    pub truncated: bool,
    /// The agent is too old to tell who owns a file.
    pub owner_missing: bool,
}

/// What a plugin has to say about its sources.
pub trait Sources {
    type Item: Serialize + Clone + From<Warning>;
    const GROUPS: usize;

    /// names returns those of a group's sources, and what to say about the
    /// group itself.
    fn names(&self, page: &Page<Self::Item>, group: usize) -> (BTreeSet<String>, Vec<Self::Item>);
    fn load(&self, page: &Page<Self::Item>, group: usize, name: &str) -> Vec<Self::Item>;
    /// place is the path and line of an item that does not fit a page.
    fn place(item: &Self::Item) -> (&str, usize);
}

/// Where the next page starts. The list of sources may have changed since;
/// then it goes on with the one after it by name.
#[derive(Serialize, Deserialize, Default, Clone, PartialEq, Debug)]
struct Cursor {
    group: usize,
    source: String,
    item: usize,
    /// Of the items before, to see that the source is the same.
    stamp: u64,
}

/// collect returns one page. make gives the sources, for each page anew.
pub fn collect<S: Sources>(
    host: &dyn Host,
    req: &Request,
    make: impl FnOnce(&dyn Host) -> S,
) -> Result<Response<S::Item>, String> {
    let mut at = Cursor::default();
    if !req.cursor.is_empty() {
        at = serde_json::from_str(&req.cursor).map_err(|e| format!("bad cursor: {e}"))?;
    }
    let mut page = Page::new(host, req.max_items, req.max_bytes, too_large::<S>);
    let next = fill(&mut page, at, &make(host));
    let next_cursor = next.as_ref().and_then(|c| serde_json::to_string(c).ok());
    Ok(Response {
        owner_missing: page.owner_missing(),
        truncated: page.truncated,
        items: page.items,
        done: next.is_none(),
        next_cursor: next_cursor.unwrap_or_default(),
    })
}

/// too_large replaces an item that does not fit a page.
pub fn too_large<S: Sources>(item: &S::Item) -> S::Item {
    let (path, line) = S::place(item);
    let msg = "not listed: too large for a page of this size";
    Warning::new("entry_too_large", path, line, msg).into()
}

/// fill adds items from `at` on and returns where the next page starts.
fn fill<S: Sources>(page: &mut Page<S::Item>, at: Cursor, sources: &S) -> Option<Cursor> {
    let mut worked = false;
    for n in at.group..S::GROUPS {
        let start = if n == at.group {
            at.clone()
        } else {
            Cursor::default()
        };
        let (names, notes) = sources.names(page, n);
        // The notes come first, under a name that sorts before the others.
        for name in std::iter::once(String::new()).chain(names) {
            if name < start.source {
                continue;
            }
            let mut from = Cursor {
                group: n,
                source: name.clone(),
                ..Default::default()
            };
            if worked && page.worked() {
                return Some(from);
            }
            worked = true;
            let items = match name.is_empty() {
                true => notes.clone(),
                false => sources.load(page, n, &name),
            };
            if name == start.source {
                (from.item, from.stamp) = (start.item, start.stamp);
            }
            if let Err(next) = push_from(page, &items, from) {
                return Some(next);
            }
        }
    }
    None
}

/// push_from adds the items from the cursor on, or returns where the next
/// page goes on.
fn push_from<I>(page: &mut Page<I>, items: &[I], from: Cursor) -> Result<(), Cursor>
where
    I: Serialize + Clone + From<Warning>,
{
    if from.item > 0 && from.stamp != stamp(items, from.item) {
        let msg = "changed while it was read: entries may be missing or old";
        let note = Warning::new("file_changed", &from.source, 0, msg).into();
        // The page is still empty, so there is room.
        let _ = page.push(note);
    }
    for (i, item) in items.iter().enumerate().skip(from.item) {
        if page.push(item.clone()) == Err(Full) {
            return Err(Cursor {
                item: i,
                stamp: stamp(items, i),
                ..from
            });
        }
    }
    Ok(())
}

/// stamp is an FNV-1a hash of the first items.
fn stamp<I: Serialize>(items: &[I], count: usize) -> u64 {
    let mut hash = 0xcbf2_9ce4_8422_2325_u64;
    for item in items.iter().take(count) {
        for b in serde_json::to_vec(item).unwrap_or_default() {
            hash = (hash ^ u64::from(b)).wrapping_mul(0x100_0000_01b3);
        }
    }
    hash
}

/// accounts_and_notes is read_accounts with its errors among the notes.
pub fn accounts_and_notes(host: &dyn Host) -> Accounts {
    let mut errors = Vec::new();
    let mut accounts = read_accounts(host, &mut errors);
    for e in errors {
        let note = Warning::new("accounts", "/etc/passwd", 0, &e);
        accounts.notes.push(note);
    }
    accounts
}

/// homes gives each home to one account: many system accounts share "/"
/// or "/bin". One that can log in goes first.
pub fn homes(accounts: &Accounts) -> BTreeMap<&str, &Account> {
    let mut out: BTreeMap<&str, &Account> = BTreeMap::new();
    for a in accounts.by_name.values() {
        let known = out.entry(a.home.trim_end_matches('/')).or_insert(a);
        if a.login_shell() && !known.login_shell() {
            *known = a;
        }
    }
    out
}
