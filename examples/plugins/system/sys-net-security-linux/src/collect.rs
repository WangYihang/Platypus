//! collect_network_security, paged; see docs/plugins/COLLECTORS.md.

use crate::item::{Item, Source};
use crate::{certificates, listeners, resolver};
use collector::page::Page;
use collector::walk::Sources;
use std::collections::BTreeSet;

pub struct Network;

const LISTENERS: usize = 0;
const RESOLVER: usize = 1;

impl Sources for Network {
    type Item = Item;
    const GROUPS: usize = 3;

    fn place(item: &Item) -> (&str, usize) {
        match item {
            Item::Listener(_) | Item::Count(_) => ("", 0),
            Item::Resolver(r) => (r.path, r.line),
            Item::ResolverFile(f) => (&f.path, 0),
            Item::Setting(s) => (&s.path, s.line),
            Item::Certificate(c) => (&c.path, 0),
            Item::Warning(w) => (&w.path, w.line),
        }
    }

    fn names(&self, page: &Page<Item>, group: usize) -> (BTreeSet<String>, Vec<Item>) {
        let names = match group {
            LISTENERS => BTreeSet::from(["listeners".to_string()]),
            RESOLVER => BTreeSet::from(["resolver".to_string()]),
            _ => certificates::directories(page),
        };
        (names, Vec::new())
    }

    fn load(&self, page: &Page<Item>, group: usize, name: &str) -> Vec<Item> {
        let mut src = Source::new(page);
        match group {
            LISTENERS => listeners::load(&mut src, page),
            RESOLVER => resolver::load(&mut src),
            _ => certificates::load(&mut src, name),
        }
        src.items
    }
}

#[cfg(test)]
pub mod tests {
    use super::*;
    use collector::fake::{allowed, FakeHost};
    use collector::walk::{collect, Request};

    pub fn in_scope(path: &str) -> bool {
        allowed(include_str!("../plugin.yaml"), path)
    }

    /// all has the items of every page, with small pages.
    pub fn all(host: &FakeHost) -> Vec<Item> {
        let mut out = Vec::new();
        let mut req = Request {
            max_items: 2,
            ..Default::default()
        };
        loop {
            let page = collect(host, &req, |_| Network).unwrap();
            out.extend(page.items);
            if page.done {
                return out;
            }
            req.cursor = page.next_cursor;
        }
    }

    #[test]
    fn an_empty_host_has_nothing_to_say() {
        assert_eq!(all(&FakeHost::new(in_scope)), []);
    }

    #[test]
    fn keys_are_out_of_scope() {
        for path in [
            "/etc/ssl/private/a.pem",
            "/etc/kubernetes/pki/ca.key",
            "/etc/letsencrypt/archive/a/privkey1.pem",
            "/proc/1/environ",
            "/proc/1/cmdline",
            "/etc/shadow",
            "/etc/nginx/nginx.conf",
        ] {
            assert!(!in_scope(path), "{path}");
        }
    }
}
