//! Walks a log and its rotated files from the newest record back: utmp,
//! wtmp, btmp and text logs.

use crate::event::{event_key, Event};
use crate::files::{before_dated, list, read_back, Chunk, Guard, Listing, LogFile, ReadError};
use crate::host::HostError;
use crate::lines::{assemble, Line, Slot};
use crate::message::service_of;
use crate::page::Page;
use crate::time::{latest_for, parse_rfc3339, parse_stamp, rfc3339, Zone};
use crate::utmp::{Layout, LAYOUTS};
use serde::{Deserialize, Serialize};
use std::collections::HashMap;

/// Records in a row that are older than asked for before the rest is
/// taken to be older too. A machine without a clock battery starts with
/// a wrong time and corrects it later, so one old record says little.
pub const MAX_OLD: u32 = 200;
const MAX_RESTARTS: u32 = 2;
/// 2000-01-01. Earlier times come from a clock that was not set.
pub const SET_CLOCK: i64 = 946_684_800;
/// How many files are tried to find one that was renamed.
const MAX_RELOCATE: usize = 8;

/// A log to read.
pub struct Log {
    pub source: &'static str,
    pub path: &'static str,
    pub text: bool,
    pub rotated: bool,
    /// Seconds since 1970, inclusive.
    pub since: i64,
    pub until: Option<i64>,
    pub now: i64,
}

/// Where reading goes on; part of the cursor.
#[derive(Debug, Clone, Default, Serialize, Deserialize)]
pub struct Position {
    started: bool,
    /// The file, see files::order_of, and whether it is read already.
    order: (u8, i64),
    passed: bool,
    /// Everything before this offset is still to be read; None at the end
    /// of the file.
    end: Option<u64>,
    guard: Guard,
    layout: Option<usize>,
    /// The time of the last line that was read, to infer the next.
    near: Option<i64>,
    old: u32,
    restarts: u32,
    /// The time of the oldest record read, as long as nothing newer than
    /// it was left out.
    reach: Option<i64>,
    /// Something was left out: reach stays where it is.
    gap: bool,
}

impl Position {
    fn at_file(&self, order: (u8, i64)) -> Position {
        Position {
            started: true,
            order,
            old: self.old,
            restarts: self.restarts,
            reach: self.reach,
            gap: self.gap,
            ..Default::default()
        }
    }

    fn pass(&mut self, order: (u8, i64)) {
        *self = self.at_file(order);
        self.passed = true;
    }
}

struct Item {
    pos: u64,
    slot: Slot,
}

/// The records of a chunk, oldest first.
#[derive(Default)]
struct Batch {
    items: Vec<Item>,
    /// How many of the first ones are left for the next chunk.
    lead: usize,
}

enum Walk {
    /// The page is full.
    Full,
    /// Only older records are left.
    Old,
    Read,
}

/// step reads on from pos and says whether the log is finished; if not,
/// the page is.
pub fn step(page: &mut Page, log: &Log, pos: &mut Position) -> bool {
    let listing = list(page.host, log.path, log.rotated, log.since, log.now);
    if !pos.started {
        pos.started = true;
        report_skipped(page, log, &listing);
    }
    // What the newest records are in cannot be read.
    pos.gap |= !matches!(&listing.current, None | Some(HostError::NotFound));
    let files = &listing.files;
    while let Some(file) = files
        .iter()
        .find(|f| f.order > pos.order || f.order == pos.order && !pos.passed)
    {
        if pos.passed || pos.end.is_none() && file.order != pos.order {
            *pos = pos.at_file(file.order);
        }
        pos.gap |= listing.has_gap(Some(file.order));
        let read = if file.order == pos.order {
            read_back(page.host, file, pos.end, &pos.guard)
        } else {
            Err(ReadError::Changed)
        };
        let walk = match read {
            Ok(chunk) => walk_chunk(page, log, pos, file, &chunk),
            Err(ReadError::Changed) => relocate(page, log, pos, files),
            Err(ReadError::Host(e)) => {
                page.lost(&file.path, &e.message());
                pos.gap = true;
                pos.pass(file.order);
                Walk::Read
            }
        };
        match walk {
            Walk::Full => return false,
            Walk::Old => {
                report(page, log, pos, &listing);
                return true;
            }
            Walk::Read if page.spent() => return false,
            Walk::Read => {}
        }
    }
    pos.gap |= listing.has_gap(None);
    if !pos.gap {
        pos.reach = match (pos.reach, listing.older.filter(|t| *t >= SET_CLOCK)) {
            (Some(a), Some(b)) => Some(a.min(b)),
            (a, b) => a.or(b),
        };
    }
    report(page, log, pos, &listing);
    true
}

fn report_skipped(page: &mut Page, log: &Log, listing: &Listing) {
    for s in &listing.skipped {
        page.lost(&s.path, &s.why);
    }
    if log.rotated && is_available(listing) && before_dated(log.since, log.now) {
        page.note(
            log.path,
            "rotated files dated more than 400 days ago are not looked for",
        );
    }
}

fn is_available(listing: &Listing) -> bool {
    listing.current.is_none() || listing.files.iter().any(|f| f.order != (0, 0))
}

/// report gives the status of a log that was read to its end.
fn report(page: &mut Page, log: &Log, pos: &Position, listing: &Listing) {
    let available = is_available(listing);
    let missing = match &listing.current {
        None => String::new(),
        Some(e) if available => format!("only rotated files were read: {}", e.message()),
        Some(HostError::NotFound) if !log.text && log.rotated => {
            "no such file; musl systems (Alpine) do not write it, and some distributions use wtmpdb"
                .into()
        }
        Some(e) => e.message(),
    };
    // utmp holds who is logged in now, not a history.
    let history = available && log.rotated;
    let short = if history {
        shortfall(log.since, pos, listing)
    } else {
        String::new()
    };
    let reasons = [missing, short].into_iter().filter(|r| !r.is_empty());
    let reason = reasons.collect::<Vec<_>>().join("; ");
    let reach = pos.reach.filter(|_| history);
    page.status(log.source, log.path, available, &reason, reach);
}

/// shortfall says why the log does not go back to since, or nothing when
/// it does. It may simply be young, so this is not an error.
fn shortfall(since: i64, pos: &Position, listing: &Listing) -> String {
    match pos.reach.map(|t| (t, rfc3339(t))) {
        Some((t, _)) if since > 0 && t <= since => String::new(),
        Some((_, at)) if pos.gap => {
            format!("records are complete from {at}; not everything older could be read")
        }
        None if pos.gap => "not everything could be read".into(),
        Some((_, at)) if since > 0 => {
            format!("records start at {at}; older rotated files were not found")
        }
        Some(_) => String::new(),
        None if listing.files.is_empty() => "the log is empty".into(),
        None => "no records with a time were found".into(),
    }
}

/// relocate finds the file that was being read under its new name after a
/// rotation, or starts the log again.
fn relocate(page: &mut Page, log: &Log, pos: &mut Position, files: &[LogFile]) -> Walk {
    for f in files
        .iter()
        .filter(|f| f.order != pos.order)
        .take(MAX_RELOCATE)
    {
        if page.spent() {
            break;
        }
        let read = read_back(page.host, f, pos.end, &pos.guard);
        page.cost += read.as_ref().map_or(pos.end.unwrap_or(0), |c| c.cost);
        if read.is_ok() {
            pos.order = f.order;
            return Walk::Read;
        }
    }
    if pos.restarts >= MAX_RESTARTS {
        page.lost(
            log.path,
            "kept changing while it was read, the rest was not read",
        );
        pos.gap = true;
        return Walk::Old;
    }
    page.note(log.path, "changed while it was read, started again");
    *pos = Position {
        restarts: pos.restarts + 1,
        started: true,
        ..Default::default()
    };
    Walk::Read
}

fn walk_chunk(
    page: &mut Page,
    log: &Log,
    pos: &mut Position,
    file: &LogFile,
    chunk: &Chunk,
) -> Walk {
    page.cost += chunk.cost;
    if let Some(why) = &chunk.damaged {
        page.lost(&file.path, why);
        pos.gap = true;
    }
    let batch = if log.text {
        text_batch(page, pos, file, chunk)
    } else {
        match binary_batch(page, log, pos, file, chunk) {
            Some(batch) => batch,
            None => {
                page.lost(&file.path, "not in a known utmp format, not read");
                pos.gap = true;
                pos.pass(file.order);
                return Walk::Read;
            }
        }
    };
    if batch.items.is_empty() && chunk.start > 0 {
        page.lost(&file.path, "a line is too long, skipped");
        pos.end = Some(chunk.start);
        pos.guard = chunk.guard(chunk.start);
        return Walk::Read;
    }
    let walk = consume(page, log, pos, &file.path, batch);
    match (&walk, pos.end) {
        (Walk::Read, None | Some(0)) => pos.pass(file.order),
        (_, Some(end)) if end < chunk.end => pos.guard = chunk.guard(end),
        _ => {}
    }
    walk
}

/// consume takes the records from the newest back until the page is full.
fn consume(page: &mut Page, log: &Log, pos: &mut Position, path: &str, batch: Batch) -> Walk {
    for item in batch.items.into_iter().skip(batch.lead).rev() {
        let secs = item.slot.ts_us.map(|t| t.div_euclid(1_000_000));
        let old = secs.map_or(pos.old, |s| if s < log.since { pos.old + 1 } else { 0 });
        let wanted = old == 0 && log.until.is_none_or(|u| secs.is_none_or(|s| s <= u));
        if let Some(e) = item.slot.event.filter(|_| wanted) {
            if !page.push(*e) {
                return Walk::Full;
            }
        }
        if !pos.gap && item.slot.problem.is_none() && secs.is_some_and(|s| s >= SET_CLOCK) {
            pos.reach = secs;
        }
        if let Some(problem) = item.slot.problem.filter(|_| wanted) {
            page.skipped(path, problem);
        }
        pos.old = old;
        pos.end = Some(item.pos);
        pos.near = secs.or(pos.near);
        if pos.old >= MAX_OLD {
            return Walk::Old;
        }
    }
    Walk::Read
}

/// Numbers identical records of the same second, so that each has its
/// own key. The first second of a chunk may have started before it.
struct Ordinals<G> {
    group: Option<G>,
    seen: HashMap<Vec<u8>, usize>,
    /// Records in the first group, until another starts.
    first: usize,
    groups: usize,
}

impl<G: PartialEq> Ordinals<G> {
    fn new() -> Self {
        Ordinals {
            group: None,
            seen: HashMap::new(),
            first: 0,
            groups: 0,
        }
    }

    fn enter(&mut self, group: G) {
        if self.group.as_ref() != Some(&group) {
            self.group = Some(group);
            self.seen.clear();
            self.groups += 1;
        }
        self.first += usize::from(self.groups == 1);
    }

    fn next(&mut self, record: &[u8]) -> usize {
        let n = self.seen.entry(record.to_vec()).or_insert(0);
        *n += 1;
        *n - 1
    }
}

/// lead_of is how many of the first len records to leave for the next
/// chunk; never all of them, so that reading always goes on.
fn lead_of(start: u64, len: usize, incomplete: usize) -> usize {
    if start == 0 || incomplete >= len {
        0
    } else {
        incomplete
    }
}

fn binary_batch(
    page: &mut Page,
    log: &Log,
    pos: &mut Position,
    file: &LogFile,
    chunk: &Chunk,
) -> Option<Batch> {
    if pos.layout.is_none() {
        pos.layout = Layout::detect(&chunk.data, chunk.start);
        let size = LAYOUTS[pos.layout?].size as u64;
        if !chunk.end.is_multiple_of(size) {
            page.skipped(&file.path, "incomplete record at the end, skipped");
        }
    }
    let mut ordinals = Ordinals::new();
    let mut items = Vec::new();
    for (at, r) in LAYOUTS.get(pos.layout?)?.records(&chunk.data, chunk.start) {
        ordinals.enter(r.secs());
        let mut slot = Slot {
            ts_us: r.secs().map(|s| s * 1_000_000),
            ..Default::default()
        };
        if let Some(mut e) = r.event(log.source) {
            e.event_key = event_key(log.source, r.raw(), ordinals.next(r.raw()));
            if slot.ts_us.is_some() {
                slot.event = Some(Box::new(e));
            } else {
                slot.problem = Some("records have no time, skipped");
            }
        } else if !r.is_valid() {
            slot.problem = Some("records are not valid, skipped");
        }
        items.push(Item { pos: at, slot });
    }
    let lead = lead_of(chunk.start, items.len(), ordinals.first);
    Some(Batch { items, lead })
}

fn text_batch(page: &mut Page, pos: &Position, file: &LogFile, chunk: &Chunk) -> Batch {
    let mut lines = split_lines(chunk);
    let growing = file.order == (0, 0) && pos.end.is_none() && !chunk.data.ends_with(b"\n");
    if growing && lines.pop().is_some() {
        let why = "the last line was still being written, left for the next collection";
        page.note(&file.path, why);
    }
    let zone = page.zone();
    // From the newest line back: each year comes from the line after it.
    let latest = latest_for(file.mtime);
    let mut near = pos.near.unwrap_or(file.mtime);
    let mut parsed: Vec<_> = lines
        .iter()
        .rev()
        .map(|(_, raw)| TextLine::parse(raw, zone, &mut near, latest))
        .collect();
    parsed.reverse();
    let mut ordinals = Ordinals::new();
    let assembled = parsed.into_iter().zip(&lines).map(|(l, (_, raw))| {
        ordinals.enter(l.stamp);
        let mut line = l.line;
        if !line.msg.is_empty() {
            // Only the year is not in the line.
            let record = [l.year.to_string().as_bytes(), raw].concat();
            line.key = event_key("auth_log", &record, ordinals.next(raw));
        }
        line
    });
    let (slots, incomplete) = assemble(assembled.collect());
    let incomplete = incomplete.max(ordinals.first);
    let items: Vec<Item> = lines
        .iter()
        .zip(slots)
        .map(|((pos, _), slot)| Item { pos: *pos, slot })
        .collect();
    let lead = lead_of(chunk.start, items.len(), incomplete);
    Batch { items, lead }
}

/// The lines of a chunk with their offsets. The first is left out when it
/// may have started before the chunk.
fn split_lines(chunk: &Chunk) -> Vec<(u64, &[u8])> {
    let mut at = chunk.start;
    chunk
        .data
        .split_inclusive(|b| *b == b'\n')
        .map(|l| {
            at += l.len() as u64;
            (at - l.len() as u64, l.trim_ascii_end())
        })
        .skip(usize::from(chunk.start > 0))
        .collect()
}

struct TextLine {
    line: Line,
    /// The time as written.
    stamp: String,
    /// The inferred year, 0 when it is in the line.
    year: i64,
}

impl TextLine {
    fn parse(raw: &[u8], zone: &Zone, near: &mut i64, latest: i64) -> TextLine {
        let raw = String::from_utf8_lossy(raw);
        let mut out = TextLine {
            line: Line::default(),
            stamp: String::new(),
            year: 0,
        };
        if raw.is_empty() {
            return out;
        }
        let word = raw.split(' ').next().unwrap_or_default();
        let traditional = || {
            let (stamp, rest) = raw.split_at_checked(15)?;
            let (secs, year) = parse_stamp(stamp)?.resolve(zone, *near, latest)?;
            Some((secs * 1_000_000, year, stamp, rest))
        };
        let found = match parse_rfc3339(word) {
            Some(t) => Some((t, 0, word, &raw[word.len()..])),
            None => traditional(),
        };
        let Some((ts_us, year, stamp, rest)) = found else {
            out.line.problem = Some("lines have no readable time, skipped");
            return out;
        };
        *near = ts_us.div_euclid(1_000_000);
        out.line = split_header(rest.trim_start());
        out.line.ts_us = Some(ts_us);
        out.line.base.ts_inferred = year != 0;
        out.stamp = stamp.to_string();
        out.year = year;
        out
    }
}

/// "HOST TAG[PID]: MESSAGE"
fn split_header(s: &str) -> Line {
    let (host, rest) = s.split_once(' ').unwrap_or((s, ""));
    let mut line = Line {
        base: Event {
            source: "auth_log",
            log_host: host.to_string(),
            ..Default::default()
        },
        ..Default::default()
    };
    if rest.starts_with("last message repeated ") {
        line.msg = rest.to_string();
        return line;
    }
    let Some((tag, msg)) = rest.split_once(": ") else {
        return line;
    };
    let (name, pid) = match tag.split_once('[') {
        Some((name, pid)) => (name, pid.trim_end_matches(']').parse::<u32>().unwrap_or(0)),
        None => (tag, 0),
    };
    line.service = service_of(name);
    line.pid = pid.into();
    if line.service.is_some() {
        line.msg = msg.to_string();
    }
    line
}
