//! One repository, from the files in its .git directory.
//!
//! Whoever owns a repository chooses what is in it. So a link is not
//! followed, and what does not look like a reference or a hash is dropped:
//! nobody can have another file shown by linking to it.

use crate::config::Config;
use crate::item::{Repository, Source};
use collector::host::DirEntry;
use collector::tree::Dir;

const MAX_ENTRIES: usize = 1000;
const MAX_REF: u64 = 4096;
/// What was begun, by the file or directory git keeps for it.
const STATES: &[(&str, &str)] = &[
    ("rebase-merge", "rebase"),
    ("rebase-apply", "rebase"),
    ("MERGE_HEAD", "merge"),
    ("CHERRY_PICK_HEAD", "cherry-pick"),
    ("REVERT_HEAD", "revert"),
    ("BISECT_LOG", "bisect"),
];

/// Where the files of a repository are. Those of a worktree are in two places.
struct Place {
    kind: &'static str,
    /// HEAD and what was begun.
    own: String,
    /// The references and the configuration.
    common: String,
    main: String,
}

/// at says whether a directory is a repository, and reads it.
pub fn at(src: &mut Source, dir: &Dir, roots: &[&str]) -> Option<Repository> {
    let path = dir.path;
    let place = match dir.entry(".git") {
        Some(git) if git.stat.is_dir => {
            let git = format!("{path}/.git");
            Place {
                kind: "normal",
                own: git.clone(),
                common: git,
                main: String::new(),
            }
        }
        Some(git) => worktree(src, path, git, roots)?,
        None if is_bare(dir) => Place {
            kind: "bare",
            own: path.to_string(),
            common: path.to_string(),
            main: String::new(),
        },
        None => return None,
    };
    let entries = src.list(&place.own, MAX_ENTRIES);
    let has = |name: &str| entries.iter().any(|e| e.name == name);
    // Without a HEAD git takes it for no repository either.
    let head = reference(src, &place.own, "HEAD")?;
    let st = src.stat(&place.common).ok()?;
    let mut repo = Repository {
        kind: place.kind,
        path: path.to_string(),
        main: place.main,
        uid: st.uid,
        mode: st.mode,
        ..Default::default()
    };
    if let Some((_, state)) = STATES.iter().find(|(name, _)| has(name)) {
        repo.state = state;
    }
    let config = text(src, &place.common, "config").map(|t| Config::parse(&t));
    let config = config.unwrap_or_default();
    let mut refs = Refs {
        common: &place.common,
        packed: None,
    };
    match head {
        Head::Commit(hash) => repo.commit = hash,
        Head::Ref(name) => {
            repo.commit = refs.commit(src, &name).unwrap_or_default();
            let branch = name.strip_prefix("refs/heads/").unwrap_or(&name);
            if let Some((upstream, at)) = config.upstream_of(branch) {
                let theirs = refs.commit(src, &at);
                repo.in_sync = theirs.map(|hash| hash == repo.commit);
                repo.upstream = upstream;
            }
            repo.branch = branch.to_string();
        }
    }
    let hooks = src.is_link(&format!("{}/hooks", place.common));
    let hooks = match hooks {
        true => Vec::new(),
        false => src.list(&format!("{}/hooks", place.common), MAX_ENTRIES),
    };
    let active = |e: &DirEntry| !e.name.ends_with(".sample") && e.stat.mode & 0o111 != 0;
    let config_open = src.stat(&format!("{}/config", place.common));
    let config_open = config_open.is_ok_and(|st| st.mode & 0o002 != 0);
    let flags = [
        ("shallow", src.exists(&format!("{}/shallow", place.common))),
        ("submodules", dir.entry(".gitmodules").is_some()),
        ("hooks", hooks.iter().any(|e| !e.stat.is_dir && active(e))),
        ("runs_programs", config.programs),
        ("credential_header", config.header),
        (
            "writable_by_others",
            dir.open && (st.mode & 0o002 != 0 || config_open),
        ),
    ];
    let set = flags.into_iter().filter(|(_, on)| *on);
    repo.flags = set.map(|(flag, _)| flag).collect();
    let time = |path: String| src.stat(&path).ok().map(|st| st.mtime_unix);
    repo.changed_unix = time(format!("{}/logs/HEAD", place.own));
    repo.fetched_unix = time(format!("{}/FETCH_HEAD", place.common));
    let (remotes, more) = config.remotes();
    repo.remotes = remotes;
    if more {
        src.warn("too_many_remotes", path, 0, "not all remotes are listed");
    }
    Some(repo)
}

fn is_bare(dir: &Dir) -> bool {
    let is_dir = |name| dir.entry(name).is_some_and(|e| e.stat.is_dir);
    is_dir("objects") && is_dir("refs") && dir.entry("HEAD").is_some_and(|e| !e.stat.is_dir)
}

/// worktree reads a .git that is a file. What it names is believed only when
/// that is below a root and names the worktree back.
fn worktree(src: &mut Source, path: &str, git: &DirEntry, roots: &[&str]) -> Option<Place> {
    let line = match git.stat.size {
        0 => None,
        _ => text(src, path, ".git"),
    };
    let own = line
        .as_deref()
        .and_then(|l| l.trim_end().strip_prefix("gitdir: "));
    let found = own.and_then(|own| {
        let (common, name) = own.rsplit_once("/worktrees/")?;
        let root = roots.iter().find(|r| below(r, own).is_some())?;
        let back = text(src, root, &format!("{}/gitdir", below(root, own)?))?;
        let main = common.strip_suffix("/.git").unwrap_or(common);
        (!name.contains('/') && back.trim_end() == format!("{path}/.git")).then(|| Place {
            kind: "worktree",
            own: own.to_string(),
            common: common.to_string(),
            main: main.to_string(),
        })
    });
    if found.is_none() {
        let msg = "not listed: its .git leads elsewhere and is not a worktree's";
        src.warn("git_dir_elsewhere", path, 0, msg);
    }
    found
}

/// below is the path from root, None when it is not below or not plain.
fn below<'a>(root: &str, path: &'a str) -> Option<&'a str> {
    let rest = path.strip_prefix(root)?.strip_prefix('/')?;
    is_plain(rest).then_some(rest)
}

fn is_plain(path: &str) -> bool {
    path.split('/').all(|part| !matches!(part, "" | "." | ".."))
}

/// text reads a file of a repository, None when a part of name is a link.
fn text(src: &mut Source, dir: &str, name: &str) -> Option<String> {
    let mut path = dir.to_string();
    for part in name.split('/') {
        path = format!("{path}/{part}");
        if src.is_link(&path) {
            src.warn("link", &path, 0, "not read: it is a link");
            return None;
        }
    }
    let st = src.file(&path)?;
    let data = src.bytes(&path, &st)?;
    Some(String::from_utf8_lossy(&data).into_owned())
}

enum Head {
    Ref(String),
    Commit(String),
}

/// reference reads a file that has a hash or the name of a reference.
fn reference(src: &mut Source, dir: &str, name: &str) -> Option<Head> {
    let st = src.file(&format!("{dir}/{name}"))?;
    if st.size > MAX_REF {
        return None;
    }
    let text = text(src, dir, name)?;
    let text = text.trim_end();
    match text.strip_prefix("ref: ") {
        Some(name) => is_ref(name).then(|| Head::Ref(name.to_string())),
        None => is_hash(text).then(|| Head::Commit(text.to_string())),
    }
}

fn is_ref(name: &str) -> bool {
    let odd = |c: char| c.is_control() || " ~^:?*[\\".contains(c);
    name.starts_with("refs/") && is_plain(name) && !name.contains(odd)
}

/// is_hash is for SHA-1 and SHA-256.
fn is_hash(s: &str) -> bool {
    matches!(s.len(), 40 | 64) && s.bytes().all(|c| c.is_ascii_hexdigit())
}

struct Refs<'a> {
    common: &'a str,
    packed: Option<String>,
}

impl Refs<'_> {
    fn commit(&mut self, src: &mut Source, name: &str) -> Option<String> {
        if !is_ref(name) {
            return None;
        }
        match reference(src, self.common, name) {
            Some(Head::Commit(hash)) => return Some(hash),
            Some(Head::Ref(_)) => return None,
            None => {}
        }
        if self.packed.is_none() {
            self.packed = Some(text(src, self.common, "packed-refs").unwrap_or_default());
        }
        let lines = self.packed.iter().flat_map(|p| p.lines());
        let mut pairs = lines.filter_map(|l| l.split_once(' '));
        let (hash, _) = pairs.find(|(hash, at)| *at == name && is_hash(hash))?;
        Some(hash.to_string())
    }
}
