//! The answer of `report`, put together from all databases.

use crate::{mysql, postgresql, redis};
use collector::host::{Host, HostError};
use collector::text::clean;
use report::{note, percent, processes, FixedCommands, Note};
use serde::Serialize;

/// The largest databases of one server.
const MAX_SIZES: usize = 100;

#[derive(Serialize, Debug, PartialEq)]
pub struct Server {
    pub level: &'static str,
    pub server: &'static str,
    pub version: String,
    pub address: String,
    pub role: &'static str,
    pub connections: u64,
    pub max_connections: u64,
    pub connections_percent: f64,
}

#[derive(Serialize, Debug, PartialEq)]
pub struct Replication {
    pub level: &'static str,
    pub server: &'static str,
    pub address: String,
    /// The replica as its primary knows it, or `this_server`.
    pub replica: String,
    pub state: String,
    pub delay_seconds: Option<u64>,
    pub delay_bytes: Option<u64>,
}

#[derive(Serialize, Debug, PartialEq)]
pub struct Size {
    pub server: &'static str,
    pub address: String,
    pub name: String,
    pub size_bytes: u64,
}

#[derive(Serialize, Default, Debug)]
pub struct Summary {
    pub servers: Vec<Server>,
    pub replication: Vec<Replication>,
    pub sizes: Vec<Size>,
    pub notes: Vec<Note>,
}

impl Summary {
    pub fn add_sizes(
        &mut self,
        server: &'static str,
        address: &str,
        mut sizes: Vec<(String, u64)>,
    ) {
        sizes.sort_by(|a, b| b.1.cmp(&a.1).then_with(|| a.0.cmp(&b.0)));
        if sizes.len() > MAX_SIZES {
            sizes.truncate(MAX_SIZES);
            self.notes.push(note(address, "list_cut"));
        }
        self.sizes
            .extend(sizes.into_iter().map(|(name, size_bytes)| Size {
                server,
                address: address.into(),
                name: clean(&name, 100),
                size_bytes,
            }));
    }
}

pub fn summary(host: &dyn Host, commands: &dyn FixedCommands) -> Summary {
    let mut out = Summary::default();
    let running = processes(host);
    let runs = |names: &[&str]| names.iter().any(|n| running.contains(*n));
    if runs(&["postgres"]) {
        postgresql::ask(host, commands, &mut out);
    }
    if runs(&["mysqld", "mariadbd"]) {
        mysql::ask(commands, &mut out);
    }
    if runs(&["redis-server", "valkey-server"]) {
        redis::ask(commands, &mut out);
    }
    if out.servers.is_empty() && out.notes.is_empty() {
        out.notes
            .push(note("PostgreSQL, MySQL, MariaDB, Redis", "none_running"));
    }
    out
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

pub fn server(
    name: &'static str,
    version: &str,
    address: &str,
    replica: bool,
    connections: u64,
    max: u64,
) -> Server {
    let share = percent(connections, max);
    Server {
        level: level(share, 80.0, 95.0),
        server: name,
        version: clean(version, 60),
        address: address.into(),
        role: if replica { "replica" } else { "primary" },
        connections,
        max_connections: max,
        connections_percent: share,
    }
}

pub fn level(value: f64, warning: f64, critical: f64) -> &'static str {
    match value {
        v if v >= critical => "critical",
        v if v >= warning => "warning",
        _ => "ok",
    }
}

/// delayed is the level of a replica that runs.
pub fn delayed(seconds: Option<u64>) -> &'static str {
    level(seconds.unwrap_or(0) as f64, 60.0, 600.0)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::testing::{host, Programs};

    #[test]
    fn asks_nothing_when_nothing_runs() {
        let out = summary(&host(&["nginx"]), &Programs::default());
        assert_eq!(
            out.notes,
            [note("PostgreSQL, MySQL, MariaDB, Redis", "none_running")]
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

    #[test]
    fn levels_begin_at_their_limits() {
        let of = |n| server("redis", "7", "a", false, n, 100).level;
        assert_eq!([of(79), of(80), of(95)], ["ok", "warning", "critical"]);
        assert_eq!(
            [delayed(None), delayed(Some(60)), delayed(Some(600))],
            ["ok", "warning", "critical"]
        );
    }
}
