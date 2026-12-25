//! Programs and libraries that differ from what their package installed.
//!
//! The package manager reads every installed file for it, so it takes long and
//! is only done when asked for. Whoever changes a program as root can change
//! the package database too: that nothing differs proves nothing.

use crate::pending::{Command, Runner, ENV};
use crate::Backend;
use collector::host::ExecOutput;
use serde::Serialize;

pub const MAX_FILES: usize = 200;
const MAX_PATH: usize = 1000;
/// Below max_invocation_ms, so a command that takes too long gets an answer.
/// 83 seconds were measured on a desktop.
const TIMEOUT_MS: u32 = 240_000;

#[derive(Serialize, Debug, Default, Clone, PartialEq)]
pub struct Changed {
    pub manager: &'static str,
    /// Why it is not known; then there are no files in the reply.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub unknown: String,
    /// The first ones whose content differs.
    pub files: Vec<String>,
    pub files_total: usize,
    /// Programs and libraries that this user may not read, so nobody knows.
    pub not_read: usize,
}

const fn verify(path: &'static str, args: &'static [&'static str]) -> Command<'static> {
    Command {
        path,
        args,
        env: ENV,
        timeout_ms: TIMEOUT_MS,
    }
}

const DPKG: Command = verify("/usr/bin/dpkg", &["--verify"]);
// Scripts of packages can check too; they are not run.
const RPM: Command = verify(
    "/usr/bin/rpm",
    &[
        "-Va",
        "--nodeps",
        "--noscripts",
        "--nomtime",
        "--nomode",
        "--nouser",
        "--nogroup",
    ],
);
const PACMAN: Command = verify("/usr/bin/pacman", &["-Qkk"]);
const APK: Command = verify("/sbin/apk", &["--no-network", "audit", "--system"]);

/// What is said about one file.
#[derive(Debug, PartialEq)]
enum Verdict<'a> {
    Differs(&'a str),
    NotRead(&'a str),
}
use Verdict::*;

pub fn changed(host: &dyn Runner, backend: Backend) -> Changed {
    let mut out = Changed {
        manager: backend.name(),
        ..Default::default()
    };
    let (command, parse, differ): (_, fn(&str) -> Option<Verdict>, i32) = match backend {
        Backend::Apt => (&DPKG, flags, 0),
        Backend::Dnf | Backend::Yum | Backend::Zypper => (&RPM, flags, 1),
        Backend::Pacman => (&PACMAN, pacman, 1),
        Backend::Apk => (&APK, apk, 0),
    };
    let got = match host.run(command) {
        Ok(got) => got,
        Err(why) => {
            out.unknown = why;
            return out;
        }
    };
    if let Some(why) = failed(&got, differ) {
        out.unknown = why;
        return out;
    }
    // pacman says it on stderr.
    for verdict in got
        .stdout
        .lines()
        .chain(got.stderr.lines())
        .filter_map(parse)
    {
        match verdict {
            Differs(path) if is_program(path) => {
                out.files_total += 1;
                if out.files.len() < MAX_FILES {
                    let path = format!("/{}", path.trim_start_matches('/'));
                    out.files.push(collector::text::clean(&path, MAX_PATH));
                }
            }
            NotRead(path) if is_program(path) => out.not_read += 1,
            _ => {}
        }
    }
    out
}

/// failed says why an answer cannot be relied on. A part of it is not one.
pub fn failed(got: &ExecOutput, differ: i32) -> Option<String> {
    if got.stdout_truncated || got.stderr_truncated {
        return Some("the package manager printed too much".into());
    }
    let silent = got.stdout.trim().is_empty();
    if got.exit_code == 0 || (got.exit_code == differ && !silent) {
        return None;
    }
    if got.exit_code < 0 {
        return Some("the check took too long".into());
    }
    let said = got.stderr.lines().next().unwrap_or_default();
    let said = collector::text::clean(said, 200);
    Some(format!("exit code {}: {said}", got.exit_code))
}

/// flags reads "S.5....T.  c /etc/motd" of rpm and "??5??????   /bin/tar" of
/// dpkg. The third is the checksum. A letter before the path marks what may
/// differ: configuration, documentation and files made at run time.
fn flags(line: &str) -> Option<Verdict<'_>> {
    let (flags, rest) = line.split_once(' ')?;
    let path = rest.trim_start();
    if !path.starts_with('/') || flags == "missing" {
        return None;
    }
    match flags.as_bytes().get(2)? {
        b'5' => Some(Differs(path)),
        b'?' => Some(NotRead(path)),
        _ => None,
    }
}

/// pacman reads "warning: tar: /usr/bin/tar (SHA256 checksum mismatch)".
/// Configuration is a "backup file".
fn pacman(line: &str) -> Option<Verdict<'_>> {
    let (_, file) = line.strip_prefix("warning: ")?.split_once(": ")?;
    let (path, why) = file.strip_suffix(')')?.rsplit_once(" (")?;
    if why.ends_with("checksum mismatch") {
        return Some(Differs(path));
    }
    why.starts_with("failed to calculate")
        .then_some(NotRead(path))
}

/// apk reads "U bin/busybox", without the first /. "e" is for one that could not be read.
fn apk(line: &str) -> Option<Verdict<'_>> {
    match line.split_once(' ')? {
        ("U", path) => Some(Differs(path)),
        ("e", path) => Some(NotRead(path)),
        _ => None,
    }
}

/// is_program is true below the directories of programs and libraries, also
/// for the data that is there.
fn is_program(path: &str) -> bool {
    let path = path.trim_start_matches('/');
    let path = path.strip_prefix("usr/").unwrap_or(path);
    let path = path.strip_prefix("local/").unwrap_or(path);
    let top = path.split('/').next().unwrap_or_default();
    matches!(top, "bin" | "sbin" | "opt" | "boot") || top.starts_with("lib")
}

#[cfg(test)]
#[path = "changed_test.rs"]
mod tests;
