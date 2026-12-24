//! sys-net-linux: the sockets of this host, from /proc, and which process
//! has each. The shared crate reads the tables and finds the processes.

// The entry points and the host calls only exist on wasm32.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code))]

use collector::host::{Host, HostError};
use collector::owners::{Owners, Process, Processes};
use collector::sockets::{self, TCP, UDP};
use serde::{Deserialize, Serialize};
use std::collections::{BTreeMap, HashSet};

#[derive(Deserialize, Default)]
pub struct Request {
    /// Of connections: only those in this TCP state, in any case.
    #[serde(default)]
    state: String,
    #[serde(default)]
    offset: usize,
    #[serde(default)]
    limit: usize,
}

/// Sockets that share an address and port are one listener.
#[derive(Serialize, Debug)]
#[serde(rename_all = "camelCase")]
struct Listener {
    proto: &'static str,
    local_addr: String,
    local_port: u16,
    /// Who made the socket. Known even when the process is not.
    user: String,
    /// A process has this UDP port from the range that the kernel gives to
    /// clients: most likely not a service. Kernel sockets such as those of
    /// WireGuard have no process.
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    client_port: bool,
    /// How many processes have it.
    processes: usize,
    owners: Vec<Process>,
}

#[derive(Serialize, Debug)]
#[serde(rename_all = "camelCase")]
struct Connection {
    proto: &'static str,
    local_addr: String,
    local_port: u16,
    peer_addr: String,
    peer_port: u16,
    state: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pid: Option<u32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    process: Option<String>,
}

#[derive(Serialize, Debug)]
#[serde(rename_all = "camelCase")]
pub struct Response {
    #[serde(skip_serializing_if = "Option::is_none")]
    listeners: Option<Vec<Listener>>,
    #[serde(skip_serializing_if = "Option::is_none")]
    connections: Option<Vec<Connection>>,
    total_count: usize,
    has_more: bool,
    /// Tells a reader that this version looks for owners.
    owners_supported: bool,
    /// Processes whose open files the agent may not see.
    unreadable_processes: u32,
    /// Not every open file was looked at.
    owners_limited: bool,
}

const DEFAULT_LIMIT: usize = 200;
const HARD_LIMIT: usize = 5_000;

/// page is the part of items asked for, and whether more come after it.
fn page<T>(items: Vec<T>, req: &Request) -> (Vec<T>, bool) {
    let limit = match req.limit {
        0 => DEFAULT_LIMIT,
        n => n.min(HARD_LIMIT),
    };
    let more = items.len() > req.offset.saturating_add(limit);
    (
        items.into_iter().skip(req.offset).take(limit).collect(),
        more,
    )
}

fn listeners(host: &dyn Host, req: &Request) -> Result<Response, HostError> {
    let mut by_address: BTreeMap<(u16, &'static str, String), (u32, Vec<u64>)> = BTreeMap::new();
    for row in sockets::read(host, &[TCP, UDP].concat())? {
        if row.listens() {
            let key = (row.local_port, row.proto, row.local_addr);
            by_address
                .entry(key)
                .or_insert((row.uid, Vec::new()))
                .1
                .push(row.inode);
        }
    }
    let total_count = by_address.len();
    let (shown, has_more) = page(by_address.into_iter().collect(), req);
    let wanted: HashSet<u64> = shown.iter().flat_map(|(_, (_, i))| i).copied().collect();
    let found = Owners::find(host, &wanted);
    let mut procs = Processes::new(host);
    let client_ports = sockets::client_ports(host);
    let is_client = |proto: &str, port| {
        proto.starts_with("udp") && client_ports.as_ref().is_some_and(|r| r.contains(&port))
    };
    let listeners = shown
        .into_iter()
        .map(|((local_port, proto, local_addr), (uid, inodes))| {
            let pids = found.all(&inodes);
            Listener {
                proto,
                local_addr,
                local_port,
                user: procs.user(uid),
                client_port: is_client(proto, local_port) && !pids.is_empty(),
                processes: pids.len(),
                owners: procs.owners(&pids),
            }
        });
    Ok(Response {
        listeners: Some(listeners.collect()),
        connections: None,
        total_count,
        has_more,
        owners_supported: true,
        unreadable_processes: found.unreadable,
        owners_limited: found.limited,
    })
}

fn connections(host: &dyn Host, req: &Request) -> Result<Response, HostError> {
    let mut all = sockets::read(host, &TCP)?;
    all.retain(|r| req.state.is_empty() || r.state.eq_ignore_ascii_case(&req.state));
    let total_count = all.len();
    let (shown, has_more) = page(all, req);
    let found = Owners::find(
        host,
        &shown.iter().map(|r| r.inode).filter(|i| *i != 0).collect(),
    );
    let mut procs = Processes::new(host);
    let connections = shown.into_iter().map(|r| {
        let pid = found.first(r.inode);
        Connection {
            proto: r.proto,
            local_addr: r.local_addr,
            local_port: r.local_port,
            peer_addr: r.peer_addr,
            peer_port: r.peer_port,
            state: r.state,
            pid,
            process: pid.and_then(|p| procs.name(p)),
        }
    });
    Ok(Response {
        listeners: None,
        connections: Some(connections.collect()),
        total_count,
        has_more,
        owners_supported: true,
        unreadable_processes: found.unreadable,
        owners_limited: found.limited,
    })
}

#[cfg(target_arch = "wasm32")]
mod entry_points {
    use super::{connections, listeners, HostError, Request, Response};
    use collector::wasm::WasmHost;
    use extism_pdk::*;

    fn reply(got: Result<Response, HostError>) -> FnResult<String> {
        let got = got.map_err(|e| Error::msg(e.message()))?;
        Ok(serde_json::to_string(&got)?)
    }

    #[plugin_fn]
    pub fn list_listeners(req: Json<Request>) -> FnResult<String> {
        reply(listeners(&WasmHost, &req.0))
    }

    #[plugin_fn]
    pub fn list_connections(req: Json<Request>) -> FnResult<String> {
        reply(connections(&WasmHost, &req.0))
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use collector::fake::FakeHost;

    const HEADER: &str = "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n";

    /// Paths plugin.yaml does not list are refused.
    fn in_scope(path: &str) -> bool {
        let parts: Vec<&str> = path.split('/').skip(1).collect();
        match parts[..] {
            ["proc"] | ["etc", "passwd"] | ["proc", _, "fd"] | ["proc", _, "fd", _] => true,
            ["proc", "sys", "net", "ipv4", "ip_local_port_range"] => true,
            ["proc", "net", table] => ["tcp", "tcp6", "udp", "udp6"].contains(&table),
            ["proc", _, file] => ["status", "cmdline", "exe", "cgroup"].contains(&file),
            _ => false,
        }
    }

    fn machine() -> FakeHost {
        let line = |local: &str, peer: &str, state: &str, inode: u32| {
            format!("   0: {local} {peer} {state} 0:0 00:0 0    33        0 {inode} 1\n")
        };
        let tcp = [
            line("00000000:0050", "00000000:0000", "0A", 80),
            line("0100007F:0016", "00000000:0000", "0A", 50),
            line("0100007F:1F90", "00000000:0000", "0A", 9),
            line("0100007F:0016", "0100007F:E89E", "01", 50),
            line("0100007F:0016", "0100007F:E89F", "06", 0),
        ]
        .concat();
        let udp = [
            line("00000000:0044", "00000000:0000", "07", 80),
            // Another socket on the same port, and one with a peer.
            line("00000000:0044", "00000000:0000", "07", 50),
            line("00000000:0045", "0100007F:0035", "01", 80),
            line("00000000:9C40", "00000000:0000", "07", 50),
            line("00000000:9C41", "00000000:0000", "07", 7),
        ]
        .concat();
        FakeHost::new(in_scope)
            .file("/etc/passwd", "www-data:x:33:33::/var/www:/bin/sh\n")
            .file("/proc/net/tcp", &format!("{HEADER}{tcp}"))
            .file("/proc/net/udp", &format!("{HEADER}{udp}"))
            .file("/proc/sys/net/ipv4/ip_local_port_range", "32768\t60999\n")
            .process(1, 0, "systemd", &[50])
            .process(100, 1, "nginx", &[80])
            .process(101, 100, "nginx", &[80])
            .process(102, 100, "nginx", &[80, 80])
            .process(200, 1, "sshd", &[50])
            .file("/proc/300/status", "x")
            .error("/proc/300/fd", HostError::PermissionDenied)
    }

    #[test]
    fn listeners_have_owners() {
        let got = listeners(&machine(), &Request::default()).unwrap();
        let list = got.listeners.unwrap();
        let short: Vec<_> = list
            .iter()
            .map(|l| {
                let names: Vec<_> = l.owners.iter().map(|o| o.name.as_str()).collect();
                (l.proto, l.local_port, l.processes, names.join(","))
            })
            .collect();
        let want = [
            ("tcp", 22, 2, "sshd"),
            ("udp", 68, 5, "nginx,sshd"),
            ("tcp", 80, 3, "nginx"),
            ("tcp", 8080, 0, ""),
            ("udp", 40000, 2, "sshd"),
            ("udp", 40001, 0, ""),
        ];
        assert_eq!(short, want.map(|(p, n, c, o)| (p, n, c, o.to_string())));
        assert_eq!(list[3].user, "www-data");
        let clients = list.iter().filter(|l| l.client_port);
        assert_eq!(clients.map(|l| l.local_port).collect::<Vec<_>>(), [40000]);
        assert_eq!(
            (got.total_count, got.has_more, got.unreadable_processes),
            (6, false, 1)
        );
    }

    #[test]
    fn connections_have_the_process() {
        let got = connections(
            &machine(),
            &Request {
                state: "established".into(),
                ..Default::default()
            },
        )
        .unwrap();
        let list = got.connections.unwrap();
        assert_eq!(
            (list.len(), list[0].pid, list[0].process.as_deref()),
            (1, Some(1), Some("systemd"))
        );
        let got = connections(
            &machine(),
            &Request {
                state: "TIME_WAIT".into(),
                ..Default::default()
            },
        )
        .unwrap();
        assert_eq!(got.connections.unwrap()[0].pid, None);
    }

    #[test]
    fn pages() {
        let ask = |offset, limit| {
            listeners(
                &machine(),
                &Request {
                    offset,
                    limit,
                    ..Default::default()
                },
            )
            .unwrap()
        };
        let first = ask(0, 3);
        assert_eq!(
            (
                first.listeners.unwrap().len(),
                first.total_count,
                first.has_more
            ),
            (3, 6, true)
        );
        let last = ask(3, 3);
        assert_eq!(
            (last.listeners.unwrap()[0].local_port, last.has_more),
            (8080, false)
        );
        assert!(ask(usize::MAX, 1).listeners.unwrap().is_empty());
    }
}
