//! collect_autostart: everything on this host that starts by itself, and
//! what sudo allows. Paged; see docs/plugins/COLLECTORS.md.

use crate::entry::{Item, Source};
use crate::systemd::Manager;
use crate::{jobs, startup, sudoers, systemd};
use collector::accounts::Accounts;
use collector::host::Host;
use collector::page::Page;
use collector::walk::{accounts_and_notes, homes, Request, Response, Sources};
use std::collections::BTreeSet;

const CRON: usize = 0;
const SYSTEM: usize = 1;
const USERS: usize = 2;

pub struct Autostart {
    accounts: Accounts,
}

pub fn collect(host: &dyn Host, req: &Request) -> Result<Response<Item>, String> {
    collector::walk::collect(host, req, |host| Autostart {
        accounts: accounts_and_notes(host),
    })
}

type Read = fn(&mut Source);
const SYSTEM_SOURCES: &[(&str, Read)] = &[
    ("desktop", |s| {
        startup::desktop(s, "/etc/xdg/autostart", None)
    }),
    ("init", startup::init),
    ("preload", startup::preload),
    ("shell", startup::shell),
    ("ssh", startup::ssh),
    ("sudo", |s| sudoers::collect(s, "/etc/sudoers")),
    ("systemd", |s| systemd::collect(s, &Manager::System)),
    ("systemd-user", |s| systemd::collect(s, &Manager::EveryUser)),
];

impl Sources for Autostart {
    type Item = Item;
    const GROUPS: usize = 4;

    fn place(item: &Item) -> (&str, usize) {
        match item {
            Item::Entry(e) => (&e.path, e.line),
            Item::Warning(w) => (&w.path, w.line),
            Item::Count(_) => ("", 0),
        }
    }

    fn names(&self, page: &Page<Item>, group: usize) -> (BTreeSet<String>, Vec<Item>) {
        let mut src = Source::new(page);
        let names = match group {
            CRON => jobs::cron_files(&mut src),
            SYSTEM => SYSTEM_SOURCES.iter().map(|(n, _)| n.to_string()).collect(),
            USERS => {
                let notes = self.accounts.notes.iter().cloned();
                src.items.extend(notes.map(Item::from));
                homes(&self.accounts)
                    .into_values()
                    .map(|a| a.user.clone())
                    .collect()
            }
            _ => jobs::at_files(&mut src),
        };
        (names, src.items)
    }

    fn load(&self, page: &Page<Item>, group: usize, name: &str) -> Vec<Item> {
        let mut src = Source::new(page);
        match group {
            CRON => jobs::cron(&mut src, name),
            SYSTEM => {
                if let Some((_, read)) = SYSTEM_SOURCES.iter().find(|(n, _)| *n == name) {
                    read(&mut src);
                }
            }
            USERS => {
                if let Some(a) = self.accounts.by_name.get(name) {
                    startup::home(&mut src, a);
                    systemd::collect(&mut src, &Manager::User(a));
                }
            }
            _ => jobs::at(&mut src, name, &self.accounts),
        }
        src.items
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use collector::fake::FakeHost;
    use collector::host::HostError;

    fn host() -> FakeHost {
        let crontab: String = (0..30)
            .map(|i| format!("{i} * * * * root /bin/job{i}\n"))
            .collect();
        FakeHost::new(|_| true)
            .file("/etc/passwd", "root:x:0:0::/root:/bin/sh\nbin:x:1:1::/:/sbin/nologin\ndaemon:x:2:2::/:/sbin/nologin\nann:x:7:7::/home/ann:/bin/sh\nbad\n")
            .file("/etc/crontab", &crontab)
            .file("/etc/cron.d/b", "* * * * * root /bin/b\n")
            .error("/var/spool/cron", HostError::PermissionDenied)
            .file("/etc/sudoers", "ann ALL=(ALL) ALL\n")
            .file("/home/ann/.bashrc", "a\n")
            .file("/home/ann/.config/systemd/user/y.service", "[Service]\nExecStart=/y\n")
            .file("/root/.bashrc", "a\n")
            .file("/etc/systemd/system/x.service", "[Service]\nExecStart=/x\n")
    }

    fn all(host: &FakeHost, max_items: usize) -> Vec<String> {
        let mut out = Vec::new();
        let mut cursor = String::new();
        for _ in 0..1000 {
            let req = Request {
                cursor,
                max_items,
                max_bytes: 0,
            };
            let got = collect(host, &req).unwrap();
            assert!(got.items.len() <= max_items);
            out.extend(got.items.iter().map(|i| serde_json::to_string(i).unwrap()));
            if got.done {
                return out;
            }
            cursor = got.next_cursor;
        }
        panic!("not done");
    }

    #[test]
    fn pages_add_up_whatever_their_size() {
        let want = all(&host(), 1000);
        assert_eq!(
            want.iter()
                .filter(|i| i.contains(r#""item":"entry""#))
                .count(),
            36,
            "{want:#?}"
        );
        for code in ["permission_denied", "passwd_malformed_lines"] {
            assert_eq!(
                want.iter().filter(|i| i.contains(code)).count(),
                1,
                "{code}"
            );
        }
        for size in [1, 2, 7] {
            assert_eq!(all(&host(), size), want, "pages of {size}");
        }
    }

    #[test]
    fn a_change_between_pages_is_said() {
        let page = |host: &FakeHost, cursor: &str| {
            let req = Request {
                cursor: cursor.to_string(),
                max_items: 10,
                max_bytes: 0,
            };
            collect(host, &req).unwrap()
        };
        let first = page(&host(), "");
        let second = page(
            &host().file("/etc/crontab", "* * * * * root /new\n"),
            &first.next_cursor,
        );
        let text = serde_json::to_string(&second.items).unwrap();
        assert!(
            text.contains("file_changed") && text.contains("sudoers"),
            "{text}"
        );
        let gone = page(&FakeHost::new(|_| true), &first.next_cursor);
        assert!(gone.done);
        assert!(collect(
            &host(),
            &Request {
                cursor: "x".into(),
                ..Default::default()
            }
        )
        .is_err());
    }
}
