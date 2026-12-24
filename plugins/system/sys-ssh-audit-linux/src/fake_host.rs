//! The shared host made of maps, with sshd and this plugin's scope.

use crate::host::{ExecOutput, Host, HostError, Stat};
use collector::fake::FakeHost as Files;
use std::cell::Cell;
use std::collections::BTreeMap;

pub struct FakeHost {
    files: Files,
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
            files: Files::new(in_scope),
            execs: BTreeMap::new(),
            exec_count: Cell::new(0),
        }
    }

    pub fn bytes(mut self, path: &str, data: &[u8]) -> Self {
        self.files = self.files.bytes(path, data);
        self
    }

    pub fn file(self, path: &str, data: &str) -> Self {
        self.bytes(path, data.as_bytes())
    }

    pub fn stat_as(mut self, path: &str, f: impl Fn(&mut Stat)) -> Self {
        self.files = self.files.stat_as(path, f);
        self
    }

    pub fn error(mut self, path: &str, e: HostError) -> Self {
        self.files = self.files.error(path, e);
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
}

impl collector::host::Host for FakeHost {
    fn stat(&self, path: &str) -> Result<Stat, HostError> {
        self.files.stat(path)
    }

    fn list(
        &self,
        path: &str,
        max: usize,
    ) -> Result<(Vec<crate::host::DirEntry>, bool), HostError> {
        self.files.list(path, max)
    }

    fn read_range(
        &self,
        path: &str,
        offset: u64,
        len: usize,
    ) -> Result<(Vec<u8>, bool), HostError> {
        self.files.read_range(path, offset, len)
    }

    fn readlink(&self, path: &str) -> Result<String, HostError> {
        self.files.readlink(path)
    }
}

impl Host for FakeHost {
    fn exec(&self, command: &str, args: &[String]) -> Result<ExecOutput, HostError> {
        assert_eq!(command, "/usr/sbin/sshd");
        self.exec_count.set(self.exec_count.get() + 1);
        let out = self.execs.get(&args.join(" "));
        out.cloned().ok_or(HostError::NotFound)
    }
}
