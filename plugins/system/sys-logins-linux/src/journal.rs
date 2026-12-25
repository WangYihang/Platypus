//! sshd, sudo and su entries of the systemd journal, newest first, one
//! `journalctl --reverse` listing after the other.
//!
//! The listing that follows starts with --until at the oldest time seen
//! so far. Several entries can have that time, and a clock that was set
//! back can put later times among them, so the entries already taken are
//! skipped by the last one's journal cursor, not by time.

use crate::event::{event_key, Event};
use crate::host::{ExecOutput, HostError};
use crate::lines::{assemble, Line};
use crate::logfile::{MAX_OLD, SET_CLOCK};
use crate::message::{service_of, TAGS};
use crate::page::{Page, MAX_EXECS};
use crate::text::{clean, digest};
use crate::time::rfc3339;
use serde::{Deserialize, Serialize};
use serde_json::Value;

pub const COMMANDS: &[&str] = &["/usr/bin/journalctl", "/bin/journalctl"];
const NAME: &str = "journal";
const LINES: usize = 1000;
/// The journal covers the time asked for when it has an entry at most
/// this long before it. An older one can come from a wrong clock.
const COVERAGE_GAP: i64 = 7 * 86_400;
/// Where the first listing starts, in microseconds: the year 2100. With no
/// start, systemd 239 leaves out the newest entries of --reverse with -n; "now"
/// would leave out those of a clock that was ahead.
const END: i64 = 4_102_444_800_000_000;

/// Where reading goes on, and what the text logs have to add; part of
/// the cursor.
#[derive(Debug, Clone, Default, Serialize, Deserialize)]
pub struct JournalPosition {
    /// The oldest time taken, in microseconds, the number of entries
    /// taken since the first one with that time, and the last of them.
    until: Option<i64>,
    taken: usize,
    last: String,
    /// Entries per listing; 0 is LINES.
    lines: usize,
    /// journalctl does not know --output-fields (before systemd 236).
    all_fields: bool,
    old: u32,
    /// The listings are finished.
    listed: bool,
    /// How many of the questions in probe are answered.
    probed: u8,
    /// The newest entry before the time asked for, in seconds, when the
    /// journal does not cover the time after it.
    before: Option<i64>,
    /// An entry from the time asked for was found.
    recent: bool,
    /// The journal goes back to the time asked for.
    covers: bool,
    /// Only some entries can be seen.
    limited: bool,
}

/// What the text logs are read for.
#[derive(Debug, Clone, Copy, Default, PartialEq, Serialize, Deserialize)]
pub enum TextNeed {
    #[default]
    All,
    /// Up to this second.
    Until(i64),
    Nothing,
}

/// Which entries a listing has.
enum Matching {
    Any,
    /// Those of root. They are in the system's files; a user's own file
    /// can be much older than those and says nothing about them.
    Root,
    Logins,
}

impl JournalPosition {
    /// The oldest time taken, in seconds.
    fn oldest(&self) -> Option<i64> {
        self.until.map(|t| t.div_euclid(1_000_000))
    }

    pub fn text_need(&self) -> TextNeed {
        match self.until {
            Some(_) if self.recent && self.covers && !self.limited => TextNeed::Nothing,
            Some(t) if self.recent && !self.limited => TextNeed::Until(t.div_euclid(1_000_000)),
            _ => TextNeed::All,
        }
    }

    fn take(&mut self, entry: &Entry) {
        if self.until.is_none_or(|t| entry.ts_us < t) {
            self.until = Some(entry.ts_us);
            self.taken = 0;
        }
        self.taken += 1;
        self.last.clone_from(&entry.id);
    }
}

struct Entry {
    id: String,
    ts_us: i64,
    line: Line,
}

/// step reads on and says whether the journal is finished; if not, the
/// page is.
pub fn step(page: &mut Page, since: i64, pos: &mut JournalPosition) -> bool {
    while page.execs < MAX_EXECS && !page.spent() {
        let read = if pos.listed {
            probe(page, since, pos)
        } else {
            read_listing(page, since, pos).map(|()| pos.covers.then(|| pos.oldest()))
        };
        match read {
            Ok(None) => {}
            Ok(Some(reach)) => {
                report(page, since, pos, reach);
                return true;
            }
            Err(why) => {
                fail(page, pos, &why);
                return true;
            }
        }
    }
    false
}

fn fail(page: &mut Page, pos: &mut JournalPosition, why: &str) {
    pos.covers = false;
    page.status(
        NAME,
        COMMANDS[0],
        false,
        why,
        pos.oldest().filter(|_| !pos.limited),
    );
    if pos.until.is_some() {
        page.lost(NAME, "older entries were not read");
    }
}

fn arguments(lines: usize, until_us: Option<i64>, fields: Option<&str>) -> Vec<String> {
    let mut args: Vec<String> = ["--no-pager", "-o", "json", "--reverse", "-n"]
        .map(String::from)
        .into();
    args.push(lines.to_string());
    let t = until_us.unwrap_or(END);
    let (s, us) = (t.div_euclid(1_000_000), t.rem_euclid(1_000_000));
    args.push(format!("--until=@{s}.{us:06}"));
    args.extend(fields.map(|f| format!("--output-fields={f}")));
    args
}

fn run(page: &mut Page, args: &[String]) -> Result<ExecOutput, String> {
    for command in COMMANDS {
        match page.host.exec(command, args) {
            Ok(out) => return Ok(out),
            Err(HostError::NotFound) => {}
            Err(e) => return Err(e.message()),
        }
    }
    Err("no journalctl on this system".into())
}

/// list runs journalctl and returns its output; one of an old systemd is
/// asked again without --output-fields.
fn list(
    page: &mut Page,
    pos: &mut JournalPosition,
    lines: usize,
    until_us: Option<i64>,
    matching: Matching,
) -> Result<ExecOutput, String> {
    page.execs += 1;
    loop {
        let fields = "MESSAGE,SYSLOG_IDENTIFIER,SYSLOG_PID,_PID,_UID,_EXE";
        let mut args = arguments(lines, until_us, (!pos.all_fields).then_some(fields));
        match matching {
            Matching::Any => {}
            Matching::Root => args.push("_UID=0".into()),
            Matching::Logins => {
                // Matches on one field are alternatives.
                args.extend(["4", "10"].map(|f| format!("SYSLOG_FACILITY={f}")));
                args.extend(TAGS.iter().map(|t| format!("SYSLOG_IDENTIFIER={t}")));
            }
        }
        let out = run(page, &args)?;
        if out.exit_code == 0 {
            return Ok(out);
        }
        if !pos.all_fields && out.stderr.contains("unrecognized option") {
            pos.all_fields = true;
            continue;
        }
        return Err(match out.exit_code {
            -1 => "journalctl did not finish in time".into(),
            n => format!(
                "journalctl failed ({n}): {}",
                clean(out.stderr.trim(), 120).0
            ),
        });
    }
}

/// newest is the time of the newest entry of any kind, in seconds.
pub fn newest(page: &mut Page, pos: &mut JournalPosition) -> Result<Option<i64>, String> {
    newest_of(page, pos, None, Matching::Any)
}

fn newest_of(
    page: &mut Page,
    pos: &mut JournalPosition,
    until: Option<i64>,
    matching: Matching,
) -> Result<Option<i64>, String> {
    let until_us = until.map(|t| t.saturating_mul(1_000_000));
    let out = list(page, pos, 1, until_us, matching)?;
    let entry = out.stdout.lines().find_map(parse_entry);
    Ok(entry.map(|e| e.ts_us.div_euclid(1_000_000)))
}

/// probe asks one more question about the journal, and returns how far
/// back it goes when that was the last: does it have any entry at all,
/// does it go back to since, and if not, where does it start?
fn probe(
    page: &mut Page,
    since: i64,
    pos: &mut JournalPosition,
) -> Result<Option<Option<i64>>, String> {
    pos.probed += 1;
    match pos.probed {
        1 => {
            if pos.until.is_none() && newest(page, pos)?.is_none() {
                return Err("the journal is empty or cannot be read by the agent".into());
            }
            Ok(None)
        }
        2 if since > 0 => {
            let before = newest_of(page, pos, Some(since), Matching::Root)?;
            pos.covers = before.is_some_and(|t| t >= since - COVERAGE_GAP);
            pos.before = before.filter(|_| !pos.covers);
            // A file that started before the gap has the first entry
            // after it, so the files do not tell.
            let known = pos.covers || pos.before.is_some();
            let taken = pos.oldest().filter(|t| *t > since);
            Ok(known.then(|| before.filter(|_| pos.covers).or(taken)))
        }
        2 => Ok(None),
        _ => {
            let first = first_entry(page, since);
            let taken = pos.oldest().filter(|t| *t > since);
            Ok(Some(first.into_iter().chain(taken).min()))
        }
    }
}

/// first_entry is when the oldest of the system's journal files that
/// start after since does, in seconds. It is only used to say how far the
/// journal goes back, so it is no error when journalctl does not tell.
fn first_entry(page: &mut Page, since: i64) -> Option<i64> {
    page.execs += 1;
    let out = run(page, &["--no-pager", "--header"].map(String::from)).ok()?;
    if out.exit_code != 0 || out.stdout_truncated {
        return None;
    }
    parse_header(&out.stdout)
        .filter(|t| *t > since && *t >= SET_CLOCK)
        .min()
}

/// parse_header finds the time of the first entry of each file, except
/// for users' own files:
///
///   File path: /var/log/journal/.../system.journal
///   Head realtime timestamp: Sat 2026-01-03 12:00:00 UTC (6477a0a0f1000)
fn parse_header(text: &str) -> impl Iterator<Item = i64> + '_ {
    let mut users = false;
    text.lines().filter_map(move |line| {
        let (name, value) = line.split_once(": ")?;
        // The case of the names has changed over time.
        match name.to_ascii_lowercase().as_str() {
            "file path" => {
                users = value.rsplit('/').next()?.starts_with("user-");
                None
            }
            "head realtime timestamp" if !users => {
                let (_, hex) = value.trim_end().strip_suffix(')')?.rsplit_once('(')?;
                Some(i64::from_str_radix(hex, 16).ok()?.div_euclid(1_000_000))
            }
            _ => None,
        }
    })
}

/// report gives the status of a journal that was read to its end.
fn report(page: &mut Page, since: i64, pos: &JournalPosition, reach: Option<i64>) {
    if pos.limited {
        let why = "the agent can only see some of the entries";
        page.status(NAME, COMMANDS[0], true, why, None);
        return;
    }
    let mut reasons = vec![];
    if pos.until.is_none() {
        reasons.push("no sshd, sudo or su entries".to_string());
    }
    match (pos.before, reach) {
        (Some(t), _) => reasons.push(format!(
            "nothing in the week before the time asked for, an older entry is from {}",
            rfc3339(t)
        )),
        (None, Some(t)) if since > 0 && t > since => {
            reasons.push(format!("records start at {}", rfc3339(t)));
        }
        (None, Some(_)) => {}
        (None, None) => reasons.push("where its records start is not known".into()),
    }
    page.status(NAME, COMMANDS[0], true, &reasons.join("; "), reach);
}

/// What journalctl says besides its output, such as files it cannot read.
fn read_stderr(page: &mut Page, pos: &mut JournalPosition, stderr: &str) {
    if stderr.contains("not seeing messages") {
        pos.limited = true;
        return;
    }
    let lines = stderr.lines().filter(|l| !l.trim().is_empty());
    lines.take(3).for_each(|l| page.lost(NAME, l));
}

/// read_listing takes the entries of one listing; pos.listed says whether
/// it was the last one.
fn read_listing(page: &mut Page, since: i64, pos: &mut JournalPosition) -> Result<(), String> {
    let lines = if pos.lines == 0 { LINES } else { pos.lines };
    let asked = lines + pos.taken;
    let out = list(page, pos, asked, pos.until, Matching::Logins)?;
    if out.stdout_truncated {
        // The agent keeps the end of the output, and the newest entries
        // are at the start.
        pos.lines = lines / 4;
        return match pos.lines {
            0 => Err("an entry is too large to read".into()),
            _ => Ok(()),
        };
    }
    read_stderr(page, pos, &out.stderr);
    let total = out.stdout.lines().filter(|l| !l.trim().is_empty()).count();
    let mut entries: Vec<Entry> = out.stdout.lines().filter_map(parse_entry).collect();
    if entries.len() < total {
        page.lost(NAME, "some output of journalctl could not be read");
    }
    let last = entries.iter().position(|e| e.id == pos.last);
    entries.drain(..last.map_or(0, |i| i + 1));
    let more = total >= asked;
    if more && entries.is_empty() {
        // More entries than asked for have the same time.
        page.lost(
            NAME,
            "too many entries with the same time, some were not read",
        );
        pos.until = pos.until.map(|t| t - 1);
        (pos.taken, pos.last) = (0, String::new());
        return Ok(());
    }
    let room = take_entries(page, since, pos, entries, more);
    pos.listed = room && (!more || pos.old >= MAX_OLD);
    pos.covers = pos.listed && pos.old >= MAX_OLD;
    Ok(())
}

/// take_entries pushes the entries, newest first, and says whether the
/// page still has room.
fn take_entries(
    page: &mut Page,
    since: i64,
    pos: &mut JournalPosition,
    mut entries: Vec<Entry>,
    more: bool,
) -> bool {
    entries.reverse();
    let lines = entries.iter_mut().map(|e| std::mem::take(&mut e.line));
    let (slots, incomplete) = assemble(lines.collect());
    let lead = if more && incomplete < entries.len() {
        incomplete
    } else {
        0
    };
    for (entry, slot) in entries.iter().zip(slots).skip(lead).rev() {
        let recent = entry.ts_us.div_euclid(1_000_000) >= since;
        if let Some(e) = slot.event.filter(|_| recent) {
            if !page.push(*e) {
                return false;
            }
        }
        if let Some(problem) = slot.problem.filter(|_| recent) {
            page.skipped(NAME, problem);
        }
        pos.take(entry);
        pos.recent |= recent;
        pos.old = if recent { 0 } else { pos.old + 1 };
        if pos.old >= MAX_OLD {
            break;
        }
    }
    true
}

// ---------- entries ----------

/// text reads a field: a string, an array of bytes when it is not
/// printable UTF-8, or an array of values when the entry has several.
fn text(v: Option<&Value>) -> Option<String> {
    match v? {
        Value::String(s) => Some(s.clone()),
        Value::Array(a) if a.first().is_some_and(Value::is_u64) => {
            let bytes: Vec<u8> = a
                .iter()
                .filter_map(|b| b.as_u64()?.try_into().ok())
                .collect();
            Some(String::from_utf8_lossy(&bytes).into_owned())
        }
        Value::Array(a) => text(a.first()),
        _ => None,
    }
}

fn parse_entry(line: &str) -> Option<Entry> {
    let v: Value = serde_json::from_str(line.trim()).ok()?;
    let field = |name: &str| text(v.get(name));
    let ts_us: i64 = field("__REALTIME_TIMESTAMP")?.parse().ok()?;
    let cursor = field("__CURSOR")?;
    let service = field("SYSLOG_IDENTIFIER").and_then(|t| service_of(&t));
    let pid = field("_PID").or_else(|| field("SYSLOG_PID"));
    let mut base = Event {
        source: NAME,
        ..Default::default()
    };
    if service.is_some_and(|s| !is_verified(s, field("_EXE"), field("_UID"))) {
        base.flag("unverified_sender");
    }
    let msg = field("MESSAGE");
    Some(Entry {
        id: digest(&[cursor.as_bytes()]),
        ts_us,
        line: Line {
            ts_us: Some(ts_us),
            service,
            pid: pid.and_then(|p| p.parse().ok()).unwrap_or(0),
            // journalctl leaves out fields over 4 KiB.
            problem: msg.is_none().then_some("messages are too long, skipped"),
            msg: msg.unwrap_or_default(),
            key: event_key(NAME, cursor.as_bytes(), 0),
            base,
        },
    })
}

/// is_verified uses the fields journald sets itself: any user can send
/// a message with the tag "sshd".
fn is_verified(service: &str, exe: Option<String>, uid: Option<String>) -> bool {
    match exe.as_deref().map(|e| e.rsplit('/').next().unwrap_or(e)) {
        Some(name) => name.starts_with(service),
        None => service != "sshd" || uid.is_none_or(|u| u == "0"),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn every_listing_has_a_start() {
        for (until, want) in [
            (None, "--until=@4102444800.000000"),
            (Some(1_700_000_000_000_042), "--until=@1700000000.000042"),
        ] {
            assert_eq!(arguments(5, until, None)[5..], ["5", want]);
        }
    }

    #[test]
    fn header_of_the_system_files() {
        let text = "File path: /var/log/journal/x/user-1000.journal\n\
Head realtime timestamp: Thu 2026-01-01 00:00:00 UTC (1)\n\
\n\
File Path: /var/log/journal/x/system@a-b-c.journal\n\
Boot ID: 1\n\
Head Realtime Timestamp: Sat 2026-01-03 12:00:00 CET (6477a0a0f1000)\n\
Tail Realtime Timestamp: Sat 2026-01-03 13:00:00 CET (6477a0a0f1001)\n\
File path: /run/log/journal/x/system.journal\n\
Head realtime timestamp: n/a\n\
Head realtime timestamp: x (zz)\n";
        let got: Vec<i64> = parse_header(text).collect();
        assert_eq!(got, [0x6477a0a0f1000_i64 / 1_000_000]);
    }
}
