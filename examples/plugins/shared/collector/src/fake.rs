//! A host made of maps, for native tests.

use crate::glob;
use crate::host::{DirEntry, Host, HostError, Stat};
use std::cell::{Cell, RefCell};
use std::collections::{BTreeMap, BTreeSet};

pub struct FakeHost {
    pub files: BTreeMap<String, (Stat, Vec<u8>)>,
    pub links: BTreeMap<String, String>,
    pub errors: BTreeMap<String, HostError>,
    /// What the manifest would allow. A plugin's tests pass their own.
    pub in_scope: fn(&str) -> bool,
    /// Host calls so far.
    pub calls: Cell<usize>,
    /// The files that were opened.
    pub opened: RefCell<BTreeSet<String>>,
}

/// allowed says whether a plugin.yaml has the path in its fs.read, as the
/// agent decides it.
pub fn allowed(manifest: &str, path: &str) -> bool {
    let path = &slashes(path);
    let entries = manifest.lines().map(str::trim);
    let mut paths = entries
        .filter_map(|l| l.strip_prefix("- "))
        .map(|p| slashes(&p.trim_matches('"').replace("\\\\", "\\")))
        .filter(|p| p.starts_with(['/', 'C']));
    paths.any(|p| match p.contains(['*', '?']) {
        true => glob::matches(&p, path),
        false => path
            .strip_prefix(p.as_str())
            .is_some_and(|rest| rest.is_empty() || rest.starts_with('/')),
    })
}

/// A path of Windows as FakeHost keeps it.
fn slashes(path: &str) -> String {
    match path.starts_with("C:\\") {
        true => path.replace('\\', "/"),
        false => path.to_string(),
    }
}

impl FakeHost {
    pub fn new(in_scope: fn(&str) -> bool) -> Self {
        FakeHost {
            files: BTreeMap::new(),
            links: BTreeMap::new(),
            errors: BTreeMap::new(),
            in_scope,
            calls: Cell::new(0),
            opened: RefCell::default(),
        }
    }

    pub fn bytes(mut self, path: &str, data: &[u8]) -> Self {
        let stat = Stat {
            size: data.len() as u64,
            mode: 0o644,
            uid: Some(0),
            gid: Some(0),
            ..Default::default()
        };
        self.files.insert(slashes(path), (stat, data.to_vec()));
        self
    }

    pub fn file(self, path: &str, data: &str) -> Self {
        self.bytes(path, data.as_bytes())
    }

    /// target is absolute.
    pub fn link(mut self, path: &str, target: &str) -> Self {
        self.links.insert(path.to_string(), target.to_string());
        self
    }

    /// A process of www-data (33) in the service of its name, which has
    /// sockets open.
    pub fn process(self, pid: u32, ppid: u32, name: &str, sockets: &[u64]) -> Self {
        let dir = format!("/proc/{pid}");
        let mut host = self
            .file(
                &format!("{dir}/status"),
                &format!("Name:\t{name}\nPPid:\t{ppid}\nUid:\t33\t0\t0\t0\n"),
            )
            .file(
                &format!("{dir}/cmdline"),
                &format!("/usr/sbin/{name}\0--token=x y\0"),
            )
            .file(
                &format!("{dir}/cgroup"),
                &format!("0::/system.slice/{name}.service\n"),
            )
            .link(&format!("{dir}/exe"), &format!("/usr/sbin/{name}"))
            .link(&format!("{dir}/fd/0"), "/dev/null");
        for (i, inode) in sockets.iter().enumerate() {
            host = host.link(&format!("{dir}/fd/{}", i + 3), &format!("socket:[{inode}]"));
        }
        host
    }

    /// Overrides what stat returns for a file or directory.
    pub fn stat_as(mut self, path: &str, f: impl Fn(&mut Stat)) -> Self {
        let mut stat = self.stat(path).unwrap_or_default();
        f(&mut stat);
        let data = self.files.remove(path).map(|(_, d)| d).unwrap_or_default();
        self.files.insert(path.to_string(), (stat, data));
        self
    }

    pub fn error(mut self, path: &str, e: HostError) -> Self {
        self.errors.insert(slashes(path), e);
        self
    }

    /// The path itself and where it leads, as the agent resolves it.
    fn resolve(&self, path: &str) -> Result<String, HostError> {
        self.calls.set(self.calls.get() + 1);
        let mut path = slashes(path);
        if let Some(e) = self.errors.get(&path) {
            return Err(e.clone());
        }
        for _ in 0..8 {
            let link = self.links.iter().find(|(from, _)| {
                path == **from || path.strip_prefix(*from).is_some_and(|r| r.starts_with('/'))
            });
            match link {
                Some((from, to)) => path = format!("{to}{}", &path[from.len()..]),
                None => break,
            }
        }
        match (self.in_scope)(&path) {
            true => Ok(path),
            false => Err(HostError::OutOfScope),
        }
    }
}

impl Host for FakeHost {
    fn stat(&self, path: &str) -> Result<Stat, HostError> {
        let path = self.resolve(path)?;
        if let Some((stat, _)) = self.files.get(&path) {
            return Ok(stat.clone());
        }
        let prefix = format!("{path}/");
        let below = |p: &String| p.starts_with(&prefix);
        if self.files.keys().any(below) || self.links.keys().any(below) {
            return Ok(Stat {
                is_dir: true,
                size: 4096,
                mode: 0o755,
                uid: Some(0),
                gid: Some(0),
                ..Default::default()
            });
        }
        Err(HostError::NotFound)
    }

    fn list(&self, path: &str, max: usize) -> Result<(Vec<DirEntry>, bool), HostError> {
        let prefix = format!("{}/", self.resolve(path)?);
        let dir = Stat {
            is_dir: true,
            mode: 0o755,
            ..Default::default()
        };
        let link = Stat {
            size: 10,
            mode: 0o777,
            uid: Some(0),
            gid: Some(0),
            ..Default::default()
        };
        let files = self.files.iter().map(|(p, (stat, _))| (p, stat));
        // An open file: a socket for reading and writing, others for reading.
        let of_file = |mode| Stat {
            mode,
            ..link.clone()
        };
        let (socket, file) = (of_file(0o700), of_file(0o500));
        let links = self.links.iter().map(|(p, target)| match target {
            t if t.starts_with("socket:") => (p, &socket),
            _ if p.starts_with("/proc/") => (p, &file),
            _ => (p, &link),
        });
        let mut names: BTreeMap<&str, Stat> = BTreeMap::new();
        for (p, stat) in files.chain(links) {
            if let Some(rest) = p.strip_prefix(&prefix) {
                match rest.split_once('/') {
                    Some((name, _)) => names.insert(name, dir.clone()),
                    None => names.insert(rest, stat.clone()),
                };
            }
        }
        if names.is_empty() {
            return Err(HostError::NotFound);
        }
        let more = names.len() > max;
        let entries = names.into_iter().take(max).map(|(name, stat)| DirEntry {
            name: name.to_string(),
            stat,
        });
        Ok((entries.collect(), more))
    }

    fn read_range(
        &self,
        path: &str,
        offset: u64,
        len: usize,
    ) -> Result<(Vec<u8>, bool), HostError> {
        let path = self.resolve(path)?;
        self.opened.borrow_mut().insert(path.clone());
        let (stat, data) = self.files.get(&path).ok_or(HostError::NotFound)?;
        assert!(
            stat.size > 0,
            "{path}: opened a file of size 0 (a FIFO would block)"
        );
        let start = (offset as usize).min(data.len());
        let end = (start + len).min(data.len());
        Ok((data[start..end].to_vec(), start + len > data.len()))
    }

    fn read_text(&self, path: &str) -> Result<String, HostError> {
        let path = self.resolve(path)?;
        let (_, data) = self.files.get(&path).ok_or(HostError::NotFound)?;
        Ok(String::from_utf8_lossy(data).into_owned())
    }

    fn readlink(&self, path: &str) -> Result<String, HostError> {
        self.calls.set(self.calls.get() + 1);
        if !(self.in_scope)(path) {
            return Err(HostError::OutOfScope);
        }
        let target = self.links.get(path).cloned();
        target.ok_or(HostError::Other("not_a_symlink".into()))
    }
}
