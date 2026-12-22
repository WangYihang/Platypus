//! collect_autostart: everything on this host that starts by itself, and
//! what sudo allows. Paged; see docs/plugins/COLLECTORS.md.
//!
//! The groups below are read in order, each a list of sources by name: a
//! file, a part of the system or an account. A source gives its items in
//! one go; the cursor names the source and the next item in it.

use crate::entry::{too_large, Item};
use crate::source::Source;
use crate::systemd::Manager;
use crate::{jobs, startup, sudoers, systemd};
use collector::accounts::{read_accounts, Account, Accounts};
use collector::host::Host;
use collector::page::{Full, Page};
use collector::text::Warning;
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
pub struct Response {
    pub items: Vec<Item>,
    /// Pass it back as cursor, until done.
    pub next_cursor: String,
    pub done: bool,
    /// An item was replaced by a warning because it does not fit a page.
    pub truncated: bool,
    /// The agent is too old to tell who owns a file.
    pub owner_missing: bool,
}

#[derive(Clone, Copy)]
enum Group {
    Cron,
    System,
    Users,
    At,
}
const GROUPS: [Group; 4] = [Group::Cron, Group::System, Group::Users, Group::At];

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

pub fn collect(host: &dyn Host, req: &Request) -> Result<Response, String> {
    let mut at = Cursor::default();
    if !req.cursor.is_empty() {
        at = serde_json::from_str(&req.cursor).map_err(|e| format!("bad cursor: {e}"))?;
    }
    let mut page = Page::new(host, req.max_items, req.max_bytes, too_large);
    let next = fill(&mut page, at);
    let next_cursor = next.as_ref().and_then(|c| serde_json::to_string(c).ok());
    Ok(Response {
        owner_missing: page.owner_missing(),
        truncated: page.truncated,
        items: page.items,
        done: next.is_none(),
        next_cursor: next_cursor.unwrap_or_default(),
    })
}

/// fill adds items from `at` on and returns where the next page starts.
fn fill(page: &mut Page<Item>, at: Cursor) -> Option<Cursor> {
    let accounts = read_accounts_and_notes(page.host);
    let mut worked = false;
    for (n, group) in GROUPS.iter().enumerate().skip(at.group) {
        let start = if n == at.group {
            at.clone()
        } else {
            Cursor::default()
        };
        let (names, notes) = sources(page, *group, &accounts);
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
                false => load(page, *group, &name, &accounts),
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
fn push_from(page: &mut Page<Item>, items: &[Item], from: Cursor) -> Result<(), Cursor> {
    if from.item > 0 && from.stamp != stamp(items, from.item) {
        let msg = "changed while it was read: entries may be missing or old";
        let note = Item::Warning(Warning::new("file_changed", &from.source, 0, msg));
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
fn stamp(items: &[Item], count: usize) -> u64 {
    let mut hash = 0xcbf2_9ce4_8422_2325_u64;
    for item in items.iter().take(count) {
        for b in serde_json::to_vec(item).unwrap_or_default() {
            hash = (hash ^ u64::from(b)).wrapping_mul(0x100_0000_01b3);
        }
    }
    hash
}

fn read_accounts_and_notes(host: &dyn Host) -> Accounts {
    let mut errors = Vec::new();
    let mut accounts = read_accounts(host, &mut errors);
    for e in errors {
        let note = Warning::new("accounts", "/etc/passwd", 0, &e);
        accounts.notes.push(note);
    }
    accounts
}

type Read = fn(&mut Source);
const SYSTEM_SOURCES: &[(&str, Read)] = &[
    ("desktop", |s| {
        startup::desktop(s, "/etc/xdg/autostart", None)
    }),
    ("init", startup::init),
    ("shell", startup::shell),
    ("ssh", startup::ssh),
    ("sudo", |s| sudoers::collect(s, "/etc/sudoers")),
    ("systemd", |s| systemd::collect(s, &Manager::System)),
    ("systemd-user", |s| systemd::collect(s, &Manager::EveryUser)),
];

/// sources returns the names of a group's sources, and what to say about
/// the group itself.
fn sources(page: &Page<Item>, group: Group, accounts: &Accounts) -> (BTreeSet<String>, Vec<Item>) {
    let mut src = Source::new(page);
    let names = match group {
        Group::Cron => jobs::cron_files(&mut src),
        Group::System => SYSTEM_SOURCES.iter().map(|(n, _)| n.to_string()).collect(),
        Group::Users => {
            let notes = accounts.notes.iter().cloned();
            src.items.extend(notes.map(Item::Warning));
            homes(accounts)
                .into_values()
                .map(|a| a.user.clone())
                .collect()
        }
        Group::At => jobs::at_files(&mut src),
    };
    (names, src.items)
}

/// homes gives each home to one account: many system accounts share "/"
/// or "/bin". One that can log in goes first.
fn homes(accounts: &Accounts) -> BTreeMap<&str, &Account> {
    let mut out: BTreeMap<&str, &Account> = BTreeMap::new();
    for a in accounts.by_name.values() {
        let known = out.entry(a.home.trim_end_matches('/')).or_insert(a);
        if a.login_shell() && !known.login_shell() {
            *known = a;
        }
    }
    out
}

fn load(page: &Page<Item>, group: Group, name: &str, accounts: &Accounts) -> Vec<Item> {
    let mut src = Source::new(page);
    match group {
        Group::Cron => jobs::cron(&mut src, name),
        Group::At => jobs::at(&mut src, name, accounts),
        Group::System => {
            if let Some((_, read)) = SYSTEM_SOURCES.iter().find(|(n, _)| *n == name) {
                read(&mut src);
            }
        }
        Group::Users => {
            if let Some(a) = accounts.by_name.get(name) {
                startup::home(&mut src, a);
                systemd::collect(&mut src, &Manager::User(a));
            }
        }
    }
    src.items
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
