//! Which process has which socket, and what that process is.
//!
//! A process has a socket when a link in /proc/<pid>/fd says
//! "socket:[<inode>]". Processes come and go while this looks: one that is
//! gone is left out.

use crate::accounts::parse_passwd;
use crate::host::{read_file, stat_file, DirEntry, Host, HostError};
use crate::text::clean;
use serde::Serialize;
use std::collections::{BTreeSet, HashMap, HashSet};

const MAX_PROCESSES: usize = 100_000;
/// Files below these numbers are looked at in every process before higher
/// ones are in any: a server opens the sockets it listens on early, and a
/// process it starts has them under the same numbers.
const ROUNDS: [u32; 4] = [16, 64, 256, u32::MAX];
const MAX_FDS: usize = 10_000;
/// Links followed in all; one takes about 0.1 ms.
const MAX_LINKS: usize = 50_000;
/// A socket is always open for reading and writing, which is what the mode
/// of its link says.
const READ_WRITE: u32 = 0o600;
/// Of the files read in /proc/<pid>.
const MAX_TEXT: usize = 64 * 1024;
const MAX_PASSWD: usize = 4 << 20;
const MAX_ARGS: usize = 2048;
const MAX_FIELD: usize = 512;
const MAX_OWNERS: usize = 5;
const ID_LEN: usize = 64;

#[derive(Serialize, Clone, Debug, Default, PartialEq)]
pub struct Process {
    pub pid: u32,
    pub ppid: u32,
    pub name: String,
    pub user: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub exe: String,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub args: Vec<String>,
    /// Arguments are missing at the end. None is ever cut in two: half a
    /// secret would not be recognized as one.
    #[serde(rename = "argsTruncated", skip_serializing_if = "std::ops::Not::not")]
    pub args_truncated: bool,
    /// The systemd service or scope it runs in.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub unit: String,
    #[serde(rename = "containerId", skip_serializing_if = "String::is_empty")]
    pub container_id: String,
}

/// The processes that have each of the sockets asked for.
#[derive(Default)]
pub struct Owners {
    by_inode: HashMap<u64, BTreeSet<u32>>,
    /// Processes whose open files the agent may not see.
    pub unreadable: u32,
    /// A socket has no process, and not every open file was looked at.
    pub limited: bool,
}

impl Owners {
    /// find looks at the first files of every process, so that all that share
    /// a socket are known, and at the others only until each socket has one.
    pub fn find(host: &dyn Host, wanted: &HashSet<u64>) -> Owners {
        let mut out = Owners::default();
        if wanted.is_empty() {
            return out;
        }
        let (entries, more) = host.list("/proc", MAX_PROCESSES).unwrap_or_default();
        let mut limited = more;
        let mut open: Vec<(u32, Vec<u32>)> = Vec::new();
        for pid in numbers(entries.iter()) {
            match host.list(&format!("/proc/{pid}/fd"), MAX_FDS) {
                // They come by name, 10000 before 9. A process with this many
                // has the low ones open.
                Ok((_, true)) => {
                    limited = true;
                    open.push((pid, (0..MAX_FDS as u32).collect()));
                }
                Ok((fds, false)) => open.push((pid, numbers(fds.iter().filter(may_be_socket)))),
                Err(HostError::NotFound) => {}
                Err(_) => out.unreadable += 1,
            }
        }
        let mut left = MAX_LINKS;
        for (round, below) in ROUNDS.into_iter().enumerate() {
            for (pid, fds) in &mut open {
                if round > 0 && out.by_inode.len() == wanted.len() {
                    return out;
                }
                let rest = fds.split_off(fds.partition_point(|fd| *fd < below));
                limited |= fds.len() > left;
                fds.truncate(left);
                left -= fds.len();
                out.look(host, wanted, *pid, fds);
                *fds = rest;
            }
        }
        out.limited = limited && out.by_inode.len() < wanted.len();
        out
    }

    fn look(&mut self, host: &dyn Host, wanted: &HashSet<u64>, pid: u32, fds: &[u32]) {
        for fd in fds {
            let link = host.readlink(&format!("/proc/{pid}/fd/{fd}"));
            let inode = link.ok().and_then(|l| socket_inode(&l));
            if let Some(inode) = inode.filter(|i| wanted.contains(i)) {
                self.by_inode.entry(inode).or_default().insert(pid);
            }
        }
    }

    /// The first process that has the socket.
    pub fn first(&self, inode: u64) -> Option<u32> {
        self.by_inode.get(&inode)?.first().copied()
    }

    pub fn all(&self, inodes: &[u64]) -> BTreeSet<u32> {
        let lists = inodes.iter().filter_map(|i| self.by_inode.get(i));
        lists.flatten().copied().collect()
    }
}

/// numbers are the names that are one, ascending.
fn numbers<'a>(entries: impl Iterator<Item = &'a DirEntry>) -> Vec<u32> {
    let mut out: Vec<u32> = entries.filter_map(|e| e.name.parse().ok()).collect();
    out.sort_unstable();
    out
}

/// may_be_socket is true too for an agent that does not tell the mode.
fn may_be_socket(link: &&DirEntry) -> bool {
    link.stat.mode == 0 || link.stat.mode & READ_WRITE == READ_WRITE
}

fn socket_inode(link: &str) -> Option<u64> {
    link.strip_prefix("socket:[")?
        .strip_suffix(']')?
        .parse()
        .ok()
}

/// Reads what is told about processes, each once.
pub struct Processes<'a> {
    host: &'a dyn Host,
    users: HashMap<u32, String>,
    status: HashMap<u32, Option<Status>>,
}

#[derive(Clone, Debug, PartialEq)]
struct Status {
    name: String,
    ppid: u32,
    uid: u32,
}

impl<'a> Processes<'a> {
    pub fn new(host: &'a dyn Host) -> Self {
        let passwd = stat_file(host, "/etc/passwd")
            .and_then(|st| read_file(host, "/etc/passwd", st.size, MAX_PASSWD))
            .unwrap_or_default();
        let accounts = parse_passwd(&String::from_utf8_lossy(&passwd.0)).by_name;
        let users = accounts
            .into_values()
            .filter_map(|a| Some((a.uid?, a.user)));
        Processes {
            host,
            users: users.collect(),
            status: HashMap::new(),
        }
    }

    pub fn user(&self, uid: u32) -> String {
        let known = self.users.get(&uid).cloned();
        known.unwrap_or_else(|| uid.to_string())
    }

    pub fn name(&mut self, pid: u32) -> Option<String> {
        self.status(pid).map(|s| s.name)
    }

    fn status(&mut self, pid: u32) -> Option<Status> {
        let host = self.host;
        let read = || parse_status(&text(host, &format!("/proc/{pid}/status"))?);
        self.status.entry(pid).or_insert_with(read).clone()
    }

    /// owners picks whom to show of the processes that share a socket: those
    /// whose parent does not have it too. systemd has the socket of every
    /// service it started for one, so it only counts alone.
    pub fn owners(&mut self, pids: &BTreeSet<u32>) -> Vec<Process> {
        let alone = pids.len() == 1;
        let mut out = Vec::new();
        for &pid in pids.iter().filter(|p| alone || **p != 1) {
            let Some(status) = self.status(pid) else {
                continue;
            };
            if status.ppid != 1 && pids.contains(&status.ppid) {
                continue;
            }
            out.push(self.describe(pid, status));
            if out.len() == MAX_OWNERS {
                break;
            }
        }
        out
    }

    fn describe(&self, pid: u32, status: Status) -> Process {
        let read = |file: &str| text(self.host, &format!("/proc/{pid}/{file}")).unwrap_or_default();
        let exe = self.host.readlink(&format!("/proc/{pid}/exe"));
        let (args, args_truncated) = arguments(&read("cmdline"));
        let (unit, container_id) = parse_cgroup(&read("cgroup"));
        Process {
            pid,
            ppid: status.ppid,
            user: self.user(status.uid),
            name: status.name,
            exe: clean(&exe.unwrap_or_default(), MAX_FIELD),
            args,
            args_truncated,
            unit,
            container_id,
        }
    }
}

/// text is the start of a file in /proc, whose size is always 0.
fn text(host: &dyn Host, path: &str) -> Option<String> {
    let (bytes, _) = host.read_range(path, 0, MAX_TEXT).ok()?;
    Some(String::from_utf8_lossy(&bytes).into_owned())
}

fn parse_status(raw: &str) -> Option<Status> {
    let field = |name: &str| {
        let line = raw.lines().find_map(|l| l.strip_prefix(name))?;
        Some(line.trim())
    };
    Some(Status {
        name: clean(field("Name:")?, MAX_FIELD),
        ppid: field("PPid:")?.parse().ok()?,
        uid: field("Uid:")?.split_whitespace().next()?.parse().ok()?,
    })
}

fn arguments(raw: &str) -> (Vec<String>, bool) {
    let mut out = Vec::new();
    let mut left = MAX_ARGS;
    let args = raw.trim_end_matches('\0');
    if args.is_empty() {
        return (out, false);
    }
    for arg in args.split('\0') {
        if arg.len() >= left {
            return (out, true);
        }
        left -= arg.len() + 1;
        out.push(clean(arg, MAX_ARGS));
    }
    (out, raw.len() >= MAX_TEXT)
}

/// parse_cgroup finds the innermost systemd unit and the container ID in
/// /proc/<pid>/cgroup, "<n>:<controllers>:<path>" a line.
fn parse_cgroup(raw: &str) -> (String, String) {
    let (mut unit, mut container) = (String::new(), String::new());
    for path in raw.lines().filter_map(|l| l.splitn(3, ':').nth(2)) {
        let mut found = "";
        for part in path.split('/') {
            if let Some(id) = container_id(part) {
                container = id.to_string();
            } else if (part.ends_with(".service") || part.ends_with(".scope"))
                && part != "init.scope"
            {
                found = part;
            }
        }
        if unit.is_empty() {
            unit = clean(found, MAX_FIELD);
        }
    }
    (unit, container)
}

/// container_id takes the ID out of "<id>", "docker-<id>.scope",
/// "libpod-conmon-<id>.scope" or "...slice:cri-containerd:<id>".
fn container_id(part: &str) -> Option<&str> {
    let part = part.strip_suffix(".scope").unwrap_or(part);
    let id = part.rsplit(['-', ':']).next()?;
    let hex = |b: u8| b.is_ascii_digit() || (b'a'..=b'f').contains(&b);
    (id.len() == ID_LEN && id.bytes().all(hex)).then_some(id)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::fake::FakeHost;

    const ID: &str = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";

    fn in_scope(path: &str) -> bool {
        let parts: Vec<&str> = path.split('/').skip(1).collect();
        match parts[..] {
            ["proc"] | ["etc", "passwd"] => true,
            ["proc", _, "fd"] | ["proc", _, "fd", _] => true,
            ["proc", _, file] => ["status", "cmdline", "exe", "cgroup"].contains(&file),
            _ => false,
        }
    }

    fn machine() -> FakeHost {
        let host = FakeHost::new(in_scope).file(
            "/etc/passwd",
            "root:x:0:0::/root:/bin/sh\nwww-data:x:33:33::/var/www:/bin/sh\n",
        );
        let host = host.process(1, 0, "systemd", &[50]);
        let host = host.process(100, 1, "nginx", &[80]);
        let host = host.process(101, 100, "nginx", &[80]);
        let host = host.process(102, 100, "nginx", &[80, 80]);
        let host = host.process(200, 1, "sshd", &[50]);
        host.error("/proc/300/fd", HostError::PermissionDenied)
            .file("/proc/300/status", "x")
            .error("/proc/400/fd", HostError::NotFound)
            .file("/proc/400/status", "x")
    }

    #[test]
    fn sockets_lead_to_processes() {
        let host = machine();
        let found = Owners::find(&host, &HashSet::from([80, 50, 7]));
        assert_eq!(found.all(&[80]), BTreeSet::from([100, 101, 102]));
        assert_eq!((found.first(50), found.first(7)), (Some(1), None));
        assert_eq!((found.unreadable, found.limited), (1, false));

        let mut procs = Processes::new(&host);
        // The master, not its workers.
        let owners = procs.owners(&found.all(&[80]));
        assert_eq!(owners.len(), 1);
        assert_eq!(
            owners[0],
            Process {
                pid: 100,
                ppid: 1,
                name: "nginx".into(),
                user: "www-data".into(),
                exe: "/usr/sbin/nginx".into(),
                args: vec!["/usr/sbin/nginx".into(), "--token=x y".into()],
                args_truncated: false,
                unit: "nginx.service".into(),
                container_id: String::new(),
            }
        );
        // The service, not systemd, which keeps its socket.
        assert_eq!(procs.owners(&found.all(&[50]))[0].name, "sshd");
        assert_eq!(procs.owners(&BTreeSet::from([1]))[0].name, "systemd");
        // Gone since.
        assert!(procs.owners(&BTreeSet::from([999])).is_empty());
        assert_eq!(procs.user(4242), "4242");
    }

    #[test]
    fn only_so_many_owners() {
        let mut host = FakeHost::new(in_scope);
        for pid in 10..20 {
            host = host.process(pid, 1, "avahi", &[5353 + u64::from(pid)]);
        }
        let mut procs = Processes::new(&host);
        assert_eq!(procs.owners(&(10..20).collect()).len(), MAX_OWNERS);
    }

    #[test]
    fn low_files_of_a_process_with_many() {
        let mut host = FakeHost::new(in_scope).process(10, 1, "proxy", &[]);
        for fd in 0..=MAX_FDS as u32 {
            host = host.link(&format!("/proc/10/fd/{fd}"), &format!("socket:[{fd}]"));
        }
        let found = Owners::find(&host, &HashSet::from([9, MAX_FDS as u64]));
        assert_eq!((found.first(9), found.limited), (Some(10), true));
        assert_eq!(found.first(MAX_FDS as u64), None);
        // All found: nothing is missing.
        assert!(!Owners::find(&host, &HashSet::from([9])).limited);
    }

    /// Of 300 files of each process, only those are looked at that can be a
    /// socket, and high ones only until every socket is found.
    #[test]
    fn stops_when_all_are_found() {
        let mut host = FakeHost::new(in_scope);
        for pid in [10, 11, 12] {
            for fd in 0..300 {
                let target = match (pid, fd) {
                    (10 | 12, 3) => "socket:[80]".to_string(),
                    (11, 100) => "socket:[90]".to_string(),
                    _ if fd % 2 == 0 => format!("socket:[{pid}{fd:03}]"),
                    _ => "/var/log/x".to_string(),
                };
                host = host.link(&format!("/proc/{pid}/fd/{fd}"), &target);
            }
        }
        let calls = |wanted: &[u64]| {
            let before = host.calls.get();
            let found = Owners::find(&host, &wanted.iter().copied().collect());
            let lists = 1 + 3;
            (found, host.calls.get() - before - lists)
        };
        let (found, links) = calls(&[80]);
        assert_eq!(found.all(&[80]), BTreeSet::from([10, 12]));
        assert_eq!(links, 3 * 8 + 2);
        let (found, links) = calls(&[80, 90]);
        assert_eq!(found.first(90), Some(11));
        // Up to 63 in all, up to 255 in the first two.
        assert_eq!(links, 3 * 32 + 2 + 2 * 96);
        // One that no process has: every file that can be a socket.
        let (found, links) = calls(&[80, 7]);
        assert_eq!((found.first(7), found.limited), (None, false));
        assert_eq!(links, 3 * 150 + 2);
    }

    #[test]
    fn cgroups() {
        let scope = |s: &str| format!("0::{s}\n");
        for (raw, unit, container) in [
            (scope("/system.slice/ssh.service"), "ssh.service", ""),
            (scope("/user.slice/user-1000.slice/session-3.scope"), "session-3.scope", ""),
            (scope("/user.slice/user-1.slice/user@1.service/app.slice/x.service"), "x.service", ""),
            (scope("/init.scope"), "", ""),
            (scope("/"), "", ""),
            (scope(&format!("/system.slice/docker-{ID}.scope")), "", ID),
            (scope(&format!("/machine.slice/libpod-conmon-{ID}.scope")), "", ID),
            (scope(&format!("/kubepods.slice/kubepods-pod1.slice/cri-containerd-{ID}.scope")), "", ID),
            (scope(&format!("/system.slice/kubepods-pod1.slice:cri-containerd:{ID}")), "", ID),
            (format!("12:pids:/docker/{ID}\n1:name=systemd:/docker/{ID}\n0::/system.slice/containerd.service\n"), "containerd.service", ID),
            ("bad\n1:x\n".into(), "", ""),
        ] {
            assert_eq!(parse_cgroup(&raw), (unit.to_string(), container.to_string()), "{raw}");
        }
    }

    #[test]
    fn arguments_are_whole_or_missing() {
        assert_eq!(arguments(""), (vec![], false));
        assert_eq!(
            arguments("a\0\0b\0"),
            (vec!["a".into(), "".into(), "b".into()], false)
        );
        let long = format!("a\0--token={}\0b\0", "s".repeat(MAX_ARGS));
        assert_eq!(arguments(&long), (vec!["a".into()], true));
    }
}
