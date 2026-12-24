//! Timestamps without a clock: RFC 3339, the traditional syslog format,
//! and the zone in /etc/localtime (TZif with its POSIX rule).

pub const DAY: i64 = 86_400;
const HALF_YEAR: i64 = 183 * DAY;

/// Days since 1970-01-01 of a proleptic Gregorian date.
pub fn days_from_civil(y: i64, m: i64, d: i64) -> i64 {
    let y = if m <= 2 { y - 1 } else { y };
    let era = y.div_euclid(400);
    let yoe = y - era * 400;
    let doy = (153 * ((m + 9) % 12) + 2) / 5 + d - 1;
    era * 146_097 + yoe * 365 + yoe / 4 - yoe / 100 + doy - 719_468
}

pub fn civil_from_days(days: i64) -> (i64, i64, i64) {
    let z = days + 719_468;
    let era = z.div_euclid(146_097);
    let doe = z - era * 146_097;
    let yoe = (doe - doe / 1460 + doe / 36_524 - doe / 146_096) / 365;
    let doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
    let mp = (5 * doy + 2) / 153;
    let m = if mp < 10 { mp + 3 } else { mp - 9 };
    let y = yoe + era * 400 + i64::from(m <= 2);
    (y, m, doy - (153 * mp + 2) / 5 + 1)
}

fn year_of(secs: i64) -> i64 {
    civil_from_days(secs.div_euclid(DAY)).0
}

fn is_leap(y: i64) -> bool {
    y % 4 == 0 && (y % 100 != 0 || y % 400 == 0)
}

fn month_len(y: i64, m: i64) -> i64 {
    match m {
        2 => 28 + i64::from(is_leap(y)),
        4 | 6 | 9 | 11 => 30,
        _ => 31,
    }
}

/// A number made only of ASCII digits, within [min, max].
fn number(s: Option<&str>, min: i64, max: i64) -> Option<i64> {
    let s = s?;
    if s.is_empty() || s.len() > 9 || !s.bytes().all(|b| b.is_ascii_digit()) {
        return None;
    }
    s.parse().ok().filter(|n| (min..=max).contains(n))
}

/// "HH:MM:SS" in seconds; 60 is a leap second.
fn clock(s: Option<&str>) -> Option<i64> {
    let s = s.filter(|s| s.len() == 8)?;
    if s.as_bytes()[2] != b':' || s.as_bytes()[5] != b':' {
        return None;
    }
    let h = number(s.get(0..2), 0, 23)?;
    let m = number(s.get(3..5), 0, 59)?;
    Some(h * 3600 + m * 60 + number(s.get(6..8), 0, 60)?)
}

/// parse_rfc3339 returns microseconds since 1970.
pub fn rfc3339(secs: i64) -> String {
    let (y, m, d) = civil_from_days(secs.div_euclid(DAY));
    let s = secs.rem_euclid(DAY);
    let (hour, min, sec) = (s / 3600, s / 60 % 60, s % 60);
    format!("{y:04}-{m:02}-{d:02}T{hour:02}:{min:02}:{sec:02}Z")
}

pub fn parse_rfc3339(s: &str) -> Option<i64> {
    let b = s.as_bytes();
    if b.len() < 20 || b[4] != b'-' || b[7] != b'-' || b[10] != b'T' {
        return None;
    }
    let (y, m) = (number(s.get(0..4), 1, 9999)?, number(s.get(5..7), 1, 12)?);
    let d = number(s.get(8..10), 1, month_len(y, m))?;
    let secs = days_from_civil(y, m, d) * DAY + clock(s.get(11..19))?;
    let (micros, zone) = fraction(s.get(19..)?)?;
    Some((secs - zone_offset(zone)?) * 1_000_000 + micros)
}

/// Splits ".123456+01:00" into microseconds and the zone.
fn fraction(s: &str) -> Option<(i64, &str)> {
    let Some(rest) = s.strip_prefix('.') else {
        return Some((0, s));
    };
    let end = rest.find(|c: char| !c.is_ascii_digit())?;
    let digits = &rest[..end.min(6)];
    let n = number(Some(digits), 0, 999_999)?;
    Some((n * 10_i64.pow(6 - digits.len() as u32), &rest[end..]))
}

fn zone_offset(s: &str) -> Option<i64> {
    if s == "Z" || s == "z" {
        return Some(0);
    }
    let (sign, rest) = match s.strip_prefix('+') {
        Some(r) => (1, r),
        None => (-1, s.strip_prefix('-')?),
    };
    let digits = rest.replacen(':', "", 1);
    if digits.len() != 4 {
        return None;
    }
    let h = number(digits.get(0..2), 0, 23)?;
    Some(sign * (h * 3600 + number(digits.get(2..4), 0, 59)? * 60))
}

/// A traditional syslog time: no year, no zone.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct Stamp {
    month: i64,
    day: i64,
    secs: i64,
}

/// parse_stamp reads "Jan  2 15:04:05", the first 15 bytes of a line.
pub fn parse_stamp(s: &str) -> Option<Stamp> {
    const MONTHS: &str = "JanFebMarAprMayJunJulAugSepOctNovDec";
    let b = s.as_bytes();
    if b.len() != 15 || b[3] != b' ' || b[6] != b' ' {
        return None;
    }
    let at = MONTHS.find(s.get(0..3)?).filter(|i| i % 3 == 0)?;
    let month = at as i64 / 3 + 1;
    Some(Stamp {
        month,
        day: number(Some(s.get(4..6)?.trim_start()), 1, month_len(2000, month))?,
        secs: clock(s.get(7..15))?,
    })
}

impl Stamp {
    /// resolve finds the year and the zone's offset. near is the time of
    /// the next newer line (or the file's mtime) and latest a time the
    /// line cannot be after. The year is the one closest to near rather
    /// than the last one before it, so a clock that was wrong for a
    /// while does not move the lines before it by a year. Returns
    /// seconds since 1970 and the year.
    pub fn resolve(&self, zone: &Zone, near: i64, latest: i64) -> Option<(i64, i64)> {
        let year = year_of(near);
        // Eight years back reaches a 29 February from any year.
        (year - 8..=year + 1)
            .filter(|y| self.day <= month_len(*y, self.month))
            .map(|y| {
                let local = days_from_civil(y, self.month, self.day) * DAY + self.secs;
                (zone.to_utc(local, near), y)
            })
            .filter(|(t, _)| *t <= latest)
            .min_by_key(|(t, _)| (t - near).abs())
    }
}

/// One of the two switches of a POSIX TZ rule.
#[derive(Debug, Clone, PartialEq)]
enum RuleDay {
    /// Mm.w.d
    Month(i64, i64, i64),
    /// Jn, 1 to 365, 29 February never counted
    Julian(i64),
    /// n, 0 to 365
    Zero(i64),
}

/// A day and the local time on it, in seconds after midnight.
type Switch = (RuleDay, i64);

#[derive(Debug, Clone, PartialEq)]
struct Rule {
    std: i64,
    /// Offset in summer, the switch to it and the one back.
    dst: Option<(i64, Switch, Switch)>,
}

/// Offsets from UTC in seconds.
#[derive(Debug, Clone, Default, PartialEq)]
pub struct Zone {
    first: i64,
    transitions: Vec<(i64, i64)>,
    rule: Option<Rule>,
}

impl Zone {
    fn offset_at(&self, utc: i64) -> i64 {
        let after = self.transitions.partition_point(|(t, _)| *t <= utc);
        if after == self.transitions.len() {
            if let Some(rule) = &self.rule {
                return rule.offset_at(utc);
            }
        }
        match after {
            0 => self.first,
            n => self.transitions[n - 1].1,
        }
    }

    /// to_utc turns local seconds into UTC. Of the two times of an hour
    /// that a clock change repeats it takes the later one that is not
    /// after near; a time that a change skipped is read with the offset
    /// before it.
    fn to_utc(&self, local: i64, near: i64) -> i64 {
        let before = local - self.offset_at(local - DAY);
        let after = local - self.offset_at(local + DAY);
        let valid = |t: i64| t + self.offset_at(t) == local;
        match (valid(before), valid(after)) {
            (true, true) if after <= near => after.max(before),
            (false, true) => after,
            _ => before,
        }
    }

    /// parse reads a TZif file, version 1 or later.
    pub fn parse(data: &[u8]) -> Option<Zone> {
        let v1 = Header::parse(data)?;
        if v1.version == 0 {
            return v1.zone(data.get(44..)?, 4);
        }
        let v2 = data.get(44 + v1.body_len(4)..)?;
        let head = Header::parse(v2)?;
        let mut zone = head.zone(v2.get(44..)?, 8)?;
        let footer = v2.get(44 + head.body_len(8)..)?;
        let footer = std::str::from_utf8(footer).ok()?.trim_matches('\n');
        zone.rule = parse_rule(footer);
        Some(zone)
    }
}

struct Header {
    version: u8,
    /// isutcnt, isstdcnt, leapcnt, timecnt, typecnt, charcnt
    counts: [usize; 6],
}

impl Header {
    fn parse(d: &[u8]) -> Option<Header> {
        let head = d.get(..44)?;
        if &head[..4] != b"TZif" {
            return None;
        }
        let mut counts = [0; 6];
        for (count, b) in counts.iter_mut().zip(head[20..].chunks_exact(4)) {
            *count = u32::from_be_bytes([b[0], b[1], b[2], b[3]]) as usize;
            if *count > 1 << 16 {
                return None;
            }
        }
        Some(Header {
            version: head[4],
            counts,
        })
    }

    fn body_len(&self, time_size: usize) -> usize {
        let [isut, isstd, leap, time, types, chars] = self.counts;
        time * (time_size + 1) + types * 6 + chars + leap * (time_size + 4) + isstd + isut
    }

    fn zone(&self, body: &[u8], time_size: usize) -> Option<Zone> {
        let [_, _, _, time, types, _] = self.counts;
        let times = body.get(..time * time_size)?;
        let index = body.get(times.len()..times.len() + time)?;
        let table = body.get(times.len() + time..)?.get(..types * 6)?;
        let offset = |i: usize| {
            let b = table.get(i * 6..i * 6 + 4)?;
            Some(i64::from(i32::from_be_bytes([b[0], b[1], b[2], b[3]])))
        };
        let transitions = times
            .chunks_exact(time_size)
            .zip(index)
            .map(|(t, i)| {
                let sign = if t[0] & 0x80 != 0 { -1 } else { 0 };
                let at = t.iter().fold(sign, |n: i64, b| (n << 8) | i64::from(*b));
                Some((at, offset(*i as usize)?))
            })
            .collect::<Option<Vec<_>>>()?;
        Some(Zone {
            first: offset(0)?,
            transitions,
            rule: None,
        })
    }
}

impl Rule {
    fn offset_at(&self, utc: i64) -> i64 {
        let Some((dst, start, end)) = &self.dst else {
            return self.std;
        };
        let year = year_of(utc + self.std);
        let start = start.0.secs(year) + start.1 - self.std;
        let end = end.0.secs(year) + end.1 - dst;
        let summer = if start < end {
            start <= utc && utc < end
        } else {
            utc < end || start <= utc
        };
        if summer {
            *dst
        } else {
            self.std
        }
    }
}

impl RuleDay {
    /// Midnight of the day in year, in local seconds.
    fn secs(&self, year: i64) -> i64 {
        let days = match *self {
            RuleDay::Zero(n) => days_from_civil(year, 1, 1) + n,
            RuleDay::Julian(n) => {
                days_from_civil(year, 1, 1) + n - 1 + i64::from(is_leap(year) && n >= 60)
            }
            RuleDay::Month(m, week, weekday) => {
                let first = days_from_civil(year, m, 1);
                // 1970-01-01 was a Thursday (4).
                let day = 1 + (weekday - (first + 4)).rem_euclid(7) + (week - 1) * 7;
                let last = month_len(year, m);
                first - 1 + if day > last { day - 7 } else { day }
            }
        };
        days * DAY
    }
}

/// parse_rule reads a POSIX TZ string such as "CET-1CEST,M3.5.0,M10.5.0/3".
fn parse_rule(s: &str) -> Option<Rule> {
    let mut parts = s.split(',');
    let rest = zone_name(parts.next()?)?;
    let end = rest
        .find(|c: char| !(c.is_ascii_digit() || matches!(c, '+' | '-' | ':')))
        .unwrap_or(rest.len());
    let std = -hours(&rest[..end])?;
    if end == rest.len() {
        return Some(Rule { std, dst: None });
    }
    let dst = match zone_name(&rest[end..])? {
        "" => std + 3600,
        offset => -hours(offset)?,
    };
    let start = rule_day(parts.next()?)?;
    let end = rule_day(parts.next()?)?;
    Some(Rule {
        std,
        dst: Some((dst, start, end)),
    })
}

/// Skips "CET" or "<+03>" and returns what follows.
fn zone_name(s: &str) -> Option<&str> {
    if let Some(quoted) = s.strip_prefix('<') {
        return quoted.split_once('>').map(|(_, rest)| rest);
    }
    let rest = s.trim_start_matches(|c: char| c.is_ascii_alphabetic());
    (rest.len() < s.len()).then_some(rest)
}

/// "[+-]h[h[h]][:mm[:ss]]" in seconds.
fn hours(s: &str) -> Option<i64> {
    let (sign, rest) = match s.strip_prefix('-') {
        Some(r) => (-1, r),
        None => (1, s.strip_prefix('+').unwrap_or(s)),
    };
    let mut parts = rest.split(':');
    let h = number(parts.next(), 0, 167)?;
    let m = number(parts.next().or(Some("0")), 0, 59)?;
    let sec = number(parts.next().or(Some("0")), 0, 59)?;
    Some(sign * (h * 3600 + m * 60 + sec))
}

fn rule_day(s: &str) -> Option<Switch> {
    let (day, time) = match s.split_once('/') {
        Some((d, t)) => (d, hours(t)?),
        None => (s, 2 * 3600),
    };
    let day = if let Some(n) = day.strip_prefix('J') {
        RuleDay::Julian(number(Some(n), 1, 365)?)
    } else if let Some(m) = day.strip_prefix('M') {
        let mut p = m.split('.');
        RuleDay::Month(
            number(p.next(), 1, 12)?,
            number(p.next(), 1, 5)?,
            number(p.next(), 0, 6)?,
        )
    } else {
        RuleDay::Zero(number(Some(day), 0, 365)?)
    };
    Some((day, time))
}

/// latest_for is the time the lines of a file cannot be after.
pub fn latest_for(mtime: i64) -> i64 {
    mtime.saturating_add(DAY).min(i64::MAX - HALF_YEAR)
}

#[cfg(test)]
pub mod tests {
    use super::*;

    pub const NEW_YORK: &str = "EST5EDT,M3.2.0,M11.1.0";

    /// A version 2 TZif file with only a rule, as zic -b slim writes it.
    pub fn tzif(rule: &str, offset: i32) -> Vec<u8> {
        let mut head = b"TZif2".to_vec();
        head.extend([0; 15]);
        for n in [0u32, 0, 0, 0, 1, 4] {
            head.extend(n.to_be_bytes());
        }
        let mut body = offset.to_be_bytes().to_vec();
        body.extend([0, 0]);
        body.extend(b"LMT\0");
        let block = [head, body].concat();
        [block.clone(), block, format!("\n{rule}\n").into_bytes()].concat()
    }

    fn secs(s: &str) -> i64 {
        parse_rfc3339(s).unwrap() / 1_000_000
    }

    fn zone(rule: &str) -> Zone {
        Zone::parse(&tzif(rule, 0)).unwrap()
    }

    #[test]
    fn civil_round_trip() {
        for days in (-800_000..800_000).step_by(97) {
            let (y, m, d) = civil_from_days(days);
            assert_eq!(days_from_civil(y, m, d), days);
        }
        assert_eq!(civil_from_days(0), (1970, 1, 1));
        assert_eq!(days_from_civil(2024, 2, 29), 19_782);
    }

    #[test]
    fn rfc3339() {
        assert_eq!(
            parse_rfc3339("2023-11-14T22:13:20Z"),
            Some(1_700_000_000_000_000)
        );
        assert_eq!(
            parse_rfc3339("2023-11-14T23:13:20.5+01:00"),
            Some(1_700_000_000_500_000)
        );
        assert_eq!(
            parse_rfc3339("2023-11-14T16:43:20.123456789-0530"),
            Some(1_700_000_000_123_456)
        );
        for bad in [
            "2023-02-29T00:00:00Z",
            "2023-11-14T24:13:20Z",
            "2023-11-14T22:13:20",
            "2023-11-14T22:13:20.Z",
            "2023-11-14T22:13:20+1",
            "2023-11-14T22:13:20+é1",
            "20é3-11-14T22:13:20Z",
            "",
        ] {
            assert_eq!(parse_rfc3339(bad), None, "{bad}");
        }
    }

    #[test]
    fn stamps() {
        assert!(parse_stamp("Jan  2 15:04:05").is_some());
        assert!(parse_stamp("Feb 29 15:04:05").is_some());
        for bad in [
            "anF  2 15:04:05",
            "Jan 32 15:04:05",
            "Jan  0 15:04:05",
            "Jan  2 15:04:0é",
            "Jan  2 15-04-05",
            "Jan  2",
        ] {
            assert_eq!(parse_stamp(bad), None, "{bad}");
        }
    }

    #[test]
    fn year_comes_from_the_newer_line() {
        let utc = Zone::default();
        let near = secs("2026-01-03T00:00:00Z");
        let at = |s: &str, near: i64| {
            let got = parse_stamp(s).unwrap();
            got.resolve(&utc, near, latest_for(near)).unwrap()
        };
        assert_eq!(
            at("Jan  2 00:00:00", near),
            (secs("2026-01-02T00:00:00Z"), 2026)
        );
        assert_eq!(
            at("Dec 31 23:59:59", near),
            (secs("2025-12-31T23:59:59Z"), 2025)
        );
        // Never after the file was last written.
        assert_eq!(at("Feb  1 00:00:00", near).1, 2025);
        // The clock was in May for a while: the lines before it, from
        // June, stay in the same year.
        let may = secs("2026-05-01T00:00:00Z");
        let june = parse_stamp("Jun  9 00:00:00").unwrap();
        let latest = secs("2026-06-20T00:00:00Z");
        assert_eq!(june.resolve(&utc, may, latest).unwrap().1, 2026);
        assert_eq!(at("Feb 29 12:00:00", near).1, 2024);
    }

    #[test]
    fn zones() {
        let ny = zone(NEW_YORK);
        assert_eq!(ny.offset_at(secs("2026-01-01T00:00:00Z")), -5 * 3600);
        assert_eq!(ny.offset_at(secs("2026-07-01T00:00:00Z")), -4 * 3600);
        assert_eq!(ny.offset_at(secs("2026-03-08T06:59:59Z")), -5 * 3600);
        assert_eq!(ny.offset_at(secs("2026-03-08T07:00:00Z")), -4 * 3600);
        assert_eq!(ny.offset_at(secs("2026-11-01T05:59:59Z")), -4 * 3600);
        assert_eq!(ny.offset_at(secs("2026-11-01T06:00:00Z")), -5 * 3600);
        // Southern hemisphere, quoted names, odd offsets.
        let sydney = zone("AEST-10AEDT,M10.1.0,M4.1.0/3");
        assert_eq!(sydney.offset_at(secs("2026-01-01T00:00:00Z")), 11 * 3600);
        assert_eq!(sydney.offset_at(secs("2026-07-01T00:00:00Z")), 10 * 3600);
        let kathmandu = zone("<+0545>-5:45");
        assert_eq!(kathmandu.offset_at(0), 5 * 3600 + 45 * 60);
        assert_eq!(parse_rule("IST-1GMT0,M10.5.0,M3.5.0/1").unwrap().std, 3600);
        assert!(parse_rule("EST5EDT,J60/2,300").is_some());
        for bad in ["", "5", "EST", "EST5EDT", "EST5EDT,M13.1.0,M1.1.0", "<+03"] {
            assert_eq!(parse_rule(bad), None, "{bad}");
        }
    }

    #[test]
    fn repeated_and_skipped_hours() {
        let ny = zone(NEW_YORK);
        let stamp = parse_stamp("Nov  1 01:30:00").unwrap();
        let first = secs("2026-11-01T05:30:00Z");
        let second = secs("2026-11-01T06:30:00Z");
        let late = second + 60;
        assert_eq!(stamp.resolve(&ny, late, late), Some((second, 2026)));
        // The newer line was still in the first of the two hours.
        assert_eq!(stamp.resolve(&ny, first + 60, late), Some((first, 2026)));
        // 02:30 did not exist on this day.
        let gap = parse_stamp("Mar  8 02:30:00").unwrap();
        let near = secs("2026-03-08T12:00:00Z");
        let want = secs("2026-03-08T07:30:00Z");
        assert_eq!(gap.resolve(&ny, near, near), Some((want, 2026)));
    }

    #[test]
    fn hostile_tzif() {
        let good = tzif(NEW_YORK, -17_762);
        for n in 0..good.len() {
            let _ = Zone::parse(&good[..n]);
        }
        for i in 0..good.len() {
            let mut bad = good.clone();
            bad[i] = 0xff;
            let _ = Zone::parse(&bad);
        }
    }

    #[test]
    fn system_zone_files() {
        // Both have transitions; the current rule is only in the footer
        // of slim files.
        for (name, winter, summer) in [("America/New_York", -5, -4), ("Europe/Berlin", 1, 2)] {
            let Ok(data) = std::fs::read(format!("/usr/share/zoneinfo/{name}")) else {
                eprintln!("no zoneinfo, skipped");
                return;
            };
            let z = Zone::parse(&data).unwrap();
            assert!(z.rule.is_some());
            for year in ["1999", "2026", "2045"] {
                let at = |day: &str| z.offset_at(secs(&format!("{year}-{day}T12:00:00Z"))) / 3600;
                assert_eq!(
                    (at("01-15"), at("07-15")),
                    (winter, summer),
                    "{name} {year}"
                );
            }
        }
    }
}
