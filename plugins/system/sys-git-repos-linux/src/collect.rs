//! collect_git_repos: the repositories below the roots. Paged; see
//! docs/plugins/COLLECTORS.md.

use crate::item::{Item, Source};
use crate::repo;
use collector::accounts::Accounts;
use collector::host::{Host, HostError};
use collector::page::Page;
use collector::tree::{remote_mounts, walk, Dir, Limits};
use collector::walk::{accounts_and_notes, homes, Request, Response, Sources};
use std::collections::{BTreeMap, BTreeSet};

const ROOTS: &[&str] = &["/srv", "/opt", "/var/www"];
/// Where the plugin may read, so where a home is searched.
const SCOPE: &[&str] = &["/home", "/root", "/srv", "/opt", "/var/www"];
/// The root itself is the first of six levels.
const LIMITS: Limits = Limits {
    depth: 5,
    dirs: 3000,
};
const MAX_CHILDREN: usize = 2000;
const SKIPPED: &[&str] = &[
    "node_modules",
    "vendor",
    "venv",
    "target",
    "__pycache__",
    "site-packages",
];
const HIDDEN: &[&str] = &[".config", ".dotfiles"];

struct Repos {
    accounts: Accounts,
    /// Whose home a root is, empty for the others.
    roots: BTreeMap<String, String>,
    remote: Result<BTreeSet<String>, HostError>,
}

pub fn collect(host: &dyn Host, req: &Request) -> Result<Response<Item>, String> {
    collector::walk::collect(host, req, |host| {
        let accounts = accounts_and_notes(host);
        let known = homes(&accounts).into_iter();
        let homes = known.filter(|(home, _)| SCOPE.iter().any(|s| is_in(home, s)));
        let mut roots: BTreeMap<_, _> = ROOTS
            .iter()
            .map(|r| (r.to_string(), String::new()))
            .collect();
        roots.extend(homes.map(|(home, a)| (home.to_string(), a.user.clone())));
        Repos {
            remote: remote_mounts(host),
            accounts,
            roots,
        }
    })
}

fn is_in(path: &str, dir: &str) -> bool {
    let rest = path.strip_prefix(dir);
    rest.is_some_and(|r| (r.is_empty() || r.starts_with('/')) && !r.contains("/.."))
}

impl Repos {
    /// remote: a system whose own root is on the network is searched all the
    /// same, for then everything is.
    fn remote(&self, path: &str) -> bool {
        self.remote.iter().flatten().any(|mount| is_in(path, mount))
    }

    /// enter: a root below another one is searched as itself.
    fn enter(&self, path: &str, name: &str) -> bool {
        let shown = !name.starts_with('.') || HIDDEN.contains(&name);
        shown && !SKIPPED.contains(&name) && !self.remote(path) && !self.roots.contains_key(path)
    }

    /// notes say what is not searched at all.
    fn notes(&self, page: &Page<Item>) -> Vec<Item> {
        let mut src = Source::new(page);
        if let Err(e) = &self.remote {
            let msg = format!(
                "nothing was searched, network mounts not known: {}",
                e.message()
            );
            src.warn("mounts", "/proc/self/mountinfo", 0, &msg);
        }
        for (home, a) in homes(&self.accounts) {
            // Services that need none have / as their home.
            if home.is_empty() || !a.login_shell() || self.roots.contains_key(home) {
                continue;
            }
            let msg = format!("the home of {} was not searched", a.user);
            src.warn("home_not_searched", home, 0, &msg);
        }
        for path in self.remote.iter().flatten() {
            if self.roots.keys().any(|r| is_in(path, r)) {
                src.warn("network", path, 0, "not searched: on the network or FUSE");
            }
        }
        src.items
            .extend(self.accounts.notes.iter().cloned().map(Item::from));
        src.items
    }

    fn found(&self, src: &mut Source, dir: &Dir, user: &str) -> bool {
        let roots: Vec<_> = self.roots.keys().map(String::as_str).collect();
        let Some(mut repo) = repo::at(src, dir, &roots) else {
            // A .git that is not understood ends the search here too.
            return dir.entry(".git").is_none();
        };
        repo.user = user.to_string();
        let owner = self.accounts.by_name.values().find(|a| a.uid == repo.uid);
        repo.owner = owner
            .filter(|_| repo.uid.is_some())
            .map_or_else(String::new, |a| a.user.clone());
        src.push(repo);
        false
    }
}

impl Sources for Repos {
    type Item = Item;
    const GROUPS: usize = 1;

    fn place(item: &Item) -> (&str, usize) {
        match item {
            Item::Repository(r) => (&r.path, 0),
            Item::Warning(w) => (&w.path, w.line),
            Item::Count(_) => ("", 0),
        }
    }

    /// names: a source is a root, for what it is itself, or a directory in
    /// one, for all below it.
    fn names(&self, page: &Page<Item>, _: usize) -> (BTreeSet<String>, Vec<Item>) {
        let notes = self.notes(page);
        let mut names = BTreeSet::new();
        if self.remote.is_err() {
            return (names, notes);
        }
        for root in self.roots.keys().filter(|r| !self.remote(r)) {
            names.insert(root.clone());
            if page.readlink(root).is_ok() {
                continue;
            }
            // What goes wrong here is said by the source of the root.
            let Ok((entries, _)) = page.list(root, MAX_CHILDREN) else {
                continue;
            };
            for e in entries.iter().filter(|e| e.stat.is_dir) {
                let path = format!("{root}/{}", e.name);
                if self.enter(&path, &e.name) {
                    names.insert(path);
                }
            }
        }
        (names, notes)
    }

    fn load(&self, page: &Page<Item>, _: usize, name: &str) -> Vec<Item> {
        let mut src = Source::new(page);
        let open = |st: collector::host::Stat| st.mode & 0o001 != 0;
        if let Some(user) = self.roots.get(name) {
            if src.is_link(name) {
                src.warn("link", name, 0, "not searched: it is a link");
                return src.items;
            }
            let is_open = page.stat(name).is_ok_and(open);
            let itself = Limits { depth: 0, dirs: 1 };
            walk(
                &mut src,
                (name, is_open),
                &itself,
                |_, _| false,
                |src, dir| self.found(src, dir, user),
            );
            return src.items;
        }
        let root = name.rsplit_once('/').map_or("", |(root, _)| root);
        let user = self.roots.get(root).map_or("", String::as_str);
        let is_open = [root, name].iter().all(|p| page.stat(p).is_ok_and(open));
        walk(
            &mut src,
            (name, is_open),
            &LIMITS,
            |path, name| self.enter(path, name),
            |src, dir| self.found(src, dir, user),
        );
        src.items
    }
}

#[cfg(test)]
mod tests;
