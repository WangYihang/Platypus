//! The socket tables /proc/net/{tcp,tcp6,udp,udp6}.
//!
//! After a header, a line is
//!   0: 0100007F:1A0B 00000000:0000 0A 00000000:00000000 00:0 0 1000 0 4711 ...
//! with the local and the remote address, the state, and after the queues,
//! timers, retransmits, uid and timeout the inode. An address is made of
//! 32-bit words in the byte order of the machine, which is little-endian on
//! all the agent runs on; a port is a plain hex number.

#[derive(Debug, PartialEq)]
pub struct Row {
    pub local_addr: String,
    pub local_port: u16,
    pub peer_addr: String,
    pub peer_port: u16,
    pub state: &'static str,
    /// 0 for a socket of the kernel, or one without a program.
    pub inode: u64,
}

/// parse returns a row for each line it understands: one may be cut when the
/// table changes while it is read.
pub fn parse(text: &str) -> Vec<Row> {
    text.lines().skip(1).filter_map(row).collect()
}

fn row(line: &str) -> Option<Row> {
    let tokens: Vec<&str> = line.split_whitespace().collect();
    let [_, local, peer, state, ..] = tokens[..] else {
        return None;
    };
    let (local_addr, local_port) = address(local)?;
    let (peer_addr, peer_port) = address(peer)?;
    Some(Row {
        local_addr,
        local_port,
        peer_addr,
        peer_port,
        state: state_name(state),
        inode: tokens.get(9).and_then(|t| t.parse().ok()).unwrap_or(0),
    })
}

/// address reads "0100007F:0050", or the same with 32 digits.
fn address(s: &str) -> Option<(String, u16)> {
    let (hex, port) = s.split_once(':')?;
    let port = u16::from_str_radix(port, 16).ok()?;
    if !hex.is_ascii() {
        return None;
    }
    let mut bytes = Vec::new();
    for at in (0..hex.len()).step_by(8) {
        let word = u32::from_str_radix(hex.get(at..at + 8)?, 16).ok()?;
        bytes.extend(word.to_le_bytes());
    }
    let addr = match bytes[..] {
        [a, b, c, d] => format!("{a}.{b}.{c}.{d}"),
        _ if bytes.len() == 16 => {
            let groups = bytes.chunks(2).map(|g| u16::from_be_bytes([g[0], g[1]]));
            groups
                .map(|g| format!("{g:x}"))
                .collect::<Vec<_>>()
                .join(":")
        }
        _ => return None,
    };
    Some((addr, port))
}

/// state_name is that of include/net/tcp_states.h, which UDP uses as well.
fn state_name(hex: &str) -> &'static str {
    match hex {
        "01" => "ESTABLISHED",
        "02" => "SYN_SENT",
        "03" => "SYN_RECV",
        "04" => "FIN_WAIT1",
        "05" => "FIN_WAIT2",
        "06" => "TIME_WAIT",
        "07" => "CLOSE",
        "08" => "CLOSE_WAIT",
        "09" => "LAST_ACK",
        "0A" => "LISTEN",
        "0B" => "CLOSING",
        "0C" => "NEW_SYN_RECV",
        _ => "UNKNOWN",
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn addresses() {
        for (hex, want) in [
            ("0100007F:1A0B", Some(("127.0.0.1", 0x1A0B))),
            ("00000000:0050", Some(("0.0.0.0", 80))),
            (
                "00000000000000000000000001000000:1F90",
                Some(("0:0:0:0:0:0:0:1", 8080)),
            ),
            (
                "B80D0120000000000000000001000000:0016",
                Some(("2001:db8:0:0:0:0:0:1", 22)),
            ),
            ("0100:0050", None),
            ("nothex:zzzz", None),
            ("0100007F0100007F:0050", None),
            ("", None),
        ] {
            let want = want.map(|(a, p)| (a.to_string(), p));
            assert_eq!(address(hex), want, "{hex}");
        }
    }

    #[test]
    fn rows() {
        let got = parse(
            "\
  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:1A0B 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 4711 1
   1: 0100007F:0050 0200A8C0:E89E 01 00000000:00000000 00:00000000 00000000     0        0 99 1
   2: malformed
   3: 0100007F:0050 0200A8C0:E89E ZZ
",
        );
        assert_eq!(got.len(), 3);
        assert_eq!(
            (got[0].state, got[0].inode, got[0].local_port),
            ("LISTEN", 4711, 0x1A0B)
        );
        assert_eq!(
            (got[1].state, got[1].peer_addr.as_str(), got[1].peer_port),
            ("ESTABLISHED", "192.168.0.2", 0xE89E)
        );
        assert_eq!((got[2].state, got[2].inode), ("UNKNOWN", 0));
        assert!(parse("  sl  local_address rem_address\n").is_empty());
    }
}
