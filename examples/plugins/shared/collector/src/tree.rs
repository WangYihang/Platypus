//! A bounded walk down a directory tree. It follows no link and enters no
//! file system of the network, where a dead server would block the agent.

use crate::host::{DirEntry, Host, HostError};
use crate::source::{Count, Source};
use crate::text::Warning;
use serde::Serialize;
use std::collections::BTreeSet;

const MOUNTS: &str = "/proc/self/mountinfo";
const REMOTE: &[&str] = &[
    "9p",
    "afs",
    "autofs",
    "beegfs",
    "ceph",
    "cifs",
    "glusterfs",
    "lustre",
    "ncpfs",
    "nfs",
    "nfs4",
    "smb3",
    "smbfs",
    "virtiofs",
];
const MAX_ENTRIES: usize = 2000;

pub struct Limits {
    /// Levels below the start.
    pub depth: usize,
    pub dirs: usize,
}

/// A directory the walk came to.
pub struct Dir<'a> {
    pub path: &'a str,
    pub entries: &'a [DirEntry],
    /// Every user can go into it and those above it, up to the start.
    pub open: bool,
}

impl Dir<'_> {
    pub fn entry(&self, name: &str) -> Option<&DirEntry> {
        self.entries.iter().find(|e| e.name == name)
    }
}

/// remote_mounts are the mount points of file systems that are elsewhere.
pub fn remote_mounts(host: &dyn Host) -> Result<BTreeSet<String>, HostError> {
    let text = host.read_text(MOUNTS)?;
    let remote = text.lines().filter_map(|line| {
        let (mount, fs) = line.split_once(" - ")?;
        let kind = fs.split(' ').next()?;
        let point = mount.split(' ').nth(4)?;
        (REMOTE.contains(&kind) || kind.starts_with("fuse")).then(|| unescape(point))
    });
    Ok(remote.collect())
}

/// unescape turns \040 and its like back into what they stand for.
fn unescape(s: &str) -> String {
    let mut out = Vec::new();
    let mut rest = s.as_bytes();
    while let [c, tail @ ..] = rest {
        let code = tail
            .get(..3)
            .filter(|_| *c == b'\\')
            .and_then(|d| std::str::from_utf8(d).ok())
            .and_then(|d| u8::from_str_radix(d, 8).ok());
        out.push(code.unwrap_or(*c));
        rest = &tail[if code.is_some() { 3 } else { 0 }..];
    }
    String::from_utf8_lossy(&out).into_owned()
}

/// walk calls visit for start and what is below it, those nearest first.
/// enter says whether to look at a directory by its path and name; visit
/// whether to go on below it.
pub fn walk<I: Serialize + From<Warning> + From<Count>>(
    src: &mut Source<I>,
    start: (&str, bool),
    limits: &Limits,
    enter: impl Fn(&str, &str) -> bool,
    mut visit: impl FnMut(&mut Source<I>, &Dir) -> bool,
) {
    let mut level = vec![(start.0.to_string(), start.1)];
    let mut left = limits.dirs;
    for depth in 0..=limits.depth {
        let mut next = Vec::new();
        for (path, open) in level {
            if left == 0 {
                let msg = format!("only {} directories were searched", limits.dirs);
                src.warn("tree_too_large", start.0, 0, &msg);
                return;
            }
            left -= 1;
            let entries = src.list(&path, MAX_ENTRIES);
            let dir = Dir {
                path: &path,
                entries: &entries,
                open,
            };
            if !visit(src, &dir) || depth == limits.depth {
                continue;
            }
            for e in entries.iter().filter(|e| e.stat.is_dir) {
                let below = format!("{path}/{}", e.name);
                if enter(&below, &e.name) {
                    next.push((below, open && e.stat.mode & 0o001 != 0));
                }
            }
        }
        level = next;
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::fake::FakeHost;
    use crate::page::Page;

    #[derive(Serialize, Debug, Clone)]
    enum Item {
        Warning(Warning),
        Count(Count),
    }
    impl From<Warning> for Item {
        fn from(w: Warning) -> Self {
            Item::Warning(w)
        }
    }
    impl From<Count> for Item {
        fn from(c: Count) -> Self {
            Item::Count(c)
        }
    }

    fn seen(host: &FakeHost, depth: usize, dirs: usize) -> (Vec<(String, bool)>, usize) {
        let page = Page::new(host, 0, 0, |i: &Item| i.clone());
        let mut src = Source::new(&page);
        let mut out = Vec::new();
        let limits = Limits { depth, dirs };
        walk(
            &mut src,
            ("/r", true),
            &limits,
            |_, name| name != "skip",
            |_, dir| {
                out.push((dir.path.to_string(), dir.open));
                dir.entry("stop").is_none()
            },
        );
        (out, src.items.len())
    }

    #[test]
    fn is_bounded_and_follows_no_link() {
        let host = FakeHost::new(|_| true)
            .file("/r/a/b/c/f", "x")
            .file("/r/skip/f", "x")
            .file("/r/z/stop", "x")
            .file("/r/z/below/f", "x")
            .link("/r/loop", "/r");
        let (all, warnings) = seen(&host, 9, 9);
        let paths: Vec<_> = all.iter().map(|(p, _)| p.as_str()).collect();
        assert_eq!(paths, ["/r", "/r/a", "/r/z", "/r/a/b", "/r/a/b/c"]);
        assert_eq!(warnings, 0);
        assert_eq!(seen(&host, 1, 9).0.len(), 3);
        let (some, warnings) = seen(&host, 9, 2);
        assert_eq!((some.len(), warnings), (2, 1));
    }

    #[test]
    fn finds_the_network() {
        let host = FakeHost::new(|_| true).file(
            MOUNTS,
            "22 1 0:1 / / rw shared:1 - ext4 /dev/sda1 rw\n\
             23 22 0:2 / /srv/my\\040files rw - nfs4 nas:/x rw\n\
             24 22 0:3 / /home/ann/drive rw shared:2 - fuse.sshfs h: rw\nbad\n",
        );
        let got: Vec<_> = remote_mounts(&host).unwrap().into_iter().collect();
        assert_eq!(got, ["/home/ann/drive", "/srv/my files"]);
        assert_eq!(unescape("a\\b\\04"), "a\\b\\04");
    }
}
