//! MySQL and MariaDB: over the socket, as the user root, whom they let in by
//! the name of the system user (`auth_socket`, `unix_socket`).

use crate::summary::{delayed, server, Replication, Summary};
use collector::host::{ExecOutput, Host, HostError};
use collector::text::clean;
use report::{note, run, Commands};
use std::collections::HashMap;

/// The first that exists: some images link the second to it.
const SOCKETS: [&str; 2] = ["/run/mysqld/mysqld.sock", "/var/lib/mysql/mysql.sock"];
/// The manifest allows any arguments; the plugin has only those below.
const PROGRAMS: [&str; 2] = ["/usr/bin/mariadb", "/usr/bin/mysql"];

const STATE: &str =
    "SELECT @@version, @@max_connections; SHOW GLOBAL STATUS LIKE 'Threads_connected'";
const SIZES: &str =
    "SELECT table_schema, SUM(data_length + index_length) FROM information_schema.tables \
    WHERE table_type = 'BASE TABLE' GROUP BY table_schema";

pub fn ask(host: &dyn Host, commands: &dyn Commands, out: &mut Summary) {
    let Some(socket) = SOCKETS.into_iter().find(|s| host.stat(s).is_ok()) else {
        return out.notes.push(note("MySQL, MariaDB", "no_socket"));
    };
    if let Err(code) = one(commands, socket, out) {
        out.notes
            .push(note(&format!("MySQL, MariaDB {socket}"), code));
    }
}

fn one(commands: &dyn Commands, socket: &str, out: &mut Summary) -> Result<(), &'static str> {
    let state = query(commands, socket, STATE)?;
    let mut fields = state.split_whitespace();
    let version = fields.next().ok_or("no_answer")?;
    let numbers: Vec<u64> = fields.filter_map(|f| f.parse().ok()).collect();
    let [max, threads] = numbers[..] else {
        return Err("no_answer");
    };
    let mariadb = version.contains("MariaDB");
    let name = if mariadb { "mariadb" } else { "mysql" };

    // Older versions only know the second.
    let replicas = query(commands, socket, "SHOW REPLICA STATUS\\G")
        .or_else(|_| query(commands, socket, "SHOW SLAVE STATUS\\G"));
    let rows = replicas.as_deref().map(rows).unwrap_or_default();
    if replicas.is_err() {
        out.notes.push(note(socket, "no_replication"));
    }
    // One of the connections is the plugin's own.
    out.servers.push(server(
        name,
        version,
        socket,
        !rows.is_empty(),
        threads.saturating_sub(1),
        max,
    ));
    out.replication
        .extend(rows.iter().map(|r| replication(name, socket, r)));

    // MySQL would store what it looks up here.
    let limits = if mariadb {
        "SET SESSION max_statement_time = 5"
    } else {
        "SET SESSION max_execution_time = 5000, information_schema_stats_expiry = 0"
    };
    match query(commands, socket, &format!("{limits}; {SIZES}")) {
        Ok(sizes) => out.add_sizes(name, socket, sizes.lines().filter_map(size).collect()),
        Err(_) => out.notes.push(note(socket, "no_sizes")),
    }
    Ok(())
}

fn size(line: &str) -> Option<(String, u64)> {
    let (name, bytes) = line.split_once('\t')?;
    let own = ["information_schema", "performance_schema", "sys"].contains(&name);
    (!own).then_some((name.into(), bytes.parse().ok()?))
}

/// rows reads what \G gives: `Name: value` lines below a line of stars.
fn rows(text: &str) -> Vec<HashMap<&str, &str>> {
    let mut out: Vec<HashMap<&str, &str>> = Vec::new();
    for line in text.lines() {
        if line.starts_with("****") {
            out.push(HashMap::new());
        } else if let (Some(row), Some((name, value))) = (out.last_mut(), line.split_once(": ")) {
            row.insert(name.trim(), value);
        }
    }
    out
}

fn replication(server: &'static str, socket: &str, row: &HashMap<&str, &str>) -> Replication {
    let get = |new: &str, old: &str| row.get(new).or_else(|| row.get(old)).copied().unwrap_or("");
    let receives = get("Replica_IO_Running", "Slave_IO_Running");
    let applies = get("Replica_SQL_Running", "Slave_SQL_Running");
    let delay_seconds = get("Seconds_Behind_Source", "Seconds_Behind_Master")
        .parse()
        .ok();
    let (level, state) = match (receives, applies) {
        ("Yes", "Yes") => (delayed(delay_seconds), "streaming"),
        (_, "Yes") => ("critical", "not_receiving"),
        _ => ("critical", "not_applying"),
    };
    let channel = get("Channel_Name", "Connection_name");
    let replica = if channel.is_empty() {
        "this_server".into()
    } else {
        clean(channel, 100)
    };
    Replication {
        level,
        server,
        address: socket.into(),
        replica,
        state: state.into(),
        delay_seconds,
        delay_bytes: None,
    }
}

fn query(commands: &dyn Commands, socket: &str, sql: &str) -> Result<String, &'static str> {
    let socket = format!("--socket={socket}");
    // --no-defaults comes first: no file with a password is read.
    let args = [
        "--no-defaults",
        &socket,
        "--user=root",
        "--skip-password",
        "--connect-timeout=3",
        "--batch",
        "--skip-column-names",
        "-e",
        sql,
    ];
    // The vertical form needs the names.
    let vertical = sql.ends_with("\\G");
    let args: Vec<&str> = args
        .into_iter()
        .filter(|a| !(vertical && *a == "--skip-column-names"))
        .collect();
    match run(commands, &PROGRAMS, &args) {
        Ok(ExecOutput {
            exit_code: 0,
            stdout,
            ..
        }) => Ok(stdout),
        Ok(out)
            if ["ERROR 1045", "ERROR 1698", "ERROR 1524"]
                .iter()
                .any(|e| out.stderr.contains(e)) =>
        {
            Err("no_access")
        }
        Err(HostError::NotFound) => Err("no_client"),
        _ => Err("no_answer"),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::summary::summary;
    use crate::testing::{host, Programs};

    const SOCKET: &str = "/run/mysqld/mysqld.sock";

    #[test]
    fn a_replica_of_an_old_mariadb() {
        let status = "*************************** 1. row ***************************\n               Slave_IO_State: Waiting\n             \
            Slave_IO_Running: Yes\n            Slave_SQL_Running: Yes\n        Seconds_Behind_Master: 700\n                Last_IO_Error: hunter2\n";
        let programs = Programs::new(&[
            (
                "SELECT @@version",
                0,
                "10.3.39-MariaDB\t151\nThreads_connected\t3\n",
                "",
            ),
            ("SHOW REPLICA STATUS", 1, "", "ERROR 1064 (42000)"),
            ("SHOW SLAVE STATUS", 0, status, ""),
            (
                "SET SESSION max_statement_time",
                0,
                "shop\t16384\nsys\t1\nempty\tNULL\n",
                "",
            ),
        ]);
        let out = summary(&host(&["mariadbd"]).file(SOCKET, ""), &programs);
        let s = &out.servers[0];
        assert_eq!(
            (s.server, s.role, s.connections, s.max_connections),
            ("mariadb", "replica", 2, 151)
        );
        let r = &out.replication[0];
        assert_eq!(
            (r.level, r.replica.as_str(), r.delay_seconds),
            ("critical", "this_server", Some(700))
        );
        assert_eq!(
            out.sizes
                .iter()
                .map(|s| (s.name.as_str(), s.size_bytes))
                .collect::<Vec<_>>(),
            [("shop", 16384)]
        );
        assert!(out.notes.is_empty() && !format!("{out:?}").contains("hunter2"));
        assert!(programs
            .asked
            .borrow()
            .iter()
            .all(|c| c.contains("mariadb --no-defaults ") || c.contains("mysql --no-defaults ")));
    }

    #[test]
    fn a_replica_that_stopped() {
        let row = |io: &'static str, sql: &'static str| {
            HashMap::from([
                ("Replica_IO_Running", io),
                ("Replica_SQL_Running", sql),
                ("Seconds_Behind_Source", "NULL"),
            ])
        };
        let of = |io, sql| {
            let r = replication("mysql", SOCKET, &row(io, sql));
            (r.level, r.state, r.delay_seconds)
        };
        assert_eq!(
            of("Connecting", "Yes"),
            ("critical", "not_receiving".into(), None)
        );
        assert_eq!(of("Yes", "No"), ("critical", "not_applying".into(), None));
    }

    #[test]
    fn says_why_there_is_no_answer() {
        let of = |answers: &[(&'static str, i32, &'static str, &'static str)]| {
            summary(&host(&["mysqld"]).file(SOCKET, ""), &Programs::new(answers)).notes[0].note
        };
        assert_eq!(
            of(&[(
                "mysql",
                1,
                "",
                "ERROR 1045 (28000): Access denied for user 'root'@'localhost'"
            )]),
            "no_access"
        );
        assert_eq!(of(&[("mysql", 1, "", "ERROR 2002 (HY000)")]), "no_answer");
        assert_eq!(of(&[]), "no_client");
        assert_eq!(
            summary(&host(&["mysqld"]), &Programs::default()).notes,
            [note("MySQL, MariaDB", "no_socket")]
        );
    }
}
