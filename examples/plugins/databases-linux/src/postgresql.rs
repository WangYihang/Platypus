//! PostgreSQL: one question over each socket, as the system user postgres,
//! which PostgreSQL lets in by itself (`peer`). The question is in plugin.yaml.

use crate::summary::{delayed, not_run, server, Replication, Summary};
use collector::host::Host;
use collector::text::clean;
use report::{note, FixedCommands};
use serde::Deserialize;

const NAME: &str = "postgresql";
/// Not /tmp: anybody could put a socket there and answer.
const SOCKETS: &str = "/run/postgresql";
/// The command in the manifest names it.
const PORT: u16 = 5432;

#[derive(Deserialize)]
struct State {
    version: String,
    max: u64,
    connections: u64,
    replica: bool,
    receiving: bool,
    delay: Option<u64>,
    replicas: Vec<Replica>,
}

#[derive(Deserialize)]
struct Replica {
    name: String,
    state: Option<String>,
    delay: Option<u64>,
    bytes: Option<u64>,
}

pub fn ask(host: &dyn Host, commands: &dyn FixedCommands, out: &mut Summary) {
    let entries = host.list(SOCKETS, 1000).map(|(e, _)| e).unwrap_or_default();
    let mut ports: Vec<u16> = entries
        .iter()
        .filter_map(|e| e.name.strip_prefix(".s.PGSQL.")?.parse().ok())
        .collect();
    ports.sort_unstable();
    if ports.is_empty() {
        out.notes.push(note("PostgreSQL", "no_socket"));
    }
    for port in ports {
        let address = format!("{SOCKETS}:{port}");
        let answer = if port == PORT {
            one(commands, &address, out)
        } else {
            Err("other_port")
        };
        if let Err(code) = answer {
            out.notes.push(note(&format!("PostgreSQL {address}"), code));
        }
    }
}

fn one(commands: &dyn FixedCommands, address: &str, out: &mut Summary) -> Result<(), &'static str> {
    let answer = commands.command("postgresql").map_err(|e| not_run(&e))?;
    let mut lines = answer.stdout.lines();
    let state: State = lines
        .next()
        .and_then(|l| serde_json::from_str(l).ok())
        .ok_or_else(|| refused(&answer.stderr))?;
    out.servers.push(server(
        NAME,
        &state.version,
        address,
        state.replica,
        state.connections,
        state.max,
    ));
    let row = |level, replica: &str, state: &str, delay_seconds, delay_bytes| Replication {
        level,
        server: NAME,
        address: address.into(),
        replica: clean(replica, 200),
        state: clean(state, 40),
        delay_seconds,
        delay_bytes,
    };
    if state.replica {
        let (at_least, said) = if state.receiving {
            ("ok", "streaming")
        } else {
            ("warning", "not_receiving")
        };
        let level = match delayed(state.delay) {
            "ok" => at_least,
            worse => worse,
        };
        out.replication
            .push(row(level, "this_server", said, state.delay, None));
    }
    for r in &state.replicas {
        out.replication.push(row(
            delayed(r.delay),
            &r.name,
            r.state.as_deref().unwrap_or(""),
            r.delay,
            r.bytes,
        ));
    }
    match lines
        .next()
        .and_then(|l| serde_json::from_str::<std::collections::BTreeMap<String, u64>>(l).ok())
    {
        Some(sizes) => out.add_sizes(NAME, address, sizes.into_iter().collect()),
        None => out
            .notes
            .push(note(&format!("PostgreSQL {address}"), "no_sizes")),
    }
    Ok(())
}

fn refused(stderr: &str) -> &'static str {
    let no_access = [
        "authentication failed",
        "no password supplied",
        "no pg_hba.conf entry",
        "does not exist",
    ];
    if no_access.iter().any(|s| stderr.contains(s)) {
        "no_access"
    } else {
        "no_answer"
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::summary::summary;
    use crate::testing::{host, Programs};

    fn with_socket() -> collector::fake::FakeHost {
        host(&["postgres"])
            .file("/run/postgresql/.s.PGSQL.5432", "")
            .file("/run/postgresql/.s.PGSQL.5432.lock", "")
    }

    #[test]
    fn a_primary_with_a_replica_that_is_behind() {
        let answer = r#"{"version":"17.2","max":100,"connections":81,"replica":false,"receiving":false,"delay":null,"replicas":[{"name":"10.0.0.2 walreceiver","state":"streaming","delay":75,"bytes":4096}]}
{"postgres":7000,"shop":90000}
"#;
        let programs = Programs::new(&[("postgresql", 0, answer, "")]);
        let out = summary(&with_socket(), &programs);
        let s = &out.servers[0];
        assert_eq!(
            (s.level, s.role, s.address.as_str(), s.connections_percent),
            ("warning", "primary", "/run/postgresql:5432", 81.0)
        );
        let r = &out.replication[0];
        assert_eq!(
            (r.level, r.replica.as_str(), r.delay_seconds, r.delay_bytes),
            ("warning", "10.0.0.2 walreceiver", Some(75), Some(4096))
        );
        assert_eq!(
            out.sizes
                .iter()
                .map(|s| (s.name.as_str(), s.size_bytes))
                .collect::<Vec<_>>(),
            [("shop", 90000), ("postgres", 7000)]
        );
        assert!(out.notes.is_empty());
    }

    #[test]
    fn a_replica_without_its_primary() {
        let answer = r#"{"version":"13.1","max":100,"connections":0,"replica":true,"receiving":false,"delay":30,"replicas":[]}"#;
        let out = summary(
            &with_socket(),
            &Programs::new(&[(
                "postgresql",
                1,
                answer,
                "ERROR:  canceling statement due to statement timeout",
            )]),
        );
        assert_eq!(
            (out.replication[0].level, out.replication[0].state.as_str()),
            ("warning", "not_receiving")
        );
        assert_eq!(
            out.notes,
            [note("PostgreSQL /run/postgresql:5432", "no_sizes")]
        );
    }

    #[test]
    fn says_why_there_is_no_answer_without_the_text() {
        let sql = "FATAL:  Peer authentication failed for user \"postgres\"";
        for (answers, code) in [
            (vec![("postgresql", 2, "", sql)], "no_access"),
            (
                vec![("postgresql", 2, "", "could not connect")],
                "no_answer",
            ),
            (vec![], "no_client"),
        ] {
            let out = summary(&with_socket(), &Programs::new(&answers));
            assert_eq!(out.notes, [note("PostgreSQL /run/postgresql:5432", code)]);
        }
        assert_eq!(
            summary(&host(&["postgres"]), &Programs::default()).notes,
            [note("PostgreSQL", "no_socket")]
        );
    }

    /// Clients before 15 find ~/.pgpass without HOME.
    #[test]
    fn no_password_file_is_read() {
        assert!(include_str!("../plugin.yaml").contains(" passfile=/dev/null\n"));
    }

    /// Its command names one port, and what is not asked is said.
    #[test]
    fn another_server_is_only_named() {
        let host = host(&["postgres"]).file("/run/postgresql/.s.PGSQL.5433", "");
        assert_eq!(
            summary(&host, &Programs::default()).notes,
            [note("PostgreSQL /run/postgresql:5433", "other_port")]
        );
    }
}
