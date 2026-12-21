//! A host made of maps, for native tests. Paths outside `scope` are
//! refused as the agent would.

use crate::host::{DirEntry, ExecOutput, Host, HostError, Stat};
use std::cell::Cell;
use std::collections::BTreeMap;

pub struct FakeHost {
    pub files: BTreeMap<String, (Stat, Vec<u8>)>,
    pub errors: BTreeMap<String, HostError>,
    pub execs: BTreeMap<String, ExecOutput>,
    pub exec_count: Cell<usize>,
}

fn in_scope(path: &str) -> bool {
    let one_below = |dir: &str| path.strip_prefix(dir).is_some_and(|r| !r.contains('/'));
    path == "/etc/passwd"
        || path == "/etc/ssh"
        || path.starts_with("/etc/ssh/")
        || path == "/home"
        || path == "/root"
        || one_below("/home/")
        || format!("{path}/").contains("/.ssh/")
}

impl FakeHost {
    pub fn new() -> Self {
        FakeHost {
            files: BTreeMap::new(),
            errors: BTreeMap::new(),
            execs: BTreeMap::new(),
            exec_count: Cell::new(0),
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
        self.files.insert(path.to_string(), (stat, data.to_vec()));
        self
    }

    pub fn file(self, path: &str, data: &str) -> Self {
        self.bytes(path, data.as_bytes())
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
        self.errors.insert(path.to_string(), e);
        self
    }

    pub fn exec_ok(mut self, args: &str, stdout: &str) -> Self {
        let out = ExecOutput {
            stdout: stdout.to_string(),
            ..Default::default()
        };
        self.execs.insert(args.to_string(), out);
        self
    }

    pub fn exec_fail(mut self, args: &str, stderr: &str) -> Self {
        let out = ExecOutput {
            exit_code: 255,
            stderr: stderr.to_string(),
            ..Default::default()
        };
        self.execs.insert(args.to_string(), out);
        self
    }

    fn check(&self, path: &str) -> Result<(), HostError> {
        match self.errors.get(path) {
            Some(e) => Err(e.clone()),
            None if !in_scope(path) => Err(HostError::OutOfScope),
            None => Ok(()),
        }
    }
}

impl Host for FakeHost {
    fn stat(&self, path: &str) -> Result<Stat, HostError> {
        self.check(path)?;
        if let Some((stat, _)) = self.files.get(path) {
            return Ok(stat.clone());
        }
        let prefix = format!("{path}/");
        if self.files.keys().any(|p| p.starts_with(&prefix)) {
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
        self.check(path)?;
        let prefix = format!("{path}/");
        let mut names: BTreeMap<&str, bool> = BTreeMap::new();
        for (p, (stat, _)) in &self.files {
            if let Some(rest) = p.strip_prefix(&prefix) {
                match rest.split_once('/') {
                    Some((dir, _)) => names.insert(dir, true),
                    None => names.insert(rest, stat.is_dir),
                };
            }
        }
        if names.is_empty() {
            return Err(HostError::NotFound);
        }
        let more = names.len() > max;
        let entries = names.into_iter().take(max).map(|(name, is_dir)| DirEntry {
            name: name.to_string(),
            is_dir,
        });
        Ok((entries.collect(), more))
    }

    fn read_range(
        &self,
        path: &str,
        offset: u64,
        len: usize,
    ) -> Result<(Vec<u8>, bool), HostError> {
        self.check(path)?;
        let (stat, data) = self.files.get(path).ok_or(HostError::NotFound)?;
        assert!(
            stat.size > 0,
            "{path}: opened a file of size 0 (a FIFO would block)"
        );
        let start = (offset as usize).min(data.len());
        let end = (start + len).min(data.len());
        Ok((data[start..end].to_vec(), start + len > data.len()))
    }

    fn exec(&self, command: &str, args: &[String]) -> Result<ExecOutput, HostError> {
        assert_eq!(command, "/usr/sbin/sshd");
        self.exec_count.set(self.exec_count.get() + 1);
        let out = self.execs.get(&args.join(" "));
        out.cloned().ok_or(HostError::NotFound)
    }
}
