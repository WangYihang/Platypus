//! PostgreSQL: one question over each socket, as the system user postgres,
//! which PostgreSQL lets in by itself (`peer`).

use crate::summary::{delayed, server, Replication, Summary};
use collector::host::{ExecOutput, Host, HostError};
use collector::text::clean;
use report::{note, Commands};
use serde::Deserialize;

const NAME: &str = "postgresql";
/// Not /tmp: anybody could put a socket there and answer.
const SOCKETS: &str = "/run/postgresql";
const MAX_SERVERS: usize = 5;
/// The manifest allows any arguments; the plugin has only those below.
const RUNUSER: [&str; 2] = ["/usr/sbin/runuser", "/sbin/runuser"];
const PSQL: [&str; 2] = ["/usr/bin/psql", "/usr/local/bin/psql"];
/// The search path keeps functions out that any user of the database could
/// have created in `public`, and that would run as the superuser.
const DATABASE: &str = "dbname=postgres application_name=platypus connect_timeout=3 \
    options='-c search_path=pg_catalog,pg_temp -c default_transaction_read_only=on -c statement_timeout=5000'";

/// A replica that lost its primary has applied all it received, so it only is
/// up to date if it is connected too.
const STATE: &str = "SELECT json_build_object(
 'version', split_part(current_setting('server_version'), ' ', 1),
 'max', current_setting('max_connections')::int,
 'connections', (SELECT count(*) FROM pg_stat_activity WHERE backend_type = 'client backend' AND pid <> pg_backend_pid()),
 'replica', pg_is_in_recovery(),
 'receiving', r.receiving,
 'delay', CASE WHEN NOT pg_is_in_recovery() THEN NULL
   WHEN r.receiving AND pg_last_wal_receive_lsn() = pg_last_wal_replay_lsn() THEN 0
   ELSE greatest(0, extract(epoch FROM now() - pg_last_xact_replay_timestamp()))::bigint END,
 'replicas', (SELECT coalesce(json_agg(json_build_object(
   'name', concat_ws(' ', host(client_addr), application_name), 'state', state,
   'delay', extract(epoch FROM replay_lag)::bigint,
   'bytes', CASE WHEN NOT pg_is_in_recovery() THEN greatest(0, pg_wal_lsn_diff(pg_current_wal_lsn(), replay_lsn))::bigint END)), '[]')
   FROM pg_stat_replication))
 FROM (SELECT EXISTS (SELECT 1 FROM pg_stat_wal_receiver WHERE status = 'streaming') AS receiving) r";

const SIZES: &str = "SELECT json_object_agg(datname, pg_database_size(oid)) FROM pg_database
 WHERE datallowconn AND has_database_privilege(oid, 'CONNECT')";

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

pub fn ask(host: &dyn Host, commands: &dyn Commands, out: &mut Summary) {
    let entries = host.list(SOCKETS, 1000).map(|(e, _)| e).unwrap_or_default();
    let mut ports: Vec<u16> = entries
        .iter()
        .filter_map(|e| e.name.strip_prefix(".s.PGSQL.")?.parse().ok())
        .collect();
    ports.sort_unstable();
    if ports.is_empty() {
        out.notes.push(note("PostgreSQL", "no_socket"));
    }
    if ports.len() > MAX_SERVERS {
        ports.truncate(MAX_SERVERS);
        out.notes.push(note("PostgreSQL", "list_cut"));
    }
    for port in ports {
        let address = format!("{SOCKETS}:{port}");
        if let Err(code) = one(commands, port, &address, out) {
            out.notes.push(note(&format!("PostgreSQL {address}"), code));
        }
    }
}

fn one(
    commands: &dyn Commands,
    port: u16,
    address: &str,
    out: &mut Summary,
) -> Result<(), &'static str> {
    let answer = psql(commands, &port.to_string()).map_err(|e| match e {
        HostError::NotFound => "no_client",
        _ => "no_answer",
    })?;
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

/// psql asks as the user postgres, or as that of the agent, where the agent
/// is not root and cannot become another.
fn psql(commands: &dyn Commands, port: &str) -> Result<ExecOutput, HostError> {
    for program in PSQL {
        // -X and -w: no file of the user, and no question for a password.
        let ask = [
            "-X", "-w", "-A", "-t", "-q", "-h", SOCKETS, "-p", port, "-d", DATABASE, "-c", STATE,
            "-c", SIZES,
        ];
        // One line per answer, whatever the question looks like.
        let ask = ask.map(|a| a.replace('\n', " "));
        let ask: Vec<&str> = ask.iter().map(String::as_str).collect();
        let as_postgres = [&["-u", "postgres", "--", program][..], &ask].concat();
        match report::run(commands, &RUNUSER, &as_postgres) {
            Ok(out) if !out.stderr.starts_with("runuser:") => return Ok(out),
            Ok(_) | Err(HostError::NotFound) => {}
            Err(e) => return Err(e),
        }
        match commands.exec(program, &ask) {
            Err(HostError::NotFound) => {}
            answer => return answer,
        }
    }
    Err(HostError::NotFound)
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
        let programs = Programs::new(&[("runuser -u postgres -- /usr/bin/psql", 0, answer, "")]);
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
        assert!(programs
            .asked
            .borrow()
            .iter()
            .all(|c| c.contains("search_path=pg_catalog,pg_temp")
                && c.contains("default_transaction_read_only=on")
                && c.contains(" -w ")));
    }

    #[test]
    fn a_replica_without_its_primary() {
        let answer = r#"{"version":"13.1","max":100,"connections":0,"replica":true,"receiving":false,"delay":30,"replicas":[]}"#;
        let out = summary(
            &with_socket(),
            &Programs::new(&[(
                "runuser",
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
            (vec![("runuser", 2, "", sql)], "no_access"),
            (
                vec![
                    (
                        "runuser",
                        1,
                        "",
                        "runuser: may not be used by non-root users",
                    ),
                    (
                        "/usr/bin/psql",
                        2,
                        "",
                        "FATAL:  role \"platypus\" does not exist",
                    ),
                ],
                "no_access",
            ),
            (vec![("runuser", 2, "", "could not connect")], "no_answer"),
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
}
