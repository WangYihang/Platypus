//! When a certificate ends. Only the first of a file is read, which is the
//! server's own.

use base64::Engine;
use collector::host::{read_file, stat_file, Host};

const MAX_FILE: usize = 256 << 10;
const DAY: i64 = 86_400;

/// read returns the level and the end, or the code of why not.
pub fn read(host: &dyn Host, path: &str, now: i64) -> Result<(&'static str, i64), &'static str> {
    let stat = stat_file(host, path).map_err(|e| e.code())?;
    let (data, _) = read_file(host, path, stat.size, MAX_FILE).map_err(|e| e.code())?;
    let (start, end) = der(&data)
        .as_deref()
        .and_then(validity)
        .ok_or("no_certificate")?;
    // Those renewed by themselves are, with a third of their time left.
    let soon = ((end - start) / 6).min(14 * DAY);
    let level = match end - now {
        left if left <= 0 => "critical",
        left if left < soon => "warning",
        _ => "ok",
    };
    Ok((level, end))
}

/// The certificate as bytes: a file may have the private key as well.
fn der(file: &[u8]) -> Option<Vec<u8>> {
    let text = std::str::from_utf8(file).ok()?;
    let body = text.split_once("-----BEGIN CERTIFICATE-----")?.1;
    let body: String = body.split_once("-----END")?.0.split_whitespace().collect();
    base64::engine::general_purpose::STANDARD.decode(body).ok()
}

/// validity walks Certificate > TBSCertificate > [version], serial,
/// algorithm, issuer, validity (RFC 5280, 4.1).
fn validity(der: &[u8]) -> Option<(i64, i64)> {
    let mut fields = element(element(der)?.1)?.1;
    if element(fields)?.0 == 0xa0 {
        fields = element(fields)?.2;
    }
    for _ in 0..3 {
        fields = element(fields)?.2;
    }
    let (_, start, rest) = element(element(fields)?.1)?;
    let (_, end, _) = element(rest)?;
    Some((time(start)?, time(end)?))
}

/// element returns the tag, the content and what follows.
fn element(der: &[u8]) -> Option<(u8, &[u8], &[u8])> {
    let (&tag, rest) = der.split_first()?;
    let (&first, rest) = rest.split_first()?;
    let (len, rest) = match first {
        0..=0x7f => (first as usize, rest),
        0x81..=0x83 => {
            let (size, rest) = rest.split_at_checked((first & 0x7f) as usize)?;
            (size.iter().fold(0, |n, b| n << 8 | *b as usize), rest)
        }
        _ => return None,
    };
    let (content, rest) = rest.split_at_checked(len)?;
    Some((tag, content, rest))
}

/// time reads YYMMDDHHMMSSZ, or with four digits of the year.
fn time(raw: &[u8]) -> Option<i64> {
    let text = std::str::from_utf8(raw).ok()?.strip_suffix('Z')?;
    let (year, rest) = text.split_at_checked(text.len().checked_sub(10)?)?;
    let year: i64 = match (year.len(), year.parse().ok()?) {
        (2, y @ 0..=49) => 2000 + y,
        (2, y) => 1900 + y,
        (4, y) => y,
        _ => return None,
    };
    let n = |at: usize| rest.get(at..at + 2)?.parse::<i64>().ok();
    Some(unix(year, n(0)?, n(2)?) + n(4)? * 3600 + n(6)? * 60 + n(8)?)
}

/// unix is the start of a day, after Howard Hinnant's days_from_civil.
pub fn unix(year: i64, month: i64, day: i64) -> i64 {
    let y = if month <= 2 { year - 1 } else { year };
    let era = y.div_euclid(400);
    let of_era = y.rem_euclid(400);
    let of_year = (153 * ((month + 9) % 12) + 2) / 5 + day - 1;
    (era * 146_097 + of_era * 365 + of_era / 4 - of_era / 100 + of_year - 719_468) * DAY
}

#[cfg(test)]
mod tests {
    use super::*;
    use collector::fake::FakeHost;

    const FILE: &str = include_str!("../testdata/shop.pem");

    #[test]
    fn says_how_long_is_left() {
        let host = FakeHost::new(|_| true)
            .file("/c.pem", FILE)
            .file("/key", "-----BEGIN PRIVATE KEY-----\n");
        // openssl x509 -enddate: Mar  1 12:00:00 2050 GMT, 100 days after its start.
        let end = 2_529_748_800;
        assert_eq!(read(&host, "/c.pem", end - 15 * DAY), Ok(("ok", end)));
        assert_eq!(read(&host, "/c.pem", end - 13 * DAY), Ok(("warning", end)));
        assert_eq!(read(&host, "/c.pem", end), Ok(("critical", end)));
        assert_eq!(read(&host, "/key", 0), Err("no_certificate"));
        assert_eq!(read(&host, "/none", 0), Err("missing"));
    }

    #[test]
    fn reads_both_forms_of_a_time() {
        assert_eq!(time(b"700101000000Z"), Some(0));
        assert_eq!(time(b"20500301120000Z"), Some(2_529_748_800));
        assert_eq!(time(b"491231235959Z"), Some(2_524_607_999));
        assert_eq!(time(b"x"), None);
        assert_eq!(time(b"9999999999999990301120000Z"), None);
    }

    #[test]
    fn broken_bytes_end_nothing() {
        let good = der(FILE.as_bytes()).unwrap();
        for cut in 0..good.len().min(200) {
            let _ = validity(&good[..cut]);
        }
    }
}
