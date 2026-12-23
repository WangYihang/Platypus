//! collect_hardware: all items, paged; see docs/plugins/COLLECTORS.md. A
//! source is a device, a module or a part of the system.

use crate::arrays::{self, array};
use crate::devices::{pci, usb};
use crate::disks::{self, disk};
use crate::ids::Ids;
use crate::item::Item;
use crate::kernel::Modules;
use crate::reader::Reader;
use crate::smart::Commands;
use crate::system;
use collector::host::Host;
use collector::page::Page;
use collector::walk::{Request, Response, Sources};
use std::cell::OnceCell;
use std::collections::BTreeSet;

const MAX_DEVICES: usize = 2000;
const MAX_BLOCK: usize = 8000;

const SYSTEM: usize = 0;
const PCI: usize = 1;
const USB: usize = 2;
const ARRAYS: usize = 3;
const DISKS: usize = 4;
const MODULES: usize = 5;

/// What the names of a group are read with, or needed for all its sources:
/// read once for a page.
struct Hardware<'a> {
    commands: &'a dyn Commands,
    pci: OnceCell<Ids>,
    usb: OnceCell<Ids>,
    /// Every block device with the one it is a partition of, or "".
    disks: OnceCell<Vec<(String, String)>>,
    modules: OnceCell<Modules>,
}

pub fn collect(
    host: &dyn Host,
    commands: &dyn Commands,
    req: &Request,
) -> Result<Response<Item>, String> {
    collector::walk::collect(host, req, |_| Hardware {
        commands,
        pci: OnceCell::new(),
        usb: OnceCell::new(),
        disks: OnceCell::new(),
        modules: OnceCell::new(),
    })
}

impl Sources for Hardware<'_> {
    type Item = Item;
    const GROUPS: usize = 6;

    fn names(&self, page: &Page<Item>, group: usize) -> (BTreeSet<String>, Vec<Item>) {
        let mut r = Reader::new(page);
        let names: Vec<String> = match group {
            SYSTEM => system::PARTS.map(|(n, _)| n.to_string()).to_vec(),
            PCI => r.names("/sys/bus/pci/devices", MAX_DEVICES),
            USB => {
                // 1-0:1.0 is an interface of a device, usb1 a hub of the host.
                let names = r.names("/sys/bus/usb/devices", MAX_BLOCK);
                names.into_iter().filter(|n| !n.contains(':')).collect()
            }
            ARRAYS => {
                let all = self.disks.get_or_init(|| disks::list(&mut r, MAX_BLOCK));
                arrays::list(&mut r, all)
            }
            DISKS => {
                let all = self.disks.get_or_init(|| disks::list(&mut r, MAX_BLOCK));
                let whole = all.iter().filter(|(_, of)| of.is_empty());
                whole.map(|(n, _)| n.clone()).collect()
            }
            _ => self.modules.get_or_init(|| Modules::read(&mut r)).names(),
        };
        (names.into_iter().collect(), r.finish())
    }

    fn load(&self, page: &Page<Item>, group: usize, name: &str) -> Vec<Item> {
        let mut r = Reader::new(page);
        match group {
            SYSTEM => {
                if let Some((_, read)) = system::PARTS.iter().find(|(n, _)| *n == name) {
                    read(&mut r);
                }
            }
            PCI => {
                let ids = self.pci.get_or_init(|| Ids::read(&mut r, "pci.ids"));
                pci(&mut r, name, ids);
            }
            USB => {
                let ids = self.usb.get_or_init(|| Ids::read(&mut r, "usb.ids"));
                usb(&mut r, name, ids);
            }
            ARRAYS => array(&mut r, name),
            DISKS => {
                let all = self.disks.get().map_or(&[][..], Vec::as_slice);
                disk(&mut r, self.commands, name, all);
            }
            MODULES => {
                if let Some(modules) = self.modules.get() {
                    modules.module(&mut r, name);
                }
            }
            _ => {}
        }
        r.finish()
    }

    fn place(item: &Item) -> (&str, usize) {
        let path = match item {
            Item::Array(a) => a.name.as_str(),
            Item::Disk(d) => d.name.as_str(),
            Item::Module(m) => m.name.as_str(),
            Item::Warning(w) => w.path.as_str(),
            _ => "",
        };
        (path, 0)
    }
}

#[cfg(test)]
#[path = "collect_test.rs"]
mod tests;
