//! The sockets that wait for others, from /proc/net, and the programs that
//! have them.

use crate::item::{Item, Listener, Program, Setting, Source};
use collector::host::HostError;
use collector::owners::{Owners, Processes};
use collector::page::Page;
use collector::sockets::{read, TCP, UDP};
use std::collections::{BTreeMap, BTreeSet, HashSet};

const MAX_LISTENERS: usize = 2000;
const INTERFACES_V6: &str = "/proc/net/if_inet6";

type Socket = (&'static str, String, u16);

pub fn load(src: &mut Source, page: &Page<Item>) {
    // By address and port: several sockets may share one.
    let mut sockets: BTreeMap<Socket, Vec<u64>> = BTreeMap::new();
    for table in [TCP, UDP].concat() {
        let rows = src
            .ok(table.1, read(page.host, &[table]))
            .unwrap_or_default();
        for row in rows.into_iter().filter(|r| r.listens()) {
            let key = (row.proto, row.local_addr, row.local_port);
            sockets.entry(key).or_default().push(row.inode);
        }
    }
    if sockets.len() > MAX_LISTENERS {
        let msg = format!("only the first {MAX_LISTENERS} listeners are listed");
        src.warn("too_many", "/proc/net", 0, &msg);
    }
    let sockets: Vec<_> = sockets.into_iter().take(MAX_LISTENERS).collect();
    // The kernel's own sockets, such as those of WireGuard, have inode 0.
    let wanted: HashSet<u64> = sockets
        .iter()
        .flat_map(|(_, i)| i)
        .copied()
        .filter(|i| *i != 0)
        .collect();
    let owners = Owners::find(page.host, &wanted);
    let mut processes = Processes::new(page.host);
    for ((proto, address, port), inodes) in sockets {
        let found = processes.owners(&owners.all(&inodes)).into_iter();
        let programs: BTreeSet<Program> = found
            .map(|p| Program {
                name: p.name,
                user: p.user,
                unit: p.unit,
            })
            .collect();
        src.push(Listener {
            proto,
            address,
            port,
            programs: programs.into_iter().collect(),
        });
    }
    missing(src, &owners);
    match page.host.read_text(INTERFACES_V6) {
        Ok(text) if has_global_ipv6(&text) => src.push(Setting {
            name: "ipv6".into(),
            value: "global address".into(),
            path: INTERFACES_V6.into(),
            line: 0,
        }),
        Ok(_) | Err(HostError::NotFound) => {}
        Err(e) => src.warn("unreadable", INTERFACES_V6, 0, &e.message()),
    }
}

/// missing says why a listener may have no program.
fn missing(src: &mut Source, owners: &Owners) {
    if owners.unreadable > 0 {
        let msg = format!(
            "programs may be missing: the agent may not look into {} processes",
            owners.unreadable
        );
        src.warn("programs_unknown", "/proc", 0, &msg);
    }
    if owners.limited {
        let msg = "programs may be missing: not every open file was looked at";
        src.warn("programs_unknown", "/proc", 0, msg);
    }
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
            .file("/etc/passwd", "www-data:x:33:33::/var/www:/bin/sh\n")
            .process(7, 1, "nginx", &[10])
            .process(8, 7, "nginx", &[10, 11])
    }

    fn listener(proto: &'static str, address: &str, port: u16, programs: &[&str]) -> Item {
        let program = |name: &&str| Program {
            name: name.to_string(),
            user: "www-data".into(),
            unit: format!("{name}.service"),
        };
        Item::Listener(Listener {
            proto,
            address: address.into(),
            port,
            programs: programs.iter().map(program).collect(),
        })
    }

    #[test]
    fn sockets_and_their_programs() {
        let host = host();
        let got = all(&host);
        assert_eq!(
            got[..3],
            [
                listener("tcp", "0.0.0.0", 80, &["nginx"]),
                listener("tcp", "127.0.0.1", 5432, &[]),
                listener("udp", "0.0.0.0", 51820, &[]),
            ]
        );
        assert!(
            matches!(&got[3..], [Item::Setting(s)] if s.value == "global address"),
            "{got:?}"
        );
        // Command lines may hold secrets: the manifest does not have them.
        assert!(!host.opened.borrow().iter().any(|p| p.ends_with("/cmdline")));
    }

    #[test]
    fn who_may_not_look_says_so() {
        let host = host().error("/proc/8/fd", HostError::PermissionDenied);
        let warned = |i: &Item| matches!(i, Item::Warning(w) if w.message == "programs may be missing: the agent may not look into 1 processes");
        assert!(all(&host).iter().any(warned));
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
