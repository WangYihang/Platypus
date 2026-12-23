//! Redis and Valkey: `INFO` on the usual port, where no password is set.

use crate::summary::{delayed, server, Replication, Summary};
use collector::host::HostError;
use collector::text::clean;
use report::{note, run, Commands};
use std::collections::HashMap;

/// The manifest allows any arguments; the plugin has only those below.
const PROGRAMS: [&str; 3] = [
    "/usr/bin/redis-cli",
    "/usr/local/bin/redis-cli",
    "/usr/bin/valkey-cli",
];
const ADDRESS: &str = "127.0.0.1:6379";

pub fn ask(commands: &dyn Commands, out: &mut Summary) {
    let answer = match run(
        commands,
        &PROGRAMS,
        &["-h", "127.0.0.1", "-p", "6379", "INFO"],
    ) {
        Ok(answer) => answer,
        Err(HostError::NotFound) => return out.notes.push(note("Redis", "no_client")),
        Err(_) => return out.notes.push(note(ADDRESS, "no_answer")),
    };
    let info: HashMap<&str, &str> = answer
        .stdout
        .lines()
        .filter_map(|l| l.trim_end().split_once(':'))
        .collect();
    let text = |key: &str| info.get(key).copied().unwrap_or("");
    let number = |key: &str| text(key).parse::<u64>().ok();
    let (Some(clients), Some(max)) = (number("connected_clients"), number("maxclients")) else {
        let refused = ["NOAUTH", "NOPERM", "WRONGPASS"]
            .iter()
            .any(|c| answer.stdout.contains(c));
        return out.notes.push(note(
            &format!("Redis {ADDRESS}"),
            if refused { "no_access" } else { "no_answer" },
        ));
    };
    let name = if text("server_name") == "valkey" {
        "valkey"
    } else {
        "redis"
    };
    let version = info
        .get("valkey_version")
        .copied()
        .unwrap_or_else(|| text("redis_version"));
    let replica = text("role") == "slave";
    // One of the connections is the plugin's own.
    out.servers.push(server(
        name,
        version,
        ADDRESS,
        replica,
        clients.saturating_sub(1),
        max,
    ));
    let row = |level, replica: String, state: &str, delay_seconds, delay_bytes| Replication {
        level,
        server: name,
        address: ADDRESS.into(),
        replica,
        state: clean(state, 40),
        delay_seconds,
        delay_bytes,
    };
    if replica {
        // Its own delay is only known to the primary, or as the time without one.
        let up = text("master_link_status") == "up";
        let (level, state) = if up {
            ("ok", "streaming")
        } else {
            ("critical", "not_receiving")
        };
        out.replication.push(row(
            level,
            "this_server".into(),
            state,
            number("master_link_down_since_seconds"),
            None,
        ));
    }
    let written = number("master_repl_offset").unwrap_or(0);
    for i in 0..number("connected_slaves").unwrap_or(0).min(100) {
        let key = format!("slave{i}");
        let of: HashMap<&str, &str> = text(&key)
            .split(',')
            .filter_map(|f| f.split_once('='))
            .collect();
        let get = |key: &str| of.get(key).copied().unwrap_or("");
        let seconds = get("lag").parse().ok();
        let bytes = get("offset")
            .parse()
            .ok()
            .map(|o: u64| written.saturating_sub(o));
        let state = if get("state") == "online" {
            "streaming"
        } else {
            get("state")
        };
        out.replication.push(row(
            delayed(seconds),
            clean(&format!("{}:{}", get("ip"), get("port")), 100),
            state,
            seconds,
            bytes,
        ));
    }
    out.add_sizes(
        name,
        ADDRESS,
        number("used_memory")
            .map(|n| ("used_memory".into(), n))
            .into_iter()
            .collect(),
    );
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::summary::summary;
    use crate::testing::{host, Programs};

    fn of(stdout: &'static str) -> Summary {
        summary(
            &host(&["redis-server"]),
            &Programs::new(&[(
                "/usr/bin/redis-cli -h 127.0.0.1 -p 6379 INFO",
                0,
                stdout,
                "",
            )]),
        )
    }

    #[test]
    fn a_primary_and_its_replica() {
        let out = of("# Server\r\nredis_version:7.4.1\r\nconnected_clients:3\r\nmaxclients:10\r\nused_memory:1024\r\nrole:master\r\nconnected_slaves:1\r\n\
            slave0:ip=10.0.0.2,port=6379,state=online,offset=90,lag=1\r\nmaster_repl_offset:100\r\n");
        assert_eq!(
            (out.servers[0].connections, out.servers[0].role),
            (2, "primary")
        );
        let r = &out.replication[0];
        assert_eq!(
            (
                r.level,
                r.replica.as_str(),
                r.state.as_str(),
                r.delay_seconds,
                r.delay_bytes
            ),
            ("ok", "10.0.0.2:6379", "streaming", Some(1), Some(10))
        );
        assert_eq!(
            (out.sizes[0].name.as_str(), out.sizes[0].size_bytes),
            ("used_memory", 1024)
        );
    }

    #[test]
    fn a_replica_without_its_primary() {
        let out = of("redis_version:6.2\nconnected_clients:1\nmaxclients:10\nrole:slave\nmaster_link_status:down\nmaster_link_down_since_seconds:42\n");
        let r = &out.replication[0];
        assert_eq!(
            (r.level, r.state.as_str(), r.delay_seconds),
            ("critical", "not_receiving", Some(42))
        );
    }

    #[test]
    fn with_a_password_it_says_so() {
        assert_eq!(
            of("NOAUTH Authentication required.\n").notes,
            [note("Redis 127.0.0.1:6379", "no_access")]
        );
        assert_eq!(of("").notes, [note("Redis 127.0.0.1:6379", "no_answer")]);
    }
}
