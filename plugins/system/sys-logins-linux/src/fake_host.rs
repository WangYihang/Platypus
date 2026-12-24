//! A host made of maps, for native tests. Paths outside the manifest's
//! scope are refused as the agent would, and journalctl is imitated.

use crate::host::{ExecOutput, Host, HostError, Stat};
use std::cell::{Cell, RefCell};
use std::collections::BTreeMap;

pub struct FakeHost {
    pub files: RefCell<BTreeMap<String, (Stat, Vec<u8>)>>,
    pub errors: BTreeMap<String, HostError>,
    /// (microseconds, identifier, message), oldest first. None: there is
    /// no journalctl.
    pub journal: Option<Vec<Entry>>,
    pub journal_stderr: String,
    /// systemd before 236.
    pub old_systemd: bool,
    pub max_output: usize,
    pub exec_count: Cell<usize>,
    pub bytes_read: Cell<usize>,
}

#[derive(Clone)]
pub struct Entry {
    pub us: i64,
    pub tag: &'static str,
    pub msg: String,
    pub extra: &'static str,
}

impl Entry {
    /// Kept in the user's own journal file.
    fn by_user(&self) -> bool {
        self.extra.contains(r#""_UID":"1000""#)
    }
}

pub fn entry(us: i64, tag: &'static str, msg: &str) -> Entry {
    Entry {
        us,
        tag,
        msg: msg.into(),
        extra: "",
    }
}

fn in_scope(path: &str) -> bool {
    let logs = ["wtmp", "btmp", "auth.log", "secure"];
    let log = logs
        .iter()
        .find_map(|l| path.strip_prefix("/var/log/")?.strip_prefix(l));
    ["/run/utmp", "/etc/passwd", "/etc/localtime"].contains(&path)
        || log.is_some_and(|r| r.is_empty() || r.starts_with(['.', '-']) && !r.contains('/'))
}

impl FakeHost {
    pub fn new() -> Self {
        FakeHost {
            files: RefCell::default(),
            errors: BTreeMap::new(),
            journal: None,
            journal_stderr: String::new(),
            old_systemd: false,
            max_output: 4 << 20,
            exec_count: Cell::new(0),
            bytes_read: Cell::new(0),
        }
        .file(
            "/etc/passwd",
            0,
            b"root:x:0:0::/root:/bin/sh\nalice:x:1:1::/home/alice:/bin/sh\n",
        )
    }

    pub fn put(&self, path: &str, mtime_unix: i64, data: &[u8]) {
        let stat = Stat {
            size: data.len() as u64,
            mtime_unix,
            is_dir: false,
        };
        self.files
            .borrow_mut()
            .insert(path.into(), (stat, data.to_vec()));
    }

    pub fn rename(&self, from: &str, to: &str) {
        let mut files = self.files.borrow_mut();
        let file = files.remove(from).unwrap();
        files.insert(to.into(), file);
    }

    pub fn file(self, path: &str, mtime: i64, data: &[u8]) -> Self {
        self.put(path, mtime, data);
        self
    }

    pub fn error(mut self, path: &str, e: HostError) -> Self {
        self.errors.insert(path.into(), e);
        self
    }

    pub fn journal(mut self, entries: Vec<Entry>) -> Self {
        self.journal = Some(entries);
        self
    }

    /// journalctl --header, with a file of the system and one of a user.
    fn header(&self, journal: &[Entry]) -> ExecOutput {
        let name = if self.old_systemd {
            "Head Realtime Timestamp"
        } else {
            "Head realtime timestamp"
        };
        let mut stdout = String::new();
        for (file, user) in [("user-1000", true), ("system", false)] {
            if let Some(e) = journal.iter().find(|e| e.by_user() == user) {
                stdout += &format!(
                    "File path: /var/log/journal/x/{file}.journal\nState: ONLINE\n{name}: Sat 2026-01-03 12:00:00 UTC ({:x})\n\n",
                    e.us
                );
            }
        }
        ExecOutput {
            stdout,
            ..Default::default()
        }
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
        let files = self.files.borrow();
        files
            .get(path)
            .map(|(s, _)| s.clone())
            .ok_or(HostError::NotFound)
    }

    fn read_range(&self, path: &str, offset: u64, len: usize) -> Result<Vec<u8>, HostError> {
        self.check(path)?;
        let files = self.files.borrow();
        let (stat, data) = files.get(path).ok_or(HostError::NotFound)?;
        assert!(
            stat.size > 0,
            "{path}: opened a file of size 0 (a FIFO would block)"
        );
        let start = (offset as usize).min(data.len());
        let end = (start + len.min(256 * 1024)).min(data.len());
        self.bytes_read.set(self.bytes_read.get() + end - start);
        Ok(data[start..end].to_vec())
    }

    /// Knows only the arguments that the plugin may use.
    fn exec(&self, command: &str, args: &[String]) -> Result<ExecOutput, HostError> {
        assert!(command.ends_with("/journalctl"));
        self.exec_count.set(self.exec_count.get() + 1);
        let Some(journal) = &self.journal else {
            return Err(HostError::NotFound);
        };
        let (mut lines, mut until, mut facility, mut tags) = (0, i64::MAX, false, vec![]);
        let mut root = false;
        let mut args = args.iter();
        while let Some(arg) = args.next() {
            if arg == "-n" {
                lines = args.next().unwrap().parse().unwrap();
            } else if let Some(t) = arg.strip_prefix("--until=@") {
                let (s, us) = t.split_once('.').unwrap();
                assert_eq!(us.len(), 6);
                until = format!("{s}{us}").parse().unwrap();
            } else if arg.starts_with("--output-fields=") && self.old_systemd {
                return Ok(ExecOutput {
                    exit_code: 1,
                    stderr: format!("journalctl: unrecognized option '{arg}'"),
                    ..Default::default()
                });
            } else if let Some(t) = arg.strip_prefix("SYSLOG_IDENTIFIER=") {
                tags.push(t);
            } else if arg == "--header" {
                return Ok(self.header(journal));
            } else if arg == "_UID=0" {
                root = true;
            } else if arg.starts_with("SYSLOG_FACILITY=") {
                facility = true;
            } else {
                let known = ["--no-pager", "-o", "json", "--reverse"];
                assert!(
                    known.contains(&arg.as_str()) || arg.starts_with("--output-fields="),
                    "{arg}"
                );
            }
        }
        assert_eq!(facility, !tags.is_empty());
        let mut stdout = String::new();
        let shown = journal
            .iter()
            .enumerate()
            .rev()
            .skip_while(|(_, e)| e.us > until)
            .filter(|(_, e)| tags.is_empty() || tags.contains(&e.tag))
            .filter(|(_, e)| !root || !e.by_user());
        for (i, e) in shown.take(lines) {
            let (msg, us) = (serde_json::to_string(&e.msg).unwrap(), e.us);
            stdout += &format!(
                "{{\"__CURSOR\":\"i={i}\",\"__REALTIME_TIMESTAMP\":\"{us}\",\"SYSLOG_IDENTIFIER\":\"{}\",\"_PID\":\"7\",\"MESSAGE\":{msg}{}}}\n",
                e.tag, e.extra
            );
        }
        let from = stdout.len().saturating_sub(self.max_output);
        Ok(ExecOutput {
            stdout: stdout[from..].to_string(),
            stdout_truncated: from > 0,
            stderr: self.journal_stderr.clone(),
            exit_code: 0,
        })
    }
}
