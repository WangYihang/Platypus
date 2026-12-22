//! collect_hardware: all items, paged; see docs/plugins/COLLECTORS.md.
//!
//! The groups are read in order, each a list of names: a device, a module or
//! a part of the system. The cursor has the group and the last name, so what
//! comes and goes between two pages moves nothing else.

use crate::devices::{pci, usb};
use crate::disks::disk;
use crate::ids::Ids;
use crate::item::{too_large, Item};
use crate::kernel::Modules;
use crate::reader::Reader;
use crate::system;
use collector::host::Host;
use collector::page::Page;
use serde::{Deserialize, Serialize};

const MAX_DEVICES: usize = 2000;
const MAX_BLOCK: usize = 8000;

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
pub struct Response {
    pub items: Vec<Item>,
    /// Pass it back as cursor, until done.
    pub next_cursor: String,
    pub done: bool,
    /// An item was replaced by a warning because it does not fit a page.
    pub truncated: bool,
}

#[derive(Clone, Copy)]
enum Group {
    System,
    Pci,
    Usb,
    Disks,
    Modules,
}
const GROUPS: [Group; 5] = [
    Group::System,
    Group::Pci,
    Group::Usb,
    Group::Disks,
    Group::Modules,
];

/// Where the next page starts.
#[derive(Serialize, Deserialize, Default, Clone)]
struct Cursor {
    group: usize,
    /// The name to go on with, and how many of its items are done.
    name: String,
    item: usize,
}

pub fn collect(host: &dyn Host, req: &Request) -> Result<Response, String> {
    let mut at = Cursor::default();
    if !req.cursor.is_empty() {
        at = serde_json::from_str(&req.cursor).map_err(|e| format!("bad cursor: {e}"))?;
    }
    let mut page = Page::new(host, req.max_items, req.max_bytes, too_large);
    let next = fill(&mut page, &at);
    let next_cursor = next.as_ref().and_then(|c| serde_json::to_string(c).ok());
    Ok(Response {
        truncated: page.truncated,
        items: page.items,
        done: next.is_none(),
        next_cursor: next_cursor.unwrap_or_default(),
    })
}

/// fill adds items from `at` on and returns where the next page starts.
fn fill(page: &mut Page<Item>, at: &Cursor) -> Option<Cursor> {
    let mut worked = false;
    for (n, group) in GROUPS.iter().enumerate().skip(at.group) {
        let (names, notes, mut source) = open(page, *group);
        // The notes come first, under a name that sorts before the others.
        for name in std::iter::once(String::new()).chain(names) {
            let start = if n == at.group { at.name.as_str() } else { "" };
            if name.as_str() < start {
                continue;
            }
            let here = |item| Cursor {
                group: n,
                name: name.clone(),
                item,
            };
            if worked && page.worked() {
                return Some(here(0));
            }
            worked = true;
            let items = match name.is_empty() {
                true => notes.clone(),
                false => source.read(page, &name),
            };
            let done = if n == at.group && name == at.name {
                at.item
            } else {
                0
            };
            for (i, item) in items.into_iter().enumerate().skip(done) {
                if page.push(item).is_err() {
                    return Some(here(i));
                }
            }
        }
    }
    None
}

/// What reading the names of a group needs to be read only once.
enum Source {
    System,
    Pci(Ids),
    Usb(Ids),
    /// Every block device with the one it is a partition of, or "".
    Disks(Vec<(String, String)>),
    Modules(Modules),
}

/// open returns the names of a group in order, and what to say about it.
fn open(page: &Page<Item>, group: Group) -> (Vec<String>, Vec<Item>, Source) {
    let mut r = Reader::new(page);
    let (mut names, source) = match group {
        Group::System => (
            system::PARTS.map(|(n, _)| n.to_string()).to_vec(),
            Source::System,
        ),
        Group::Pci => {
            let names = r.names("/sys/bus/pci/devices", MAX_DEVICES);
            let ids = Ids::read(&mut r, "pci.ids", names.is_empty());
            (names, Source::Pci(ids))
        }
        Group::Usb => {
            // 1-0:1.0 is an interface of a device, usb1 a hub of the host.
            let mut names = r.names("/sys/bus/usb/devices", MAX_BLOCK);
            names.retain(|n| !n.contains(':'));
            let ids = Ids::read(&mut r, "usb.ids", names.is_empty());
            (names, Source::Usb(ids))
        }
        Group::Disks => {
            let all = crate::disks::list(&mut r, MAX_BLOCK);
            let whole = all.iter().filter(|(_, of)| of.is_empty());
            (whole.map(|(n, _)| n.clone()).collect(), Source::Disks(all))
        }
        Group::Modules => {
            let modules = Modules::read(&mut r);
            (modules.names(), Source::Modules(modules))
        }
    };
    names.sort();
    (names, r.finish(), source)
}

impl Source {
    fn read(&mut self, page: &Page<Item>, name: &str) -> Vec<Item> {
        let mut r = Reader::new(page);
        match self {
            Source::System => {
                if let Some((_, read)) = system::PARTS.iter().find(|(n, _)| *n == name) {
                    read(&mut r);
                }
            }
            Source::Pci(ids) => pci(&mut r, name, ids),
            Source::Usb(ids) => usb(&mut r, name, ids),
            Source::Disks(all) => disk(&mut r, name, all),
            Source::Modules(modules) => modules.module(&mut r, name),
        }
        r.finish()
    }
}

#[cfg(test)]
#[path = "collect_test.rs"]
mod tests;
