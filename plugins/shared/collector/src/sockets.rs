//! The kernel's socket tables, /proc/net/{tcp,tcp6,udp,udp6}.
//!
//! Their lines (after the header row):
//!   0: 0100007F:1A0B 00000000:0000 0A 00000000:00000000 ... <inode> ...
//!
//! Fields used:
//!   local_address  (col 1)  — "<8 hex>:<4 hex>" for IPv4
//!                            "<32 hex>:<4 hex>" for IPv6 (in tcp6)
//!   rem_address    (col 2)  — same encoding
//!   st             (col 3)  — TCP state (1=ESTABLISHED, 0A=LISTEN, …)
//!
//! IPv4 address bytes are little-endian per /proc convention:
//!   "0100007F" → bytes [0x01,0x00,0x00,0x7F] read LE → 127.0.0.1
//!
//! IPv6 is grouped into 4-byte words also stored LE; we reconstruct
//! 16 bytes total then format as `aaaa:bbbb:cccc:...:hhhh`.
//!
//! Ports are big-endian hex (network byte order, no flipping).

use crate::host::{Host, HostError};
use std::ops::RangeInclusive;

type Table = (&'static str, &'static str);
pub const TCP: [Table; 2] = [("tcp", "/proc/net/tcp"), ("tcp6", "/proc/net/tcp6")];
pub const UDP: [Table; 2] = [("udp", "/proc/net/udp"), ("udp6", "/proc/net/udp6")];

const CLIENT_PORTS: &str = "/proc/sys/net/ipv4/ip_local_port_range";

#[derive(Default, Debug, PartialEq)]
pub struct Row {
    /// tcp, tcp6, udp or udp6.
    pub proto: &'static str,
    pub local_addr: String,
    pub local_port: u16,
    pub peer_addr: String,
    pub peer_port: u16,
    pub state: String,
    /// Who made the socket. 0 for both when it has none any more, as in
    /// TIME_WAIT.
    pub uid: u32,
    pub inode: u64,
}

impl Row {
    /// listens: a UDP socket has no such state, it just has no peer.
    pub fn listens(&self) -> bool {
        match self.proto.starts_with("udp") {
            true => self.state == "CLOSE" && self.peer_port == 0,
            false => self.state == "LISTEN",
        }
    }
}

/// read returns the sockets of some tables. One the kernel does not have, as
/// without IPv6, is empty; one that cannot be read is an error.
pub fn read(host: &dyn Host, tables: &[Table]) -> Result<Vec<Row>, HostError> {
    let mut out = Vec::new();
    for (proto, path) in tables {
        match host.read_text(path) {
            Ok(text) => out.extend(parse(&text, proto)),
            Err(HostError::NotFound) => {}
            Err(e) => return Err(e),
        }
    }
    Ok(out)
}

/// client_ports are the ports the kernel gives to sockets that did not ask
/// for one: as a rule those of clients.
pub fn client_ports(host: &dyn Host) -> Option<RangeInclusive<u16>> {
    let text = host.read_text(CLIENT_PORTS).ok()?;
    let mut ends = text.split_whitespace().map(str::parse);
    Some(ends.next()?.ok()?..=ends.next()?.ok()?)
}

/// parse leaves out the header and lines it does not understand.
pub fn parse(text: &str, proto: &'static str) -> Vec<Row> {
    let lines = text.lines().skip(1);
    lines.filter_map(|l| parse_line(l, proto)).collect()
}

fn parse_line(line: &str, proto: &'static str) -> Option<Row> {
    let is_v6 = proto.ends_with('6');
    let tokens: Vec<&str> = line.split_whitespace().collect();
    let (local_addr, local_port) = split_addr_port(tokens.get(1)?, is_v6)?;
    let (peer_addr, peer_port) = split_addr_port(tokens.get(2)?, is_v6)?;
    Some(Row {
        proto,
        local_addr,
        local_port,
        peer_addr,
        peer_port,
        state: decode_state(tokens.get(3)?).to_string(),
        uid: number(&tokens, 7) as u32,
        inode: number(&tokens, 9),
    })
}

fn number(tokens: &[&str], at: usize) -> u64 {
    tokens.get(at).and_then(|t| t.parse().ok()).unwrap_or(0)
}

// split_addr_port parses "<addr-hex>:<port-hex>" tokens.
// IPv4 (is_v6=false): addr_hex is 8 chars, decoded as 4 LE bytes.
// IPv6 (is_v6=true):  addr_hex is 32 chars, decoded as 4 LE u32 words
//                     each emitting 4 BE bytes.
fn split_addr_port(s: &str, is_v6: bool) -> Option<(String, u16)> {
    let (addr_hex, port_hex) = s.rsplit_once(':')?;
    let port = u16::from_str_radix(port_hex, 16).ok()?;
    let addr = if is_v6 {
        decode_ipv6(addr_hex)?
    } else {
        decode_ipv4(addr_hex)?
    };
    Some((addr, port))
}

fn decode_ipv4(hex: &str) -> Option<String> {
    if hex.len() != 8 {
        return None;
    }
    let bytes = hex_to_bytes(hex)?;
    // Bytes in /proc are stored little-endian; flip.
    Some(format!(
        "{}.{}.{}.{}",
        bytes[3], bytes[2], bytes[1], bytes[0]
    ))
}

fn decode_ipv6(hex: &str) -> Option<String> {
    if hex.len() != 32 {
        return None;
    }
    // /proc/net/tcp6 stores the 16-byte address as four 4-byte
    // little-endian u32 words concatenated. We recover the network-
    // order byte sequence by flipping each 4-byte chunk.
    let mut groups = Vec::with_capacity(8);
    for i in 0..4 {
        let raw = hex_to_bytes(hex.get(i * 8..(i + 1) * 8)?)?;
        groups.push(format!("{:x}", u16::from_be_bytes([raw[3], raw[2]])));
        groups.push(format!("{:x}", u16::from_be_bytes([raw[1], raw[0]])));
    }
    Some(groups.join(":"))
}

fn hex_to_bytes(hex: &str) -> Option<[u8; 4]> {
    Some(u32::from_str_radix(hex, 16).ok()?.to_be_bytes())
}

// decode_state maps the kernel's TCP state code (2 hex chars) to
// the human-readable name.  Source: include/net/tcp_states.h.
fn decode_state(hex: &str) -> &'static str {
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
    fn decode_ipv4_loopback() {
        assert_eq!(decode_ipv4("0100007F").as_deref(), Some("127.0.0.1"));
    }

    #[test]
    fn decode_ipv4_zero() {
        assert_eq!(decode_ipv4("00000000").as_deref(), Some("0.0.0.0"));
    }

    #[test]
    fn decode_ipv4_rejects_short_hex() {
        assert_eq!(decode_ipv4("0100").as_deref(), None);
    }

    #[test]
    fn split_addr_port_ipv4() {
        let (a, p) = split_addr_port("0100007F:1A0B", false).unwrap();
        assert_eq!(a, "127.0.0.1");
        assert_eq!(p, 0x1A0B);
    }

    #[test]
    fn split_addr_port_rejects_garbage() {
        assert!(split_addr_port("nothex:zzzz", false).is_none());
    }

    #[test]
    fn decode_ipv6_loopback() {
        // ::1 is stored as 16 bytes [0,0,0,0, 0,0,0,0, 0,0,0,0, 0,0,0,1]
        // grouped LE-per-4: 00000000 00000000 00000000 01000000
        let got = decode_ipv6("00000000000000000000000001000000").unwrap();
        assert_eq!(got, "0:0:0:0:0:0:0:1");
    }

    #[test]
    fn decode_state_known_codes() {
        assert_eq!(decode_state("01"), "ESTABLISHED");
        assert_eq!(decode_state("0A"), "LISTEN");
        assert_eq!(decode_state("06"), "TIME_WAIT");
        assert_eq!(decode_state("ZZ"), "UNKNOWN");
    }

    #[test]
    fn parse_tcp_basic() {
        let text = "\
  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:1A0B 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 38 1
   1: 0100007F:0050 0200A8C0:E89E 01 00000000:00000000 00:00000000 00000000     0        0 99 1
";
        let got = parse(text, "tcp");
        assert_eq!(got.len(), 2);
        assert_eq!(got[0].local_addr, "127.0.0.1");
        assert_eq!(got[0].local_port, 0x1A0B);
        assert_eq!(got[0].state, "LISTEN");
        assert_eq!((got[0].uid, got[0].inode), (0, 38));
        assert_eq!(got[1].state, "ESTABLISHED");
        assert_eq!(got[1].peer_addr, "192.168.0.2");
        assert_eq!(got[1].peer_port, 0xE89E);
    }

    #[test]
    fn parse_tcp_skips_header_only() {
        let text =
            "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n";
        assert!(parse(text, "tcp").is_empty());
    }

    #[test]
    fn parse_tcp_drops_short_rows() {
        let text = "  sl local rem st\n   0: malformed\n";
        assert!(parse(text, "tcp").is_empty());
    }

    #[test]
    fn parse_tcp6_basic() {
        // ::1 in /proc/net/tcp6 stored as 32-char LE hex. Port 8080 = 1F90.
        let text = "\
  sl  local_address rem_address st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000000000000000000001000000:1F90 00000000000000000000000000000000:0000 0A ...
";
        let got = parse(text, "tcp6");
        assert_eq!(got.len(), 1);
        assert_eq!(got[0].local_addr, "0:0:0:0:0:0:0:1");
        assert_eq!(got[0].local_port, 0x1F90);
        assert_eq!(got[0].state, "LISTEN");
    }

    #[test]
    fn listening_and_unreadable_tables() {
        let head = "header\n";
        let line = |peer: &str, st: &str| format!("0: 00000000:0035 00000000:{peer} {st}\n");
        let host = crate::fake::FakeHost::new(|_| true)
            .file(
                "/proc/net/tcp",
                &format!("{head}{}{}", line("0000", "0A"), line("0001", "01")),
            )
            .file(
                "/proc/net/udp",
                &format!("{head}{}{}", line("0000", "07"), line("0001", "01")),
            );
        let rows = read(&host, &[TCP, UDP].concat()).unwrap();
        let got: Vec<_> = rows.iter().map(|r| (r.proto, r.listens())).collect();
        assert_eq!(
            got,
            [("tcp", true), ("tcp", false), ("udp", true), ("udp", false)]
        );
        assert_eq!(client_ports(&host), None);
        let host = host.file(CLIENT_PORTS, "32768\t60999\n");
        assert_eq!(client_ports(&host), Some(32768..=60999));
        let host = host.error("/proc/net/tcp6", HostError::PermissionDenied);
        assert_eq!(read(&host, &TCP), Err(HostError::PermissionDenied));
    }
}
