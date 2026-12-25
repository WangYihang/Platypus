//! MySQL and MariaDB: over the socket, as the user root, whom they let in by
//! the name of the system user (`auth_socket`, `unix_socket`). The questions are
//! in plugin.yaml.

use crate::summary::{delayed, server, Replication, Summary};
use collector::text::clean;
use report::{not_run, note, FixedCommands};
use std::collections::HashMap;

pub fn ask(commands: &dyn FixedCommands, out: &mut Summary) {
    if let Err(code) = one(commands, out) {
        out.notes.push(note("MySQL, MariaDB", code));
    }
}

fn one(commands: &dyn FixedCommands, out: &mut Summary) -> Result<(), &'static str> {
    let state = query(commands, "mysql")?;
    // Not at spaces: Debian's version is "11.8.9-MariaDB-0+deb13u1 from Debian".
    let mut fields = state.split(['\t', '\n']);
    let version = fields.next().ok_or("no_answer")?;
    let max = fields
        .next()
        .and_then(|f| f.parse().ok())
        .ok_or("no_answer")?;
    let socket = fields.next().ok_or("no_answer")?;
    let threads: u64 = fields
        .nth(1)
        .and_then(|f| f.parse().ok())
        .ok_or("no_answer")?;
    let name = if version.contains("MariaDB") {
        "mariadb"
    } else {
        "mysql"
    };

    // Older versions only know the second.
    let replicas =
        query(commands, "mysql-replication").or_else(|_| query(commands, "mysql-replication-old"));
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

    match query(commands, "mysql-sizes") {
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

fn query(commands: &dyn FixedCommands, name: &str) -> Result<String, &'static str> {
    let out = commands.command(name).map_err(|e| not_run(&e))?;
    let said = |codes: &[&str]| codes.iter().any(|c| out.stderr.contains(c));
    match out.exit_code {
        0 => Ok(out.stdout),
        _ if said(&["ERROR 1045", "ERROR 1698", "ERROR 1524"]) => Err("no_access"),
        _ if said(&["ERROR 2002"]) => Err("no_socket"),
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
    fn a_replica_of_mariadb() {
        let status = "*************************** 1. row ***************************\n               Slave_IO_State: Waiting\n             \
            Slave_IO_Running: Yes\n            Slave_SQL_Running: Yes\n        Seconds_Behind_Master: 700\n                Last_IO_Error: hunter2\n";
        let programs = Programs::new(&[
            (
                "mysql",
                0,
                "11.8.9-MariaDB-0+deb13u1 from Debian\t151\t/run/mysqld/mysqld.sock\nThreads_connected\t3\n",
                "",
            ),
            ("mysql-replication", 1, "", "ERROR 1064 (42000)"),
            ("mysql-replication-old", 0, status, ""),
            ("mysql-sizes", 0, "shop\t16384\nsys\t1\nempty\tNULL\n", ""),
        ]);
        let out = summary(&host(&["mariadbd"]), &programs);
        let s = &out.servers[0];
        assert_eq!(
            (s.server, s.role, s.connections, s.max_connections),
            ("mariadb", "replica", 2, 151)
        );
        assert_eq!(
            (s.version.as_str(), s.address.as_str()),
            ("11.8.9-MariaDB-0+deb13u1 from Debian", SOCKET)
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
    }

    /// Else a server in its place can read files of root through an old client.
    #[test]
    fn no_command_gives_the_server_a_file() {
        let manifest = include_str!("../plugin.yaml");
        let commands: Vec<&str> = manifest
            .split("- name: ")
            .filter(|c| c.starts_with("mysql"))
            .collect();
        assert_eq!(commands.len(), 4);
        for c in commands {
            assert!(c.contains("--skip-local-infile"), "{c}");
        }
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
            summary(&host(&["mysqld"]), &Programs::new(answers)).notes[0].note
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
        assert_eq!(of(&[("mysql", 1, "", "ERROR 2002 (HY000)")]), "no_socket");
        assert_eq!(of(&[]), "no_client");
    }
}
