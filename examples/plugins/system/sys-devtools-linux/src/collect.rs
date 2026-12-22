//! collect_devtools: one page of tools, those of the system first. See
//! docs/plugins/COLLECTORS.md.

use crate::item::{Item, Source};
use crate::managers;
use crate::packages::{packages, Rpm};
use crate::system;
use collector::accounts::Accounts;
use collector::host::Host;
use collector::page::Page;
use collector::walk::{accounts_and_notes, homes, Request, Response, Sources};
use std::collections::BTreeSet;

const THE_SYSTEM: usize = 0;

struct Tools<'a> {
    accounts: Accounts,
    rpm: Rpm<'a>,
}

pub fn collect(host: &dyn Host, rpm: Rpm, req: &Request) -> Result<Response<Item>, String> {
    collector::walk::collect(host, req, |host| Tools {
        accounts: accounts_and_notes(host),
        rpm,
    })
}

impl Sources for Tools<'_> {
    type Item = Item;
    const GROUPS: usize = 2;

    fn place(item: &Item) -> (&str, usize) {
        match item {
            Item::Tool(t) => (&t.path, 0),
            Item::Warning(w) => (&w.path, w.line),
            Item::Count(_) => ("", 0),
        }
    }

    fn names(&self, _: &Page<Item>, group: usize) -> (BTreeSet<String>, Vec<Item>) {
        if group == THE_SYSTEM {
            return (BTreeSet::from(["system".to_string()]), Vec::new());
        }
        // Services that need none have / as their home.
        let users = homes(&self.accounts).into_iter();
        let users = users.filter(|(home, _)| !home.is_empty());
        let notes = self.accounts.notes.iter().cloned();
        (
            users.map(|(_, a)| a.user.clone()).collect(),
            notes.map(Item::from).collect(),
        )
    }

    fn load(&self, page: &Page<Item>, group: usize, name: &str) -> Vec<Item> {
        let mut src = Source::new(page);
        if group == THE_SYSTEM {
            let packages = packages(page.host, &mut src, self.rpm);
            for tool in system::tools(&mut src, &packages) {
                src.push(tool);
            }
            managers::shared(page.host, &mut src);
        } else if let Some(a) = self.accounts.by_name.get(name) {
            managers::home(page.host, &mut src, a.home.trim_end_matches('/'), &a.user);
        }
        src.items
    }
}

#[cfg(test)]
mod tests;
