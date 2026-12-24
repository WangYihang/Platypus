//! What the plugins with a method `report` share: commands, the time, and
//! notes about what they could not find out.

use collector::host::{ExecOutput, Host, HostError};
use collector::text::clean;
use serde::Serialize;
use std::collections::BTreeSet;

#[cfg(target_arch = "wasm32")]
pub mod wasm;

/// Runs a program of the manifest. A trait, so that tests can answer.
pub trait Commands {
    fn exec(&self, command: &str, args: &[&str]) -> Result<ExecOutput, HostError>;
}

/// Runs a command line of the manifest by its name. A trait, so that tests can
/// answer.
pub trait FixedCommands {
    fn command(&self, name: &str) -> Result<ExecOutput, HostError>;
}

/// run asks the first of the paths that exists.
pub fn run(
    commands: &dyn Commands,
    paths: &[&str],
    args: &[&str],
) -> Result<ExecOutput, HostError> {
    for path in paths {
        match commands.exec(path, args) {
            Err(HostError::NotFound) => {}
            answer => return answer,
        }
    }
    Err(HostError::NotFound)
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

/// processes are the names of all that runs, also in containers.
pub fn processes(host: &dyn Host) -> BTreeSet<String> {
    let entries = host.list("/proc", 100_000).map(|(entries, _)| entries);
    entries
        .unwrap_or_default()
        .iter()
        .filter(|e| e.name.bytes().all(|b| b.is_ascii_digit()))
        .filter_map(|e| host.read_text(&format!("/proc/{}/comm", e.name)).ok())
        .map(|name| name.trim().to_string())
        .collect()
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
    fn a_few_errors_are_not_none() {
        assert_eq!(
            (percent(1, 3_000), percent(0, 0), percent(1, 2)),
            (0.03, 0.0, 50.0)
        );
    }
}
