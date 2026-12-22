//! The sockets that wait for others, from /proc/net, and the programs that
//! have them, from the links in /proc/<pid>/fd.

use crate::item::{Item, Listener, Setting, Source};
use collector::host::{HostError, CHUNK};
use collector::page::Page;
use collector::procnet::{parse, Row};
use collector::text::clean;
use std::collections::{BTreeMap, BTreeSet};

const MAX_TABLE: usize = 8 << 20;
const MAX_LISTENERS: usize = 2000;
const MAX_PROCESSES: usize = 50_000;
const MAX_DESCRIPTORS: usize = 100_000;
const MAX_PROGRAMS: usize = 5;
const INTERFACES_V6: &str = "/proc/net/if_inet6";

type Socket = (&'static str, String, u16);

pub fn load(src: &mut Source, page: &Page<Item>) {
    let mut sockets: BTreeMap<Socket, BTreeSet<u64>> = BTreeMap::new();
    for (proto, path) in [
        ("tcp", "/proc/net/tcp"),
        ("tcp6", "/proc/net/tcp6"),
        ("udp", "/proc/net/udp"),
        ("udp6", "/proc/net/udp6"),
    ] {
        let table = proc_text(src, page, path).unwrap_or_default();
        for row in parse(&table).into_iter().filter(|r| waits(proto, r)) {
            let key = (proto, row.local_addr, row.local_port);
            sockets.entry(key).or_default().insert(row.inode);
        }
    }
    if sockets.len() > MAX_LISTENERS {
        let msg = format!("only the first {MAX_LISTENERS} listeners are listed");
        src.warn("too_many", "/proc/net", 0, &msg);
    }
    let sockets: Vec<_> = sockets.into_iter().take(MAX_LISTENERS).collect();
    let inodes = sockets.iter().flat_map(|(_, i)| i.iter().copied());
    let programs = programs(src, page, inodes.filter(|i| *i != 0).collect());
    for ((proto, address, port), inodes) in sockets {
        let names: BTreeSet<&String> = inodes.iter().filter_map(|i| programs.get(i)).collect();
        src.push(Listener {
            proto,
            address,
            port,
            programs: names.into_iter().take(MAX_PROGRAMS).cloned().collect(),
        });
    }
    if has_global_ipv6(&proc_text(src, page, INTERFACES_V6).unwrap_or_default()) {
        src.push(Setting {
            name: "ipv6".into(),
            value: "global address".into(),
            path: INTERFACES_V6.into(),
            line: 0,
        });
    }
}

fn waits(proto: &str, row: &Row) -> bool {
    match proto {
        "tcp" | "tcp6" => row.state == "LISTEN",
        _ => row.state == "CLOSE" && row.peer_port == 0,
    }
}

/// proc_text reads a file whose size is said to be 0.
fn proc_text(src: &mut Source, page: &Page<Item>, path: &str) -> Option<String> {
    let mut out = Vec::new();
    loop {
        let got = page.host.read_range(path, out.len() as u64, CHUNK);
        let (chunk, eof) = src.ok(path, got)?;
        let empty = chunk.is_empty();
        out.extend(chunk);
        if eof || empty {
            break;
        }
        if out.len() > MAX_TABLE {
            src.warn("file_too_large", path, 0, "only the first 8 MiB were read");
            break;
        }
    }
    Some(String::from_utf8_lossy(&out).into_owned())
}

/// programs names the processes that have the sockets open.
fn programs(
    src: &mut Source,
    page: &Page<Item>,
    mut wanted: BTreeSet<u64>,
) -> BTreeMap<u64, String> {
    let mut out = BTreeMap::new();
    let mut left = MAX_DESCRIPTORS;
    let mut denied = false;
    if wanted.is_empty() {
        return out;
    }
    let processes = src.list("/proc", MAX_PROCESSES);
    for pid in processes
        .iter()
        .map(|e| &e.name)
        .filter(|n| n.bytes().all(|b| b.is_ascii_digit()))
    {
        if wanted.is_empty() || left == 0 {
            break;
        }
        let dir = format!("/proc/{pid}/fd");
        // A process may be gone by now.
        let descriptors = match page.host.list(&dir, left) {
            Ok((found, _)) => found,
            Err(e) => {
                denied |= e == HostError::PermissionDenied;
                continue;
            }
        };
        left -= descriptors.len();
        let mut name = None;
        for d in descriptors {
            let Some(inode) = socket(page, &format!("{dir}/{}", d.name)) else {
                continue;
            };
            if wanted.contains(&inode) {
                let name = name.get_or_insert_with(|| command(page, pid));
                out.insert(inode, name.clone());
                wanted.remove(&inode);
            }
        }
    }
    let why = match (left, denied) {
        (0, _) => "there are more open files than are looked at",
        (_, true) => "the agent does not run as root",
        _ => return out,
    };
    if !wanted.is_empty() {
        let msg = format!(
            "the programs of {} sockets are not known: {why}",
            wanted.len()
        );
        src.warn("programs_unknown", "/proc", 0, &msg);
    }
    out
}

/// socket is the inode in "socket:[4711]".
fn socket(page: &Page<Item>, link: &str) -> Option<u64> {
    let target = page.host.readlink(link).ok()?;
    target
        .strip_prefix("socket:[")?
        .strip_suffix(']')?
        .parse()
        .ok()
}

fn command(page: &Page<Item>, pid: &str) -> String {
    let read = page.host.read_range(&format!("/proc/{pid}/comm"), 0, 64);
    let (name, _) = read.unwrap_or_default();
    clean(String::from_utf8_lossy(&name).trim(), 64)
}

/// has_global_ipv6 reads lines such as
/// "20010db8000000000000000000000001 02 40 00 80 eth0", where 00 is the scope.
/// All addresses given out by now start with 2 or 3.
fn has_global_ipv6(interfaces: &str) -> bool {
    interfaces.lines().any(|l| {
        let fields: Vec<&str> = l.split_whitespace().collect();
        fields.get(3) == Some(&"00") && l.starts_with(['2', '3'])
    })
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::collect::tests::{all, in_scope};
    use collector::fake::FakeHost;

    const HEAD: &str = "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n";

    fn line(local: &str, peer: &str, state: &str, inode: u32) -> String {
        format!("   0: {local} {peer} {state} 00000000:00000000 00:00000000 00000000     0        0 {inode} 1\n")
    }

    fn host() -> FakeHost {
        let any = "00000000:0000";
        let tcp = [
            HEAD.to_string(),
            line("00000000:0050", any, "0A", 10),
            // The same port again, of a second worker.
            line("00000000:0050", any, "0A", 11),
            line("0100007F:1538", any, "0A", 12),
            line("0100007F:0050", "0100007F:E89E", "01", 13),
        ];
        let udp = [
            HEAD.to_string(),
            line("00000000:CA6C", any, "07", 0),
            line("0100007F:0035", "0100007F:1234", "07", 14),
        ];
        FakeHost::new(in_scope)
            .file("/proc/net/tcp", &tcp.concat())
            .file("/proc/net/udp", &udp.concat())
            .file("/proc/net/if_inet6", "fe800000000000000000000000000001 02 40 20 80 eth0\n20010db8000000000000000000000001 02 40 00 80 eth0\n")
            .file("/proc/7/comm", "nginx\n")
            .link("/proc/7/fd/3", "socket:[10]")
            .link("/proc/7/fd/4", "/var/log/x")
            .file("/proc/8/comm", "nginx-worker\n")
            .link("/proc/8/fd/3", "socket:[11]")
    }

    fn listener(proto: &'static str, address: &str, port: u16, programs: &[&str]) -> Item {
        Item::Listener(Listener {
            proto,
            address: address.into(),
            port,
            programs: programs.iter().map(|p| p.to_string()).collect(),
        })
    }

    #[test]
    fn sockets_and_their_programs() {
        let got = all(&host());
        assert_eq!(
            got[..3],
            [
                listener("tcp", "0.0.0.0", 80, &["nginx", "nginx-worker"]),
                listener("tcp", "127.0.0.1", 5432, &[]),
                listener("udp", "0.0.0.0", 51820, &[]),
            ]
        );
        assert!(
            matches!(&got[3..], [Item::Setting(s)] if s.value == "global address"),
            "{got:?}"
        );
    }

    #[test]
    fn who_may_not_look_says_so() {
        let host = host().error("/proc/8/fd", HostError::PermissionDenied);
        let got = all(&host);
        assert!(
            matches!(&got[0], Item::Warning(w) if w.message == "the programs of 2 sockets are not known: the agent does not run as root"),
            "{got:?}"
        );
    }

    #[test]
    fn global_ipv6() {
        assert!(!has_global_ipv6(
            "fd000000000000000000000000000001 02 40 00 80 eth0\n"
        ));
        assert!(!has_global_ipv6(
            "00000000000000000000000000000001 01 80 10 80 lo\n"
        ));
    }
}
