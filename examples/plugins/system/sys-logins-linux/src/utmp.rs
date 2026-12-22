//! glibc's utmp records: /var/log/wtmp, /var/log/btmp and /run/utmp.

use crate::event::{Event, Kind};
use std::net::{IpAddr, Ipv4Addr, Ipv6Addr};

/// The record of a machine. Most 64-bit ABIs keep the 32-bit one of 384
/// bytes; aarch64, riscv64 and loongarch64 have 64-bit times and 400.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct Layout {
    pub size: usize,
    big_endian: bool,
}

/// The index is kept in the cursor.
pub const LAYOUTS: [Layout; 4] = [
    Layout {
        size: 384,
        big_endian: false,
    },
    Layout {
        size: 400,
        big_endian: false,
    },
    Layout {
        size: 384,
        big_endian: true,
    },
    Layout {
        size: 400,
        big_endian: true,
    },
];

const BOOT_TIME: i16 = 2;
const RUN_LVL: i16 = 1;
const USER_PROCESS: i16 = 7;
const DEAD_PROCESS: i16 = 8;
const ACCOUNTING: i16 = 9;

#[derive(Debug, Clone)]
pub struct Record<'a> {
    raw: &'a [u8],
    kind: i16,
    pid: i32,
    line: &'a [u8],
    user: &'a [u8],
    host: &'a [u8],
    secs: i64,
    usec: i64,
    addr: [u8; 16],
}

impl Layout {
    fn int<const N: usize>(&self, raw: &[u8], at: usize) -> i64 {
        let mut b = [0; N];
        b.copy_from_slice(&raw[at..at + N]);
        if !self.big_endian {
            b.reverse();
        }
        b.iter().fold(0, |n, x| (n << 8) | i64::from(*x))
    }

    /// parse reads raw, which has size bytes.
    pub fn parse<'a>(&self, raw: &'a [u8]) -> Record<'a> {
        let wide = self.size == 400;
        // An unsigned 32-bit time lasts until 2106.
        let (secs, usec, addr) = if wide {
            (self.int::<8>(raw, 344), self.int::<8>(raw, 352), 360)
        } else {
            (self.int::<4>(raw, 340), self.int::<4>(raw, 344), 348)
        };
        let mut addr_v6 = [0; 16];
        addr_v6.copy_from_slice(&raw[addr..addr + 16]);
        Record {
            raw,
            kind: self.int::<2>(raw, 0) as u16 as i16,
            pid: self.int::<4>(raw, 4) as u32 as i32,
            line: &raw[8..40],
            user: &raw[44..76],
            host: &raw[76..332],
            secs,
            usec,
            addr: addr_v6,
        }
    }

    /// detect finds the layout of a file from its newest records, or None
    /// when most of them make no sense in any. data starts at offset
    /// start of the file.
    pub fn detect(data: &[u8], start: u64) -> Option<usize> {
        let score = |l: &Layout| {
            let records: Vec<_> = l.records(data, start).rev().take(64).collect();
            let good = records.iter().filter(|(_, r)| r.is_typical()).count();
            let bad = records.iter().filter(|(_, r)| !r.is_valid()).count();
            (good > bad).then_some(good * 1000 / records.len().max(1))
        };
        (0..LAYOUTS.len())
            .filter_map(|i| Some((score(&LAYOUTS[i])?, i)))
            .max_by_key(|(score, i)| (*score, std::cmp::Reverse(*i)))
            .map(|(_, i)| i)
    }

    /// The whole records in data with their offsets in the file.
    pub fn records<'a>(
        self,
        data: &'a [u8],
        start: u64,
    ) -> impl DoubleEndedIterator<Item = (u64, Record<'a>)> {
        let skip = (start.next_multiple_of(self.size as u64) - start) as usize;
        data.get(skip..)
            .unwrap_or_default()
            .chunks_exact(self.size)
            .enumerate()
            .map(move |(i, raw)| (start + (skip + i * self.size) as u64, self.parse(raw)))
    }
}

/// c_str is the text up to the first NUL, and whether there is none: then
/// what was written may have been longer.
fn c_str(b: &[u8]) -> (String, bool) {
    let end = b.iter().position(|c| *c == 0);
    let text = &b[..end.unwrap_or(b.len())];
    (String::from_utf8_lossy(text).into_owned(), end.is_none())
}

impl Record<'_> {
    /// Unused records are zero.
    fn is_empty(&self) -> bool {
        self.raw.iter().all(|b| *b == 0)
    }

    /// Whether it looks like what is in every such file: a time after
    /// 2000.
    fn is_typical(&self) -> bool {
        self.in_use() && self.secs > 946_684_800
    }

    fn in_use(&self) -> bool {
        self.is_valid() && !self.is_empty()
    }

    pub fn is_valid(&self) -> bool {
        // 9999-12-31, so that the arithmetic stays far from the limits.
        let time = (0..253_402_300_800).contains(&self.secs) && (0..1_000_000).contains(&self.usec);
        (0..=ACCOUNTING).contains(&self.kind) && time
    }

    /// None for a record without a time that is worth comparing.
    pub fn secs(&self) -> Option<i64> {
        (self.in_use() && self.secs > 0).then_some(self.secs)
    }

    pub fn raw(&self) -> &[u8] {
        self.raw
    }

    fn event_kind(&self, source: &str) -> Option<Kind> {
        let user = c_str(self.user).0;
        match (source, self.kind) {
            (_, 0) => None,
            ("btmp", _) => Some(Kind::LoginFailed),
            ("utmp", USER_PROCESS) => Some(Kind::SessionActive),
            ("utmp", _) => None,
            (_, USER_PROCESS) => Some(Kind::Login),
            (_, DEAD_PROCESS) => Some(Kind::Logout),
            (_, BOOT_TIME) => Some(Kind::Boot),
            (_, RUN_LVL) if user == "shutdown" => Some(Kind::Shutdown),
            _ => None,
        }
    }

    /// event is None for records that say nothing about logins: getty
    /// processes, run levels, clock changes.
    pub fn event(&self, source: &'static str) -> Option<Event> {
        let kind = self.event_kind(source).filter(|_| self.is_valid())?;
        let (line, line_cut) = c_str(self.line);
        let mut e = Event {
            source,
            kind,
            ts_us: self.secs * 1_000_000 + self.usec,
            ..Default::default()
        };
        if kind == Kind::Boot || kind == Kind::Shutdown {
            return Some(e);
        }
        let (user, user_cut) = c_str(self.user);
        let (host, host_cut) = c_str(self.host);
        e.success = match kind {
            Kind::Login => Some(true),
            Kind::LoginFailed => Some(false),
            _ => None,
        };
        e.remote_ip = match remote_ip(&self.addr) {
            Some(ip) => ip.to_string(),
            None if host.parse::<IpAddr>().is_ok() => host.clone(),
            None => String::new(),
        };
        (e.user, e.remote_host, e.tty) = (user, host, line);
        e.pid = i64::from(self.pid.max(0));
        for (cut, flag) in [
            (user_cut, "user_truncated"),
            (host_cut, "remote_host_truncated"),
            (line_cut, "tty_truncated"),
        ] {
            if cut {
                e.flag(flag);
            }
        }
        Some(e)
    }
}

/// The address is in network order whatever the machine's byte order; an
/// IPv4 one is in the first 4 bytes.
fn remote_ip(addr: &[u8; 16]) -> Option<IpAddr> {
    if addr.iter().all(|b| *b == 0) {
        return None;
    }
    if addr[4..].iter().all(|b| *b == 0) {
        return Some(Ipv4Addr::new(addr[0], addr[1], addr[2], addr[3]).into());
    }
    Some(Ipv6Addr::from(*addr).to_canonical())
}

#[cfg(test)]
pub mod tests {
    use super::*;

    pub struct Sample {
        pub kind: i16,
        pub user: &'static str,
        pub line: &'static str,
        pub host: &'static str,
        pub pid: i32,
        pub secs: i64,
        pub usec: i64,
        pub addr: [u8; 16],
    }

    pub const LOGIN: Sample = Sample {
        kind: USER_PROCESS,
        user: "alice",
        line: "pts/0",
        host: "203.0.113.7",
        pid: 4242,
        secs: 1_700_000_000,
        usec: 123_456,
        addr: [203, 0, 113, 7, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0],
    };

    pub fn encode(l: Layout, s: &Sample) -> Vec<u8> {
        let mut raw = vec![0; l.size];
        let mut int = |at: usize, len: usize, n: i64| {
            let mut b = n.to_be_bytes()[8 - len..].to_vec();
            if !l.big_endian {
                b.reverse();
            }
            raw[at..at + len].copy_from_slice(&b);
        };
        int(0, 2, s.kind.into());
        int(4, 4, s.pid.into());
        let (time_at, time_len, addr) = if l.size == 400 {
            (344, 8, 360)
        } else {
            (340, 4, 348)
        };
        int(time_at, time_len, s.secs);
        int(time_at + time_len, time_len, s.usec);
        for (at, max, text) in [(8, 32, s.line), (44, 32, s.user), (76, 256, s.host)] {
            let text = &text.as_bytes()[..text.len().min(max)];
            raw[at..at + text.len()].copy_from_slice(text);
        }
        raw[addr..addr + 16].copy_from_slice(&s.addr);
        raw
    }

    #[test]
    fn every_layout_reads_the_same_event() {
        for (i, l) in LAYOUTS.iter().enumerate() {
            let one = encode(*l, &LOGIN);
            assert_eq!(Layout::detect(&one.repeat(3), 0), Some(i));
            // A chunk that starts inside a record.
            let file = one.repeat(3);
            assert_eq!(l.records(&file[100..], 100).count(), 2);
            let e = l.parse(&one).event("wtmp").unwrap();
            assert_eq!(e.kind, Kind::Login);
            assert_eq!(e.ts_us, 1_700_000_000_123_456);
            assert_eq!(
                (e.user.as_str(), e.tty.as_str(), e.pid),
                ("alice", "pts/0", 4242)
            );
            assert_eq!(
                (e.remote_host.as_str(), e.remote_ip.as_str()),
                ("203.0.113.7", "203.0.113.7")
            );
        }
    }

    #[test]
    fn kinds_per_source() {
        let l = LAYOUTS[0];
        let kind = |kind: i16, user: &'static str, source: &'static str| {
            let raw = encode(
                l,
                &Sample {
                    kind,
                    user,
                    ..LOGIN
                },
            );
            l.parse(&raw).event(source).map(|e| e.kind)
        };
        assert_eq!(kind(6, "root", "btmp"), Some(Kind::LoginFailed));
        assert_eq!(kind(7, "root", "btmp"), Some(Kind::LoginFailed));
        assert_eq!(kind(7, "root", "utmp"), Some(Kind::SessionActive));
        assert_eq!(kind(8, "", "utmp"), None);
        assert_eq!(kind(8, "", "wtmp"), Some(Kind::Logout));
        assert_eq!(kind(2, "reboot", "wtmp"), Some(Kind::Boot));
        assert_eq!(kind(1, "shutdown", "wtmp"), Some(Kind::Shutdown));
        assert_eq!(kind(1, "runlevel", "wtmp"), None);
        assert_eq!(kind(6, "LOGIN", "wtmp"), None);
        assert_eq!(kind(10, "x", "wtmp"), None);
    }

    #[test]
    fn long_names_and_addresses() {
        let l = LAYOUTS[0];
        let mut v6 = [0; 16];
        v6[..2].copy_from_slice(&[0x20, 0x01]);
        v6[15] = 1;
        let raw = encode(
            l,
            &Sample {
                user: "0123456789012345678901234567890123456789",
                host: "gw.example",
                addr: v6,
                ..LOGIN
            },
        );
        let e = l.parse(&raw).event("wtmp").unwrap();
        assert_eq!(e.user.len(), 32);
        assert_eq!(e.flags, ["user_truncated"]);
        assert_eq!(
            (e.remote_host.as_str(), e.remote_ip.as_str()),
            ("gw.example", "2001::1")
        );
        let mut mapped = [0; 16];
        mapped[10..].copy_from_slice(&[255, 255, 10, 0, 0, 1]);
        assert_eq!(remote_ip(&mapped).unwrap().to_string(), "10.0.0.1");
    }

    #[test]
    fn nonsense_is_not_a_layout() {
        assert_eq!(Layout::detect(&[0; 4000], 0), None);
        assert_eq!(
            Layout::detect(&b"plain text, not utmp\n".repeat(500), 0),
            None
        );
        assert_eq!(Layout::detect(&[0xff; 4000], 0), None);
        assert_eq!(Layout::detect(&[1, 2, 3], 0), None);
        for l in LAYOUTS {
            for seed in 0..=255u8 {
                let raw: Vec<u8> = (0..l.size).map(|i| (i as u8).wrapping_mul(seed)).collect();
                let _ = l.parse(&raw).event("wtmp");
            }
        }
    }
}
