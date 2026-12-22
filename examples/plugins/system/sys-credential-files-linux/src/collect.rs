//! collect_credential_files: the files of places.rs that are on this host.
//! Paged; see docs/plugins/COLLECTORS.md.

use crate::access::{check, Dirs, Ids, Owner, PROTECTED_BY_DIRECTORY_ONLY};
use crate::file::{File, Item, Source};
use crate::places::{Holds, Place, APP_ROOTS, ENV_FILES, HOME, SYSTEM};
use collector::accounts::{Account, Accounts};
use collector::glob;
use collector::host::{DirEntry, Host, HostError, Stat};
use collector::page::Page;
use collector::walk::{accounts_and_notes, homes, Request, Response, Sources};
use std::collections::BTreeSet;

const MAX_DIR_ENTRIES: usize = 1000;
/// Not looked at: they are open to everyone on any system that works.
const OPEN_DIRS: &[&str] = &["/etc", "/var", "/var/lib"];

const THE_SYSTEM: usize = 0;

pub struct Credentials {
    accounts: Accounts,
    ids: Ids,
}

pub fn collect(host: &dyn Host, req: &Request) -> Result<Response<Item>, String> {
    collector::walk::collect(host, req, |host| {
        let accounts = accounts_and_notes(host);
        let ids = Ids::new(&accounts);
        Credentials { accounts, ids }
    })
}

impl Sources for Credentials {
    type Item = Item;
    const GROUPS: usize = 2;

    fn place(item: &Item) -> (&str, usize) {
        match item {
            Item::File(f) => (&f.path, 0),
            Item::Warning(w) => (&w.path, w.line),
            Item::Count(_) => ("", 0),
        }
    }

    fn names(&self, _: &Page<Item>, group: usize) -> (BTreeSet<String>, Vec<Item>) {
        if group == THE_SYSTEM {
            return (BTreeSet::from(["system".to_string()]), Vec::new());
        }
        let users = homes(&self.accounts).into_values();
        let notes = self.accounts.notes.iter().cloned();
        (
            users.map(|a| a.user.clone()).collect(),
            notes.map(Item::from).collect(),
        )
    }

    fn load(&self, page: &Page<Item>, group: usize, name: &str) -> Vec<Item> {
        let mut src = Source::new(page);
        let mut search = Search {
            src: &mut src,
            ids: &self.ids,
            user: "",
            owner: Owner::default(),
            denied: BTreeSet::new(),
            empty: 0,
        };
        if group == THE_SYSTEM {
            search.system();
        } else if let Some(a) = self.accounts.by_name.get(name) {
            search.home(a);
        }
        let empty = search.empty;
        if empty > 0 {
            src.count("empty_files", empty);
        }
        src.items
    }
}

struct Search<'a, 'p> {
    src: &'a mut Source<'p>,
    ids: &'a Ids,
    user: &'a str,
    owner: Owner,
    /// Directories already said to be closed to the agent.
    denied: BTreeSet<String>,
    empty: usize,
}

const ENV_FILE: Place = Place {
    kind: "env_file",
    holds: Holds::Maybe,
    paths: &[],
};

impl<'a> Search<'a, '_> {
    fn system(&mut self) {
        for place in SYSTEM {
            for path in place.paths {
                let rest = path.trim_start_matches('/');
                self.below("", &Dirs::default(), rest, place);
            }
        }
        for root in APP_ROOTS {
            if let Some(st) = self.stat(root) {
                self.env_files(root, &Dirs::default().with(root, &st));
            }
        }
    }

    fn home(&mut self, a: &'a Account) {
        let home = a.home.trim_end_matches('/');
        // Services that need none have / as their home.
        if home.is_empty() {
            return;
        }
        let mut dirs = Dirs::default();
        self.user = &a.user;
        self.owner = Owner {
            uid: a.uid,
            gid: a.gid,
        };
        // Homes elsewhere are not in the scope themselves.
        match self.src.stat(home) {
            Ok(st) => {
                if let Some(parent) = home.strip_prefix("/home/").and(self.stat("/home")) {
                    dirs = dirs.with("/home", &parent);
                }
                dirs = dirs.with(home, &st);
                self.owner.uid = a.uid.or(st.uid);
                self.owner.gid = a.gid.or(st.gid);
            }
            Err(HostError::OutOfScope) => dirs.unknown = true,
            Err(HostError::NotFound) => return,
            Err(e) => {
                self.src.ok::<()>(home, Err(e));
                return;
            }
        }
        for place in HOME {
            for path in place.paths {
                self.below(home, &dirs, path, place);
            }
        }
        if !dirs.unknown && !APP_ROOTS.contains(&home) {
            // The user an application runs as may own its settings.
            self.owner = Owner::default();
            self.env_files(home, &dirs);
        }
    }

    /// env_files looks in a directory and in those directly in it.
    fn env_files(&mut self, root: &str, dirs: &Dirs) {
        let mut found = vec![(root.to_string(), dirs.clone())];
        for e in self.list(root).into_iter().filter(|e| e.stat.is_dir) {
            let dir = format!("{root}/{}", e.name);
            found.push((dir.clone(), dirs.with(&dir, &e.stat)));
        }
        for (dir, dirs) in found {
            for name in ENV_FILES {
                self.below(&dir, &dirs, name, &ENV_FILE);
            }
        }
    }

    /// below adds what rest, a path with `*` in it, stands for in dir.
    fn below(&mut self, dir: &str, dirs: &Dirs, rest: &str, place: &Place) {
        let (name, rest) = match rest.split_once('/') {
            Some((name, rest)) => (name, Some(rest)),
            None => (rest, None),
        };
        if name.contains('*') {
            for e in self.list(dir) {
                let path = format!("{dir}/{}", e.name);
                match rest {
                    _ if !glob::matches(name, &e.name) => {}
                    None => self.file(&path, dirs, place),
                    Some(rest) if e.stat.is_dir => {
                        self.below(&path, &dirs.with(&path, &e.stat), rest, place);
                    }
                    Some(_) => {}
                }
            }
            return;
        }
        let path = format!("{dir}/{name}");
        match rest {
            None => self.file(&path, dirs, place),
            Some(rest) if OPEN_DIRS.contains(&path.as_str()) => {
                self.below(&path, dirs, rest, place);
            }
            Some(rest) => {
                if let Some(st) = self.stat(&path).filter(|st| st.is_dir) {
                    self.below(&path, &dirs.with(&path, &st), rest, place);
                }
            }
        }
    }

    fn file(&mut self, path: &str, dirs: &Dirs, place: &Place) {
        let Some(st) = self.stat(path).filter(|st| !st.is_dir) else {
            return;
        };
        if st.size == 0 {
            self.empty += 1;
            return;
        }
        let certain = place.holds == Holds::Always;
        let (mut flags, closed_by) = check(&st, dirs, self.owner, self.ids);
        flags.retain(|f| certain || *f != PROTECTED_BY_DIRECTORY_ONLY);
        self.src.push(File {
            kind: place.kind,
            user: self.user.to_string(),
            path: path.to_string(),
            certain,
            owner: self.ids.name(st.uid),
            uid: st.uid,
            gid: st.gid,
            mode: st.mode,
            size: st.size,
            mtime_unix: st.mtime_unix,
            closed_by,
            // The file a link leads to is in another directory.
            dirs_unknown: dirs.unknown || self.src.is_link(path),
            flags,
        });
    }

    /// stat says once per directory that the agent may not look into it.
    fn stat(&mut self, path: &str) -> Option<Stat> {
        let st = self.src.stat(path);
        self.known(path.rsplit_once('/').map_or("", |(dir, _)| dir), path, st)
    }

    fn list(&mut self, dir: &str) -> Vec<DirEntry> {
        let listed = self.src.list_or_error(dir, MAX_DIR_ENTRIES);
        let entries = self.known(dir, dir, listed).unwrap_or_default();
        // As in a shell, `*` is not a hidden name.
        let shown = |e: &DirEntry| !e.name.starts_with('.');
        entries.into_iter().filter(shown).collect()
    }

    fn known<T>(&mut self, dir: &str, path: &str, got: Result<T, HostError>) -> Option<T> {
        if matches!(got, Err(HostError::PermissionDenied)) {
            if self.denied.insert(dir.to_string()) {
                let msg = "permission denied: what is in it is not known";
                self.src.warn("permission_denied", dir, 0, msg);
            }
            return None;
        }
        self.src.ok(path, got)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::access::*;
    use collector::fake::{allowed, FakeHost};

    fn in_scope(path: &str) -> bool {
        allowed(include_str!("../plugin.yaml"), path)
    }

    const PASSWD: &str = "root:x:0:0::/root:/bin/sh\nann:x:7:7::/home/ann:/bin/sh\n\
        pg:x:8:8::/var/lib/pg:/bin/sh\nwww-data:x:33:33::/var/www:/sbin/nologin\nnet:x:9:9::/:/sbin/nologin\n";

    fn host() -> FakeHost {
        FakeHost::new(in_scope).file("/etc/passwd", PASSWD)
    }

    fn set(mode: u32, id: u32) -> impl Fn(&mut Stat) {
        move |st| (st.mode, st.uid, st.gid) = (mode, Some(id), Some(id))
    }

    fn all(host: &FakeHost, max_items: usize) -> Vec<Item> {
        let mut out = Vec::new();
        let mut cursor = String::new();
        for _ in 0..1000 {
            let req = Request {
                cursor,
                max_items,
                max_bytes: 0,
            };
            let got = collect(host, &req).unwrap();
            out.extend(got.items);
            if got.done {
                let opened = host.opened.borrow();
                assert_eq!(opened.iter().collect::<Vec<_>>(), ["/etc/passwd"]);
                return out;
            }
            cursor = got.next_cursor;
        }
        panic!("not done");
    }

    fn files(items: Vec<Item>) -> Vec<File> {
        let files = items.into_iter().filter_map(|i| match i {
            Item::File(f) => Some(*f),
            _ => None,
        });
        files.collect()
    }

    /// The manifest has every place and every directory on the way to one.
    #[test]
    fn every_place_is_in_scope() {
        let mut want = BTreeSet::new();
        for place in SYSTEM {
            want.extend(place.paths.iter().map(|p| p.replace('*', "x")));
        }
        for home in ["/root", "/home/ann", "/var/lib/pg", "/var/www"] {
            for place in HOME {
                let paths = place.paths.iter();
                want.extend(paths.map(|p| format!("{home}/{}", p.replace('*', "x"))));
            }
        }
        for root in ["/root", "/home/ann", "/srv", "/opt", "/var/www"] {
            for name in ENV_FILES {
                want.insert(format!("{root}/{name}"));
                want.insert(format!("{root}/app/{name}"));
            }
        }
        let host = want.iter().fold(host(), |h, p| h.file(p, "secret"));
        let items = all(&host, 100);
        assert!(
            !items.iter().any(|i| matches!(i, Item::Warning(_))),
            "{items:?}"
        );
        let got = files(items);
        assert_eq!(got.len(), want.len());
        assert_eq!(
            got.into_iter().map(|f| f.path).collect::<BTreeSet<_>>(),
            want
        );
        for other in [
            "/home/ann/notes/x",
            "/home/ann/.aws/config",
            "/home/ann/.ssh/id_rsa",
            "/etc/shadow",
            "/etc/ssl/private/a/b",
            "/srv/app/secret",
        ] {
            assert!(!in_scope(other), "{other}");
        }
    }

    #[test]
    fn modes_owners_and_directories() {
        let host = host()
            .file("/home/ann/.kube/config", "x")
            .stat_as("/home/ann/.kube/config", set(0o644, 7))
            .file("/home/ann/.aws/credentials", "x")
            .stat_as("/home/ann/.aws/credentials", set(0o644, 7))
            .stat_as("/home/ann/.aws", |st| {
                (st.is_dir, st.mode) = (true, 0o700);
            })
            .file("/home/ann/.npmrc", "")
            .file("/home/ann/app/.env", "x")
            .stat_as("/home/ann/app/.env", set(0o600, 33))
            .file("/var/lib/pg/.pgpass", "x")
            .stat_as("/var/lib/pg/.pgpass", set(0o644, 8))
            .file("/home/ldap/.netrc", "x")
            .stat_as("/home/ldap/.netrc", set(0o600, 5000))
            .stat_as("/home/ldap", |st| {
                (st.is_dir, st.mode) = (true, 0o700);
                (st.uid, st.gid) = (Some(5000), Some(5000));
            });
        let items = all(&host, 1);
        let raw = format!("{items:?}");
        assert!(raw.contains("empty_files"), "{raw}");
        let got = files(items);
        let rows: Vec<_> = got
            .iter()
            .map(|f| {
                (
                    f.path.as_str(),
                    f.owner.as_str(),
                    &f.flags[..],
                    f.closed_by.as_str(),
                    f.dirs_unknown,
                )
            })
            .collect();
        assert_eq!(
            rows,
            [
                (
                    "/home/ann/.aws/credentials",
                    "ann",
                    &[PROTECTED_BY_DIRECTORY_ONLY][..],
                    "/home/ann/.aws",
                    false
                ),
                (
                    "/home/ann/.kube/config",
                    "ann",
                    &[READABLE_BY_EVERYONE],
                    "",
                    false
                ),
                ("/home/ann/app/.env", "www-data", &[], "", false),
                ("/home/ldap/.netrc", "", &[], "/home/ldap", false),
                (
                    "/var/lib/pg/.pgpass",
                    "pg",
                    &[READABLE_BY_EVERYONE],
                    "",
                    true
                ),
            ]
        );
    }

    #[test]
    fn what_the_agent_may_not_see_is_said_once() {
        let denied = HostError::PermissionDenied;
        let mut host = host()
            .file("/home/ann/x", "x")
            .link("/root/.kube", "/mnt/kube")
            .file("/root/.boto", "x");
        for path in HOME.iter().flat_map(|p| p.paths) {
            let first = path.split('/').next().unwrap_or(path);
            host = host.error(&format!("/home/ann/{first}"), denied.clone());
        }
        let got: Vec<_> = all(&host, 100)
            .into_iter()
            .filter_map(|i| match i {
                Item::Warning(w) => Some((w.code, w.path)),
                _ => None,
            })
            .collect();
        assert_eq!(
            got,
            [
                ("permission_denied", "/home/ann".to_string()),
                ("out_of_scope", "/root/.kube".to_string()),
            ]
        );
    }
}
