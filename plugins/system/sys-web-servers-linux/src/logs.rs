//! The share of 5xx answers in an access log. It is read from its end, and
//! only numbers leave this file.

use crate::certificate::unix;
use collector::host::{stat_file, Host, HostError, CHUNK};
use collector::text::clean;
use report::{note, percent, read_note, Note};
use serde::Serialize;

const DAY: i64 = 86_400;
const PER_LOG: u64 = 8 << 20;
pub const TOTAL: u64 = 24 << 20;
/// A line may be this long; a file without line ends is no log.
const MAX_LINE: usize = 256 << 10;

pub const COMBINED: &str = r#"$remote_addr - $remote_user [$time_local] "$request" $status $body_bytes_sent "$http_referer" "$http_user_agent""#;

#[derive(Debug, PartialEq, Clone)]
pub enum Format {
    /// The log_format of nginx.
    Nginx(String),
    /// Caddy writes an object for each request.
    Json,
}

#[derive(Debug, PartialEq, Clone)]
pub struct Log {
    pub path: String,
    pub format: Format,
}

#[derive(Serialize, Debug, PartialEq)]
pub struct Requests {
    pub level: &'static str,
    pub server: &'static str,
    pub log: String,
    /// The first request that was counted.
    pub since_unix: i64,
    pub requests: u64,
    pub errors_5xx: u64,
    pub errors_percent: f64,
}

struct Count {
    oldest_allowed: i64,
    oldest: Option<i64>,
    requests: u64,
    errors: u64,
    /// A line older than a day was seen: what comes before is older still.
    done: bool,
}

impl Count {
    fn line(&mut self, format: &Pattern, line: &str) {
        match format.read(line) {
            Some((time, _)) if time < self.oldest_allowed => self.done = true,
            Some((time, status)) => {
                self.requests += 1;
                self.errors += u64::from((500..600).contains(&status));
                self.oldest = Some(self.oldest.map_or(time, |o| o.min(time)));
            }
            None => {}
        }
    }
}

/// count reads a log, and the one before it when the log is not a day old.
pub fn count(
    host: &dyn Host,
    server: &'static str,
    log: &Log,
    now: i64,
    budget: &mut u64,
    notes: &mut Vec<Note>,
) -> Result<Requests, Note> {
    let format = Pattern::new(&log.format).ok_or_else(|| note(&log.path, "log_format_unknown"))?;
    let mut count = Count {
        oldest_allowed: now - DAY,
        oldest: None,
        requests: 0,
        errors: 0,
        done: false,
    };
    let mut left = PER_LOG.min(*budget);
    let allowed = left;
    let mut size = backwards(host, &log.path, &format, &mut count, &mut left)
        .map_err(|e| read_note(&log.path, &e))?;
    if !count.done && left > 0 {
        // Often there is none, or it is compressed.
        size += backwards(
            host,
            &format!("{}.1", log.path),
            &format,
            &mut count,
            &mut left,
        )
        .unwrap_or(0);
    }
    *budget -= allowed - left;
    if count.requests == 0 && size > 0 && !count.done {
        return Err(note(&log.path, "log_format_unknown"));
    }
    if left == 0 && !count.done {
        notes.push(note(&log.path, "log_read_in_part"));
    }
    let share = percent(count.errors, count.requests);
    Ok(Requests {
        level: match share {
            // One failure among a few requests is no outage.
            s if s >= 5.0 && count.errors >= 10 => "critical",
            s if s >= 1.0 => "warning",
            _ => "ok",
        },
        server,
        log: clean(&log.path, 300),
        since_unix: count.oldest.unwrap_or(now - DAY),
        requests: count.requests,
        errors_5xx: count.errors,
        errors_percent: share,
    })
}

/// backwards counts the lines of a file from its end and returns its size.
fn backwards(
    host: &dyn Host,
    path: &str,
    format: &Pattern,
    count: &mut Count,
    left: &mut u64,
) -> Result<u64, HostError> {
    let size = stat_file(host, path)?.size;
    let mut at = size;
    let mut rest: Vec<u8> = Vec::new();
    while at > 0 && *left > 0 && !count.done {
        let len = at.min(CHUNK as u64).min(*left);
        at -= len;
        *left -= len;
        let (mut data, _) = host.read_range(path, at, len as usize)?;
        data.extend(std::mem::take(&mut rest));
        // The first line goes on in the part before, unless this is the start.
        let start = match at {
            0 => 0,
            _ => data
                .iter()
                .position(|b| *b == b'\n')
                .map_or(data.len(), |p| p + 1),
        };
        for line in data[start..].split(|b| *b == b'\n').rev() {
            count.line(format, &String::from_utf8_lossy(line));
        }
        data.truncate(start);
        if data.len() > MAX_LINE {
            break;
        }
        rest = data;
    }
    Ok(size)
}

/// How to find the time and the status in a line.
enum Pattern {
    /// The text before each variable, its name, and at last the text after.
    Text(Vec<(String, String)>),
    Json,
}

impl Pattern {
    fn new(format: &Format) -> Option<Self> {
        let Format::Nginx(format) = format else {
            return Some(Self::Json);
        };
        let mut parts = Vec::new();
        let mut before = String::new();
        let mut rest = format.as_str();
        while let Some((text, after)) = rest.split_once('$') {
            before += text;
            let after = after.strip_prefix('{').unwrap_or(after);
            let end = after
                .find(|c: char| !c.is_ascii_alphanumeric() && c != '_')
                .unwrap_or(after.len());
            parts.push((std::mem::take(&mut before), after[..end].to_string()));
            rest = &after[end..];
            rest = rest.strip_prefix('}').unwrap_or(rest);
        }
        parts.push((before + rest, String::new()));
        let has = |names: &[&str]| parts.iter().any(|(_, n)| names.contains(&n.as_str()));
        (has(&["status"]) && has(&["time_local", "time_iso8601", "msec"]))
            .then_some(Self::Text(parts))
    }

    /// read returns the time and the status of a line.
    fn read(&self, line: &str) -> Option<(i64, u16)> {
        let parts = match self {
            Self::Json => {
                let v: serde_json::Value = serde_json::from_str(line).ok()?;
                return Some((v["ts"].as_f64()? as i64, v["status"].as_u64()? as u16));
            }
            Self::Text(parts) => parts,
        };
        let (mut time, mut status) = (None, None);
        let mut rest = line.strip_prefix(parts[0].0.as_str())?;
        for (i, (_, name)) in parts.iter().enumerate() {
            let next = parts.get(i + 1).map_or("", |(text, _)| text);
            let value = match next {
                "" => rest,
                next => {
                    let (value, after) = rest.split_once(next)?;
                    rest = after;
                    value
                }
            };
            match name.as_str() {
                "status" => status = value.trim_matches('"').parse().ok(),
                "time_local" => time = time_local(value),
                "time_iso8601" => time = time_iso(value),
                "msec" => time = value.parse::<f64>().ok().map(|t| t as i64),
                _ => {}
            }
            if let (Some(time), Some(status)) = (time, status) {
                return Some((time, status));
            }
        }
        None
    }
}

const MONTHS: &str = "JanFebMarAprMayJunJulAugSepOctNovDec";

/// time_local reads 23/Dec/2026:17:04:05 +0100.
fn time_local(s: &str) -> Option<i64> {
    let month = MONTHS.find(s.get(3..6)?)? as i64 / 3 + 1;
    seconds(
        unix(number(s, 7, 4)?, month, number(s, 0, 2)?),
        s.get(12..)?,
    )
}

/// time_iso reads 2026-12-23T17:04:05+01:00.
fn time_iso(s: &str) -> Option<i64> {
    seconds(
        unix(number(s, 0, 4)?, number(s, 5, 2)?, number(s, 8, 2)?),
        s.get(11..)?,
    )
}

/// seconds adds 17:04:05 and takes away the zone, +0100, +01:00 or Z.
fn seconds(day: i64, s: &str) -> Option<i64> {
    let time = day + number(s, 0, 2)? * 3600 + number(s, 3, 2)? * 60 + number(s, 6, 2)?;
    let zone = s.get(8..)?.trim().replace(':', "");
    let offset = match zone.as_bytes().first()? {
        b'+' => 1,
        b'-' => -1,
        _ => return Some(time),
    };
    Some(time - offset * (number(&zone, 1, 2)? * 3600 + number(&zone, 3, 2)? * 60))
}

fn number(s: &str, at: usize, len: usize) -> Option<i64> {
    s.get(at..at + len)?.parse().ok()
}

#[cfg(test)]
mod tests {
    use super::*;
    use collector::fake::FakeHost;

    const NOW: i64 = 1_798_045_445; // 2026-12-23T17:04:05Z

    fn line(time: &str, status: u16) -> String {
        format!("10.0.0.1 - bob [{time}] \"GET /?token=x HTTP/1.1\" {status} 12 \"-\" \"curl/8 \\x22 500 \"\n")
    }

    fn log(format: &str) -> Log {
        Log {
            path: "/var/log/nginx/access.log".into(),
            format: Format::Nginx(format.into()),
        }
    }

    fn count_in(host: &FakeHost, log: &Log) -> (Result<Requests, Note>, Vec<Note>) {
        let (mut budget, mut notes) = (TOTAL, Vec::new());
        (
            count(host, "nginx", log, NOW, &mut budget, &mut notes),
            notes,
        )
    }

    #[test]
    fn reads_the_time_and_the_status_wherever_they_are() {
        for (format, line) in [
            (COMBINED, line("23/Dec/2026:18:04:05 +0100", 502)),
            (
                "$time_iso8601|${status}",
                "2026-12-23T11:34:05-05:30|502".into(),
            ),
            (
                r#"{"t":$msec,"s":"$status","r":"$request"}"#,
                r#"{"t":1798045445.123,"s":"502","r":"x"}"#.into(),
            ),
        ] {
            assert_eq!(
                Pattern::new(&Format::Nginx(format.into()))
                    .unwrap()
                    .read(&line),
                Some((NOW, 502)),
                "{format}"
            );
        }
        let caddy = r#"{"level":"info","ts":1798045445.9,"request":{"headers":{"X":["\"status\":200"]}},"status":502}"#;
        assert_eq!(Pattern::Json.read(caddy), Some((NOW, 502)));
        assert!(Pattern::new(&Format::Nginx("$remote_addr $status".into())).is_none());
    }

    #[test]
    fn counts_the_last_day_and_the_log_before() {
        let host = FakeHost::new(|_| true)
            .file(
                "/var/log/nginx/access.log",
                &(line("23/Dec/2026:01:00:00 +0000", 200)
                    + &line("23/Dec/2026:02:00:00 +0000", 504)),
            )
            .file(
                "/var/log/nginx/access.log.1",
                &(line("22/Dec/2026:17:04:04 +0000", 500)
                    + &line("22/Dec/2026:17:04:05 +0000", 404)),
            );
        let (got, notes) = count_in(&host, &log(COMBINED));
        let got = got.unwrap();
        assert_eq!(
            (got.requests, got.errors_5xx, got.errors_percent, got.level),
            (3, 1, 33.33, "warning")
        );
        assert_eq!((got.since_unix, notes.len()), (NOW - DAY, 0));
    }

    #[test]
    fn stops_at_its_limit_and_says_so() {
        let one = line("23/Dec/2026:17:00:00 +0000", 200);
        let lines = (PER_LOG as usize / one.len()) + 1000;
        let host = FakeHost::new(|_| true).file("/var/log/nginx/access.log", &one.repeat(lines));
        let (got, notes) = count_in(&host, &log(COMBINED));
        assert_eq!(got.unwrap().requests, PER_LOG / one.len() as u64);
        assert_eq!(
            notes,
            [note("/var/log/nginx/access.log", "log_read_in_part")]
        );
    }

    #[test]
    fn says_what_it_cannot_read() {
        let host = FakeHost::new(|_| true).file("/var/log/nginx/access.log", "something else\n");
        assert_eq!(
            count_in(&host, &log(COMBINED)).0.unwrap_err().note,
            "log_format_unknown"
        );
        let empty = FakeHost::new(|_| true).file("/var/log/nginx/access.log", "");
        assert_eq!(count_in(&empty, &log(COMBINED)).0.unwrap().requests, 0);
        assert_eq!(
            count_in(&FakeHost::new(|_| true), &log(COMBINED))
                .0
                .unwrap_err()
                .note,
            "missing"
        );
    }
}
