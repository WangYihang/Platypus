use super::*;

struct One(ExecOutput);

impl Runner for One {
    fn run(&self, _: &Command) -> Result<ExecOutput, String> {
        Ok(self.0.clone())
    }
    fn shell(&self, _: &str) -> Option<String> {
        None
    }
}

fn said(backend: Backend, exit_code: i32, stdout: &str, stderr: &str) -> Changed {
    let out = ExecOutput {
        exit_code,
        stdout: stdout.into(),
        stderr: stderr.into(),
        ..Default::default()
    };
    changed(&One(out), backend)
}

// Lines as the package managers of Debian 12, Rocky Linux 9, Arch and Alpine
// 3.22 printed them after a program was changed.
#[test]
fn only_the_content_of_programs_counts() {
    let dpkg = "??5??????   /bin/tar\n??5?????? c /etc/motd\nmissing     /usr/bin/xargs\n\
                ??5??????   /usr/share/doc/tar/NEWS.gz\n?????????   /usr/bin/sudo\n";
    let rpm = ".M.......    /\nS.5....T.    /usr/bin/tar\nS.5....T.  c /etc/motd\n\
               .M?......    /usr/bin/sudo\nmissing     /root/bin (Permission denied)\n\
               S.5......  g /usr/lib/sysimage/rpm/x\n.......T.    /usr/lib64/libc.so.6\n";
    let warnings = "warning: coreutils: /usr/bin/sort (Size mismatch)\n\
                    warning: coreutils: /usr/bin/sort (SHA256 checksum mismatch)\n\
                    warning: audit: /etc/libaudit.conf (failed to calculate SHA256 checksum)\n\
                    warning: dbus: /usr/lib/dbus-daemon-launch-helper (failed to calculate SHA256 checksum)\n\
                    warning: findutils: /usr/bin/xargs (No such file or directory)\n";
    let backup = "backup file: filesystem: /etc/group (SHA256 checksum mismatch)\n";
    for (got, file, not_read) in [
        (said(Backend::Apt, 0, dpkg, ""), "/bin/tar", 1),
        (said(Backend::Dnf, 1, rpm, ""), "/usr/bin/tar", 1),
        (
            said(Backend::Pacman, 1, backup, warnings),
            "/usr/bin/sort",
            1,
        ),
        (
            said(Backend::Apk, 0, "U bin/busybox\nA lib/x\n", ""),
            "/bin/busybox",
            0,
        ),
    ] {
        assert_eq!(got.files, [file], "{got:?}");
        assert_eq!((got.files_total, got.not_read), (1, not_read), "{got:?}");
        assert_eq!(got.unknown, "");
    }
}

/// A package manager that needs so many ms.
struct Slow(u32);

impl Runner for Slow {
    fn run(&self, command: &Command) -> Result<ExecOutput, String> {
        let exit_code = if command.timeout_ms < self.0 { -1 } else { 0 };
        Ok(ExecOutput {
            exit_code,
            ..Default::default()
        })
    }
    fn shell(&self, _: &str) -> Option<String> {
        None
    }
}

#[test]
fn a_slow_package_manager_has_minutes_and_ends_before_the_call() {
    let unknown = |ms| changed(&Slow(ms), Backend::Apt).unknown;
    assert_eq!(unknown(230_000), "");
    assert_eq!(unknown(250_000), "the check took too long");
    let manifest = include_str!("../plugin.yaml");
    let (_, limit) = manifest.split_once("max_invocation_ms: ").unwrap();
    let limit: u32 = limit.lines().next().unwrap().parse().unwrap();
    assert!(limit >= TIMEOUT_MS + 20_000, "{limit}");
}

#[test]
fn a_failure_is_not_known_and_not_unchanged() {
    let broken = said(
        Backend::Dnf,
        1,
        "",
        "error: cannot open Packages database\n",
    );
    assert_eq!(
        broken.unknown,
        "exit code 1: error: cannot open Packages database"
    );
    assert_eq!(
        said(Backend::Apt, 2, "??5??????   /bin/tar\n", "dpkg: error")
            .files
            .len(),
        0
    );
    let cut = ExecOutput {
        stdout: "??5??????   /bin/tar\n".into(),
        stdout_truncated: true,
        ..Default::default()
    };
    let cut = changed(&One(cut), Backend::Apt);
    assert!(!cut.unknown.is_empty() && cut.files.is_empty());
}

#[test]
fn all_are_counted_and_the_first_are_listed() {
    let many: String = (0..500)
        .map(|i| format!("??5??????   /usr/lib/{i}.so\n"))
        .collect();
    let got = said(Backend::Apt, 0, &many, "");
    assert_eq!((got.files.len(), got.files_total), (MAX_FILES, 500));
}
