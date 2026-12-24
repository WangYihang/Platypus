//! What the package manager says about files of the configuration, so that a
//! change by an update can be told from one by hand (#466).
//!
//! Whoever changes a file as root can change the package database too: it
//! sorts out what is harmless, and proves nothing.

use crate::changed::failed;
use crate::pending::{Command, Runner, ENV};
use crate::Backend;
use serde::{Deserialize, Serialize};
use std::collections::BTreeSet;

#[derive(Deserialize, Default)]
pub struct ChecksumsRequest {
    /// The files that are asked about.
    pub paths: BTreeSet<String>,
}

/// A file as its package delivers it. What is missing is not known.
#[derive(Serialize, Debug, Default, Clone, PartialEq)]
pub struct Delivered {
    pub path: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub package: String,
    /// The hex of a SHA-256 or an MD5.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub sum: String,
    /// The package manager compared it itself: the file is as delivered.
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    pub same: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub mode: Option<u32>,
    /// It belongs to the user and the group root.
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    pub root: bool,
}

#[derive(Serialize, Debug, Default, Clone, PartialEq)]
pub struct Checksums {
    pub manager: &'static str,
    /// Why it is not known; then there are no files in the reply.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub unknown: String,
    pub files: Vec<Delivered>,
}

const fn command(path: &'static str, args: &'static [&'static str]) -> Command<'static> {
    Command {
        path,
        args,
        env: ENV,
        timeout_ms: 30_000,
    }
}

const DPKG: Command = command(
    "/usr/bin/dpkg-query",
    &["-W", "-f", "=${Package}\\n${Conffiles}\\n"],
);
const RPM: Command = command(
    "/usr/bin/rpm",
    &["-qa", "--configfiles", "--dump", "--qf", "=%{NAME}\\n"],
);
const PACMAN: Command = command("/usr/bin/pacman", &["-Qii"]);
const APK: Command = command(
    "/sbin/apk",
    &["--no-network", "audit", "--check-permissions", "/etc"],
);

type Parse = fn(&str, &BTreeSet<String>) -> Vec<Delivered>;

pub fn checksums(host: &dyn Runner, backend: Backend, paths: &BTreeSet<String>) -> Checksums {
    let mut out = Checksums {
        manager: backend.name(),
        ..Default::default()
    };
    let (command, parse): (_, Parse) = match backend {
        Backend::Apt => (&DPKG, dpkg),
        Backend::Dnf | Backend::Yum | Backend::Zypper => (&RPM, rpm),
        Backend::Pacman => (&PACMAN, pacman),
        Backend::Apk => (&APK, apk),
    };
    match host.run(command) {
        Ok(got) => match failed(&got, 0) {
            Some(why) => out.unknown = why,
            None => out.files = parse(&got.stdout, paths),
        },
        Err(why) => out.unknown = why,
    }
    out
}

/// sectioned gives the lines of each package, which "=name" comes before.
fn sectioned<'a>(
    text: &'a str,
    read: impl Fn(Vec<&'a str>) -> Option<Delivered>,
    wanted: &BTreeSet<String>,
) -> Vec<Delivered> {
    let mut package = "";
    let mut out = Vec::new();
    for line in text.lines() {
        if let Some(name) = line.strip_prefix('=') {
            package = name;
            continue;
        }
        let file = read(line.split_whitespace().collect());
        if let Some(mut file) = file.filter(|f| wanted.contains(&f.path)) {
            file.package = package.to_string();
            out.push(file);
        }
    }
    out
}

fn is_sum(s: &str) -> bool {
    matches!(s.len(), 32 | 64)
        && s.bytes().all(|b| b.is_ascii_hexdigit())
        && s.bytes().any(|b| b != b'0')
}

/// dpkg reads " /etc/motd 72d4...": the MD5 of a file, and "obsolete" when the
/// package no longer has it.
fn dpkg(text: &str, wanted: &BTreeSet<String>) -> Vec<Delivered> {
    let read = |fields: Vec<&str>| match fields[..] {
        [path, sum] if is_sum(sum) => Some(Delivered {
            path: path.to_string(),
            sum: sum.to_string(),
            ..Default::default()
        }),
        _ => None,
    };
    sectioned(text, read, wanted)
}

/// rpm reads "path size mtime digest mode owner group ...".
fn rpm(text: &str, wanted: &BTreeSet<String>) -> Vec<Delivered> {
    let read = |fields: Vec<&str>| match fields[..] {
        [path, _, _, sum, mode, owner, group, ..] if is_sum(sum) => Some(Delivered {
            path: path.to_string(),
            sum: sum.to_string(),
            mode: u32::from_str_radix(mode, 8).ok().map(|m| m & 0o7777),
            root: (owner, group) == ("root", "root"),
            ..Default::default()
        }),
        _ => None,
    };
    sectioned(text, read, wanted)
}

/// pacman reads "Backup Files : /etc/a [unmodified]" and the lines after it.
fn pacman(text: &str, wanted: &BTreeSet<String>) -> Vec<Delivered> {
    let mut package = "";
    let mut out = Vec::new();
    for line in text.lines() {
        if let Some(name) = line.strip_prefix("Name ") {
            package = name.trim_start_matches([' ', ':']);
        }
        let value = line.strip_prefix("Backup Files").unwrap_or(line);
        let value = value.trim_start_matches([' ', ':']);
        let path = value.strip_suffix(" [unmodified]").unwrap_or_default();
        if wanted.contains(path) {
            out.push(Delivered {
                path: path.to_string(),
                package: package.to_string(),
                same: true,
                ..Default::default()
            });
        }
    }
    out
}

/// apk lists what differs below /etc in content, owner or mode, and what no
/// package has. The others are as delivered.
fn apk(text: &str, wanted: &BTreeSet<String>) -> Vec<Delivered> {
    let differs: Vec<&str> = text
        .lines()
        .filter_map(|l| l.split_once(' '))
        .map(|(_, path)| path)
        .collect();
    let listed = |path: &str| {
        let of = |d: &&str| *d == path || (d.ends_with('/') && path.starts_with(*d));
        differs.iter().any(of)
    };
    let below = wanted.iter().filter(|p| p.starts_with("/etc/"));
    let same = below.filter(|p| !listed(&p[1..]));
    same.map(|path| Delivered {
        path: path.clone(),
        same: true,
        ..Default::default()
    })
    .collect()
}

#[cfg(test)]
mod tests {
    use super::*;
    use collector::host::ExecOutput;

    struct Says(&'static str, i32);

    impl Runner for Says {
        fn run(&self, _: &Command) -> Result<ExecOutput, String> {
            Ok(ExecOutput {
                exit_code: self.1,
                stdout: self.0.into(),
                ..Default::default()
            })
        }
        fn shell(&self, _: &str) -> Option<String> {
            None
        }
    }

    fn ask(backend: Backend, says: &'static str, paths: &[&str]) -> Vec<Delivered> {
        let paths = paths.iter().map(|p| p.to_string()).collect();
        checksums(&Says(says, 0), backend, &paths).files
    }

    // As Debian 13, Rocky Linux 9, Arch and Alpine 3.22 print it.
    #[test]
    fn what_the_package_managers_say() {
        let got = ask(
            Backend::Apt,
            "=adduser\n /etc/adduser.conf 4869da5f5f508dfbc341342a272c36c8\n=bash\n\
             \x20/etc/bash.bashrc 72d453119aaa1e96c7c8a7a8fedcf582\n\
             \x20/etc/old 72d453119aaa1e96c7c8a7a8fedcf582 obsolete\n /etc/new newconffile\n",
            &["/etc/bash.bashrc", "/etc/old", "/etc/new"],
        );
        assert_eq!(got.len(), 1);
        assert_eq!(got[0].package, "bash");
        assert_eq!(got[0].sum, "72d453119aaa1e96c7c8a7a8fedcf582");

        let sum = "bb091ed0ed1cbf1cd40cd3da60a4a994e2246c551ab086e96f43fefca197f75e";
        let got = ask(
            Backend::Dnf,
            "=setup\n(contains no files)\n/etc/bashrc 2658 1712520949 \
             bb091ed0ed1cbf1cd40cd3da60a4a994e2246c551ab086e96f43fefca197f75e \
             0100644 root root 1 0 0 X\n/etc/x 0 1 0000000000000000000000000000000000000000000000000000000000000000 0100644 root root 1 0 0 X\n",
            &["/etc/bashrc", "/etc/x"],
        );
        let want = Delivered {
            path: "/etc/bashrc".into(),
            package: "setup".into(),
            sum: sum.into(),
            mode: Some(0o644),
            root: true,
            ..Default::default()
        };
        assert_eq!(got, [want]);

        let got = ask(
            Backend::Pacman,
            "Name            : audit\nVersion         : 4.2.2-1\n\
             Backup Files    : /etc/libaudit.conf [unmodified]\n\
             \x20                 /etc/audit/auditd.conf [modified]\n\
             \x20                 /etc/audit/audit-stop.rules [unmodified]\n",
            &[
                "/etc/libaudit.conf",
                "/etc/audit/auditd.conf",
                "/etc/audit/audit-stop.rules",
            ],
        );
        let got: Vec<_> = got
            .iter()
            .map(|f| (f.path.as_str(), f.package.as_str(), f.same))
            .collect();
        assert_eq!(
            got,
            [
                ("/etc/libaudit.conf", "audit", true),
                ("/etc/audit/audit-stop.rules", "audit", true)
            ]
        );

        let got = ask(
            Backend::Apk,
            "M etc/profile\nU etc/hosts\nA etc/new\nA etc/more/\n",
            &[
                "/etc/profile",
                "/etc/hosts",
                "/etc/new",
                "/etc/more/x",
                "/etc/passwd",
                "/root/.profile",
            ],
        );
        assert_eq!(got.len(), 1);
        assert!(got[0].path == "/etc/passwd" && got[0].same);
    }

    #[test]
    fn a_failure_says_nothing_about_files() {
        let paths = BTreeSet::from(["/etc/hosts".to_string()]);
        let got = checksums(&Says("A etc/x\n", 1), Backend::Apk, &paths);
        assert!(got.files.is_empty() && got.unknown.starts_with("exit code 1"));
    }
}
