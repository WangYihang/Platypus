//! collect_package_audit, paged; see docs/plugins/COLLECTORS.md.

use crate::item::{File, Item, Source};
use crate::{apt, keys, pacman, rpm, state};
use collector::page::Page;
use collector::walk::Sources;
use std::collections::BTreeSet;

pub struct Packages;

const REPOSITORIES: usize = 0;
const KEYS: usize = 1;

const MAX_FILES: usize = 500;
/// Of one file.
const MAX_REPOSITORIES: usize = 500;

const REPOSITORY_FILES: &[&str] = &[
    "/etc/apt/sources.list",
    pacman::CONFIG,
    "/etc/apk/repositories",
];
const REPOSITORY_DIRS: &[(&str, &[&str])] = &[
    ("/etc/apt/sources.list.d", &[".list", ".sources"]),
    ("/etc/yum.repos.d", &[".repo"]),
    ("/etc/zypp/repos.d", &[".repo"]),
    ("/etc/apk/repositories.d", &[".list"]),
];
/// Who can write to one of these can add a repository or a key.
const DIRS: &[&str] = &[
    "/etc/apt",
    "/etc/apt/sources.list.d",
    keys::APT_KEYRINGS,
    "/etc/apt/keyrings",
    "/etc/yum.repos.d",
    "/etc/zypp/repos.d",
    "/etc/pacman.d",
    "/etc/apk",
    "/etc/apk/keys",
];

impl Sources for Packages {
    type Item = Item;
    const GROUPS: usize = 3;

    fn place(item: &Item) -> (&str, usize) {
        match item {
            Item::Repository(r) => (&r.path, r.line),
            Item::Key(k) => (&k.path, 0),
            Item::File(f) => (&f.path, 0),
            Item::Automatic(a) => (&a.path, 0),
            Item::Lists(_) | Item::Restart(_) | Item::Count(_) => ("", 0),
            Item::Warning(w) => (&w.path, w.line),
        }
    }

    fn names(&self, page: &Page<Item>, group: usize) -> (BTreeSet<String>, Vec<Item>) {
        let mut src = Source::new(page);
        let names = match group {
            REPOSITORIES => {
                let files = repository_files(&mut src);
                directories(&mut src);
                files
            }
            KEYS => key_files(&mut src, page),
            _ => ["automatic", "lists", "restart"].map(String::from).into(),
        };
        (names, src.items)
    }

    fn load(&self, page: &Page<Item>, group: usize, name: &str) -> Vec<Item> {
        let mut src = Source::new(page);
        match (group, name) {
            (REPOSITORIES, _) => repositories(&mut src, name),
            (KEYS, _) => keys::load(&mut src, name),
            (_, "automatic") => state::automatic(&mut src),
            (_, "lists") => state::lists(&mut src),
            _ => state::restart(&mut src, page),
        }
        src.items
    }
}

fn repository_files(src: &mut Source) -> BTreeSet<String> {
    let mut out: BTreeSet<String> = REPOSITORY_FILES.iter().map(|f| f.to_string()).collect();
    for (dir, ends) in REPOSITORY_DIRS {
        for entry in src.list(dir, MAX_FILES) {
            if ends.iter().any(|end| entry.name.ends_with(end)) {
                out.insert(format!("{dir}/{}", entry.name));
            }
        }
    }
    out
}

fn directories(src: &mut Source) {
    for dir in DIRS {
        let st = src.stat(dir);
        if let Some(st) = src.ok(dir, st) {
            src.push(File::new(dir, &st));
        }
    }
    let overrides = "/etc/dnf/repos.override.d";
    if !src.list(overrides, 1).is_empty() {
        let msg = "not read: it changes settings of the repositories below";
        src.warn("not_read", overrides, 0, msg);
    }
}

/// key_files adds those that a repository names.
fn key_files(src: &mut Source, page: &Page<Item>) -> BTreeSet<String> {
    let mut out = keys::files(src);
    // What is wrong with these files is said where they are listed.
    let mut quiet = Source::new(page);
    for path in repository_files(&mut quiet) {
        if path.starts_with("/etc/apt/") {
            repositories(&mut quiet, &path);
        }
    }
    let named = quiet.items.iter().filter_map(|item| match item {
        Item::Repository(r) => Some(r.keys.iter().filter(|k| **k != r.path)),
        _ => None,
    });
    let files = named.flatten().filter(|k| k.starts_with('/'));
    out.extend(files.take(MAX_FILES).cloned());
    out
}

fn repositories(src: &mut Source, path: &str) {
    let Some(st) = src.file(path) else {
        return;
    };
    src.push(File::new(path, &st));
    let Some(text) = src.text(path, &st) else {
        return;
    };
    let mut found = Vec::new();
    if path.starts_with("/etc/apt/") {
        let parsed = match path.ends_with(".sources") {
            true => apt::parse_sources(path, &text),
            false => apt::parse_list(path, &text),
        };
        for (repo, key) in parsed {
            found.push(repo);
            if let Some(key) = key {
                keys::openpgp(src, path, key.as_bytes());
            }
        }
    } else if path == pacman::CONFIG {
        found = pacman::parse(&text, |file| {
            let st = src.file(file);
            let text = st.and_then(|st| src.text(file, &st));
            text.unwrap_or_default()
        });
    } else if path.starts_with("/etc/apk/") {
        found = pacman::parse_apk(path, &text);
    } else {
        let defaults = rpm::Defaults::read(src, path);
        found = rpm::parse(path, &text, &defaults);
    }
    if found.len() > MAX_REPOSITORIES {
        src.count("repositories_not_listed", found.len() - MAX_REPOSITORIES);
        found.truncate(MAX_REPOSITORIES);
    }
    found.into_iter().for_each(|r| src.push(r));
}

#[cfg(test)]
#[path = "collect_test.rs"]
mod tests;
