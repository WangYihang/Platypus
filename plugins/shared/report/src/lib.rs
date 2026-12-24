//! What the plugins with a method `report` share: commands, the time, and
//! notes about what they could not find out.

use collector::host::{ExecOutput, Host, HostError};
use collector::text::clean;
use serde::Serialize;
use std::collections::BTreeSet;

#[cfg(target_arch = "wasm32")]
pub mod wasm;

/// Runs a command line of the manifest by its name. A trait, so that tests can
/// answer.
pub trait FixedCommands {
    fn command(&self, name: &str) -> Result<ExecOutput, HostError>;
}

/// not_run is why the agent did not start a command.
pub fn not_run(e: &HostError) -> &'static str {
    match e {
        HostError::NotFound => "no_client",
        HostError::OutOfScope => "not_granted",
        HostError::Other(why) if why.contains("cannot_switch_user") => "needs_root",
        HostError::Other(why) if why.contains("unsafe_program") => "unsafe_client",
        _ => "no_answer",
    }
}

/// now is the time in Unix seconds, or None: WebAssembly has no clock.
pub fn now(host: &dyn Host) -> Option<i64> {
    let stat = host.read_text("/proc/stat").ok()?;
    let booted: i64 = stat
        .lines()
        .find_map(|l| l.strip_prefix("btime ")?.trim().parse().ok())?;
    let uptime = host.read_text("/proc/uptime").ok()?;
    let up: f64 = uptime.split_whitespace().next()?.parse().ok()?;
    Some(booted + up as i64)
}

/// What runs, also in containers.
#[derive(Default)]
pub struct Processes {
    names: BTreeSet<String>,
    /// Why there may be more than names.
    pub hidden: Option<&'static str>,
}

impl Processes {
    /// None: none of them was seen, but not all could be looked at.
    pub fn runs(&self, any: &[&str]) -> Option<bool> {
        match any.iter().any(|n| self.names.contains(*n)) {
            false if self.hidden.is_some() => None,
            seen => Some(seen),
        }
    }
}

pub fn processes(host: &dyn Host) -> Processes {
    let hidden = |e: &HostError| match e {
        HostError::OutOfScope => "processes_not_granted",
        _ => "processes_hidden",
    };
    let mut out = Processes::default();
    let entries = match host.list("/proc", 100_000) {
        Ok((entries, _)) => entries,
        Err(e) => {
            out.hidden = Some(hidden(&e));
            return out;
        }
    };
    // Every host has a process 1. Mounted with hidepid, /proc leaves out those
    // of other users.
    if !entries.iter().any(|e| e.name == "1") {
        out.hidden = Some("processes_hidden");
    }
    for e in entries {
        if !e.name.bytes().all(|b| b.is_ascii_digit()) {
            continue;
        }
        match host.read_text(&format!("/proc/{}/comm", e.name)) {
            Ok(name) => {
                out.names.insert(name.trim().to_string());
            }
            Err(e @ (HostError::OutOfScope | HostError::PermissionDenied)) => {
                out.hidden = Some(hidden(&e));
            }
            Err(_) => {} // it ended meanwhile
        }
    }
    out
}

/// Something that is not known, and why. The web UI has words for the code.
#[derive(Serialize, Debug, PartialEq, Clone)]
pub struct Note {
    pub about: String,
    pub note: &'static str,
}

pub fn note(about: &str, note: &'static str) -> Note {
    Note {
        about: clean(about, 300),
        note,
    }
}

/// read_note is the note about a file that cannot be read.
pub fn read_note(path: &str, e: &HostError) -> Note {
    note(path, e.code())
}

/// percent has two places, so that a few errors among many are not 0.
pub fn percent(part: u64, of: u64) -> f64 {
    match of {
        0 => 0.0,
        _ => (part as f64 * 10_000.0 / of as f64).round() / 100.0,
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use collector::fake::FakeHost;

    #[test]
    fn the_time_is_that_of_the_boot_and_what_passed() {
        let host = FakeHost::new(|_| true)
            .file("/proc/stat", "cpu 1\nbtime 1700000000\n")
            .file("/proc/uptime", "60.52 100.1\n");
        assert_eq!(now(&host), Some(1_700_000_060));
        assert_eq!(now(&FakeHost::new(|_| true)), None);
    }

    #[test]
    fn what_was_not_seen_may_run() {
        let host = |scope| {
            FakeHost::new(scope)
                .file("/proc/1/comm", "init\n")
                .file("/proc/2/comm", "redis\n")
        };
        let of = |host: FakeHost| {
            let all = processes(&host);
            (all.runs(&["redis"]), all.runs(&["nginx"]), all.hidden)
        };
        assert_eq!(of(host(|_| true)), (Some(true), Some(false), None));
        assert_eq!(
            of(host(|_| false)),
            (None, None, Some("processes_not_granted"))
        );
        let hidden = (Some(true), None, Some("processes_hidden"));
        let refused = host(|_| true).error("/proc/1/comm", HostError::PermissionDenied);
        let left_out = FakeHost::new(|_| true).file("/proc/2/comm", "redis\n");
        assert_eq!([of(refused), of(left_out)], [hidden, hidden]);
        let ended = host(|_| true).error("/proc/1/comm", HostError::NotFound);
        assert_eq!(of(ended).2, None);
    }

    #[test]
    fn a_few_errors_are_not_none() {
        assert_eq!(
            (percent(1, 3_000), percent(0, 0), percent(1, 2)),
            (0.03, 0.0, 50.0)
        );
    }

    #[test]
    fn says_why_a_command_did_not_run() {
        let of = |raw: &str| not_run(&HostError::classify(raw));
        assert_eq!(
            [
                of("/usr/bin/psql: psql: open psql: no such file or directory"),
                of("capability_denied: commands"),
                of("cannot_switch_user: the agent does not run as root"),
                of("/usr/bin/psql: usr: unsafe_program: others than root may write there"),
                of("command: fork/exec: input/output error"),
            ],
            [
                "no_client",
                "not_granted",
                "needs_root",
                "unsafe_client",
                "no_answer"
            ]
        );
    }
}
