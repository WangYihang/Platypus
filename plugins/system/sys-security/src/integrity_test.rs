use super::*;
use collector::fake::FakeHost;
use collector::host::{DirEntry, Stat};
use std::cell::Cell;

fn host() -> FakeHost {
    FakeHost::new(|_| true)
}

trait More {
    fn proc(self, pid: u32, tgid: u32, started: u32) -> Self;
}
impl More for FakeHost {
    fn proc(self, pid: u32, tgid: u32, started: u32) -> Self {
        let zeros = "0 ".repeat(18);
        self.file(
            &format!("/proc/{pid}/status"),
            &format!("Name:\tn{pid}\nTgid:\t{tgid}\n"),
        )
        .file(
            &format!("/proc/{pid}/stat"),
            &format!("{pid} (a) b) S {zeros}{started} 0\n"),
        )
    }
}

/// Answers as `first` until `path` has been read or listed `times` times,
/// then as `then`, and never lists `hidden` in a directory.
struct Changing {
    first: FakeHost,
    then: FakeHost,
    path: &'static str,
    left: Cell<usize>,
    hidden: &'static str,
}

impl Changing {
    fn now(&self, path: &str) -> &FakeHost {
        if self.left.get() == 0 {
            return &self.then;
        }
        if path == self.path {
            self.left.set(self.left.get() - 1);
        }
        &self.first
    }
}

impl Host for Changing {
    fn stat(&self, path: &str) -> Result<Stat, HostError> {
        self.now(path).stat(path)
    }
    fn list(&self, path: &str, max: usize) -> Result<(Vec<DirEntry>, bool), HostError> {
        let (mut entries, more) = self.now(path).list(path, max)?;
        entries.retain(|e| e.name != self.hidden);
        Ok((entries, more))
    }
    fn read_range(&self, path: &str, at: u64, len: usize) -> Result<(Vec<u8>, bool), HostError> {
        self.now(path).read_range(path, at, len)
    }
    fn read_text(&self, path: &str) -> Result<String, HostError> {
        self.now(path).read_text(path)
    }
    fn readlink(&self, path: &str) -> Result<String, HostError> {
        self.now(path).readlink(path)
    }
}

fn hiding(name: &'static str, first: FakeHost, then: FakeHost) -> Changing {
    Changing {
        first,
        then,
        path: "/proc",
        left: Cell::new(1),
        hidden: name,
    }
}

fn evidence(got: Outcome) -> String {
    let got = got.expect("not checked");
    assert!(got.len() <= 1);
    got.into_iter().map(|f| f.evidence).collect()
}

#[test]
fn processes_that_agree() {
    let h = host()
        .proc(1, 1, 5)
        .proc(20, 20, 6)
        .file("/sys/fs/cgroup/cgroup.procs", "1\n0\n")
        .file("/sys/fs/cgroup/a.slice/b.service/cgroup.procs", "20\n999\n");
    assert_eq!(evidence(hidden_process(&h)), "");
}

#[test]
fn a_hidden_process() {
    let h = || {
        host()
            .proc(1, 1, 5)
            .proc(66, 66, 6)
            .file("/sys/fs/cgroup/a/cgroup.procs", "1\n66\n")
    };
    assert_eq!(
        evidence(hidden_process(&hiding("66", h(), h()))),
        "PID 66 (n66)"
    );
    // A thread is never listed.
    let h = || {
        host()
            .proc(1, 1, 5)
            .proc(66, 1, 6)
            .file("/sys/fs/cgroup/a/cgroup.procs", "1\n66\n")
    };
    assert_eq!(evidence(hidden_process(&hiding("66", h(), h()))), "");
}

#[test]
fn a_process_that_starts_or_ends_is_not_hidden() {
    let group = |h: FakeHost| h.file("/sys/fs/cgroup/a/cgroup.procs", "1\n66\n");
    let with = |started| group(host().proc(1, 1, 5).proc(66, 66, started));
    let without = || group(host().proc(1, 1, 5));
    // It starts after the first list.
    let h = Changing {
        hidden: "",
        ..hiding("", without(), with(6))
    };
    assert_eq!(evidence(hidden_process(&h)), "");
    // It ends before the second, or its number is a new process by then.
    for later in [without(), with(7)] {
        let h = Changing {
            left: Cell::new(2),
            ..hiding("66", with(6), later)
        };
        assert_eq!(evidence(hidden_process(&h)), "");
    }
}

#[test]
fn nothing_to_compare_is_not_checked() {
    assert!(hidden_process(&host().proc(1, 1, 5)).is_none());
    assert!(hidden_process(&host().file("/sys/fs/cgroup/cgroup.procs", "1\n")).is_none());
    assert!(hidden_module(&host()).is_none());
    let covered = host()
        .file("/proc/modules", "")
        .file("/sys/module/a/initstate", "live\n");
    assert!(hidden_module(&covered).is_none());
    assert!(mount_over_process(&host()).is_none());
}

const MODULES: &str =
    "ext4 1 1 - Live 0x0\nmbcache 1 1 ext4, Live 0x0 (OE)\nnew 1 1 - Loading 0x0\n";

fn modules() -> FakeHost {
    host()
        .file("/proc/modules", MODULES)
        .file("/sys/module/ext4/initstate", "live\n")
        .file("/sys/module/mbcache/initstate", "live\n")
        .file("/sys/module/new/initstate", "coming\n")
        .file("/sys/module/printk/parameters/time", "Y\n")
}

#[test]
fn modules_of_the_two_lists() {
    assert_eq!(evidence(hidden_module(&modules())), "");
    let h = modules().file("/sys/module/evil/initstate", "live\n");
    assert_eq!(
        evidence(hidden_module(&h)),
        "evil: in /sys/module, not in /proc/modules"
    );
    let h = modules().file("/proc/modules", &format!("{MODULES}evil 1 0 - Live 0x0\n"));
    assert_eq!(
        evidence(hidden_module(&h)),
        "evil: in /proc/modules, not in /sys/module"
    );
}

#[test]
fn a_module_that_is_loaded_meanwhile() {
    let loaded = || modules().file("/sys/module/tun/initstate", "live\n");
    let h = Changing {
        path: "/proc/modules",
        ..hiding(
            "",
            loaded(),
            loaded().file("/proc/modules", &format!("{MODULES}tun 1 0 - Live 0x0\n")),
        )
    };
    assert_eq!(evidence(hidden_module(&h)), "");
}

#[test]
fn mounts() {
    let normal = "22 1 0:21 / /proc rw,nosuid - proc proc rw\n\
                  23 22 0:22 / /proc/sys/fs/binfmt_misc rw - autofs systemd-1 rw\n\
                  24 1 0:4 net:[4026] /run/netns/x rw shared:1 - nsfs nsfs rw\n";
    let read = |text: &str| evidence(mount_over_process(&host().file("/proc/1/mountinfo", text)));
    assert_eq!(read(normal), "");
    let over = format!("{normal}99 22 8:1 /tmp/e /proc/7 rw master:1 - ext4 /dev/sda1 rw\n");
    assert_eq!(read(&over), "/proc/7: covered by /tmp/e (ext4)");
    let own = host()
        .error("/proc/1/mountinfo", HostError::PermissionDenied)
        .file("/proc/self/mountinfo", &over);
    assert!(evidence(mount_over_process(&own)).starts_with("/proc/7"));
}

#[test]
fn evidence_is_bounded() {
    let places = (0..30).map(|i| format!("p{i}")).collect();
    let got = finding("x", "", "", "", places);
    assert!(got[0].evidence.ends_with("p19; and 10 more"));
}
