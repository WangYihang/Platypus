//! One reply: what fits in it, and what has to be said about data that
//! is not in it.

use crate::event::{Accounts, Event, MAX_COMMAND};
use crate::host::{read_small, Host, HostError};
use crate::text::{clean, cut, json_len};
use crate::time::Zone;
use serde::Serialize;
use std::cell::OnceCell;
use std::collections::BTreeMap;

const DEFAULT_MAX_ITEMS: usize = 1000;
const MAX_MAX_ITEMS: usize = 5000;
const DEFAULT_MAX_BYTES: usize = 400_000;
const MIN_MAX_BYTES: usize = 16_384;
const MAX_MAX_BYTES: usize = 700_000;
/// Room for the reply's other fields: errors, statuses, the cursor.
const ENVELOPE: usize = 8 * 1024;
const MAX_ERRORS: usize = 12;
/// Bytes read or unpacked and commands run by one page. With what it
/// takes to read a compressed file once more, this stays well within
/// the 30 seconds a call has.
const MAX_COST: u64 = 48 << 20;
pub const MAX_EXECS: u32 = 2;
/// Failed attempts that one page leaves out. They cost time to read too.
const MAX_LEFT_OUT: usize = 50_000;

const PASSWD: &str = "/etc/passwd";
const LOCALTIME: &str = "/etc/localtime";

#[derive(Serialize, Debug, Clone, PartialEq)]
pub struct SourceStatus {
    pub source: &'static str,
    pub path: String,
    pub available: bool,
    pub reason: String,
    /// Everything the source has from here on was read; in seconds, like
    /// since. None when that is not known or it has no records.
    pub covers_from_ts: Option<i64>,
}

#[derive(Serialize, Debug)]
pub struct Reply {
    pub events: Vec<Event>,
    pub next_cursor: String,
    pub done: bool,
    pub truncated: bool,
    pub errors: Vec<String>,
    pub sources_status: Vec<SourceStatus>,
}

pub struct Page<'a> {
    pub host: &'a dyn Host,
    events: Vec<Event>,
    used: usize,
    max_items: usize,
    max_bytes: usize,
    truncated: bool,
    /// An event did not fit.
    full: bool,
    /// Failed attempts are left out, and how many were.
    pub without_failed: bool,
    left_out: usize,
    /// (what it is about, what happened) and how often; 0 when that is
    /// not counted.
    errors: BTreeMap<(String, String), u64>,
    more_errors: usize,
    statuses: Vec<SourceStatus>,
    pub cost: u64,
    pub execs: u32,
    accounts: OnceCell<Option<Accounts>>,
    zone: OnceCell<Zone>,
}

fn clamp(asked: i64, default: usize, min: usize, max: usize) -> usize {
    match asked {
        ..=0 => default,
        n => usize::try_from(n).unwrap_or(max).clamp(min, max),
    }
}

impl<'a> Page<'a> {
    pub fn new(host: &'a dyn Host, max_items: i64, max_bytes: i64) -> Self {
        let bytes = clamp(max_bytes, DEFAULT_MAX_BYTES, MIN_MAX_BYTES, MAX_MAX_BYTES);
        Page {
            host,
            events: Vec::new(),
            used: 0,
            max_items: clamp(max_items, DEFAULT_MAX_ITEMS, 1, MAX_MAX_ITEMS),
            max_bytes: bytes - ENVELOPE,
            truncated: false,
            full: false,
            without_failed: false,
            left_out: 0,
            errors: BTreeMap::new(),
            more_errors: 0,
            statuses: Vec::new(),
            cost: 0,
            execs: 0,
            accounts: OnceCell::new(),
            zone: OnceCell::new(),
        }
    }

    /// Whether the page did its share of work.
    pub fn spent(&self) -> bool {
        self.full
            || self.cost > MAX_COST
            || self.events.len() >= self.max_items
            || self.left_out >= MAX_LEFT_OUT
    }

    /// push adds an event, or says the page is full. The first event of a
    /// page always fits: its command is cut further if it has to be.
    pub fn push(&mut self, mut e: Event) -> bool {
        if self.events.len() >= self.max_items {
            return false;
        }
        if self.without_failed && e.is_failed_attempt() {
            self.left_out += 1;
            return true;
        }
        if self.accounts.get().is_none() {
            let accounts = self.read_accounts();
            let _ = self.accounts.set(accounts);
        }
        e.finish(self.accounts.get().and_then(Option::as_ref));
        let mut size = json_len(&e);
        let mut max = MAX_COMMAND;
        while self.used + size > self.max_bytes {
            if !self.events.is_empty() {
                self.full = true;
                return false;
            }
            if max == 0 {
                break;
            }
            max /= 2;
            e.command = cut(&e.command, max).0.to_string();
            e.flag("command_truncated");
            size = json_len(&e);
        }
        self.truncated |= e.is_cut();
        self.used += size;
        self.events.push(e);
        true
    }

    fn error(&mut self, about: &str, what: &str, count: u64) {
        let key = (clean(about, 100).0, clean(what, 200).0);
        if let Some(n) = self.errors.get_mut(&key) {
            *n += count;
        } else if self.errors.len() < MAX_ERRORS {
            self.errors.insert(key, count);
        } else {
            self.more_errors += 1;
        }
    }

    /// note reports something that costs no data.
    pub fn note(&mut self, about: &str, what: &str) {
        self.error(about, what, 0);
    }

    /// lost reports data that was not read.
    pub fn lost(&mut self, about: &str, what: &str) {
        self.truncated = true;
        self.error(about, what, 0);
    }

    /// skipped counts single records or lines that were not used.
    pub fn skipped(&mut self, about: &str, what: &str) {
        self.truncated = true;
        self.error(about, what, 1);
    }

    pub fn status(
        &mut self,
        source: &'static str,
        path: &str,
        available: bool,
        reason: &str,
        covers_from_ts: Option<i64>,
    ) {
        self.statuses.push(SourceStatus {
            source,
            path: path.to_string(),
            available,
            reason: clean(reason, 200).0,
            covers_from_ts,
        });
    }

    fn read_accounts(&mut self) -> Option<Accounts> {
        match read_small(self.host, PASSWD, 4 << 20) {
            Ok(raw) => Some(Accounts::parse(&String::from_utf8_lossy(&raw))),
            Err(e) => {
                let why = format!("{}, user_known is not set", e.message());
                self.note(PASSWD, &why);
                None
            }
        }
    }

    /// zone is the host's time zone, UTC when it is not known.
    pub fn zone(&mut self) -> &Zone {
        if self.zone.get().is_none() {
            let raw = read_small(self.host, LOCALTIME, 1 << 20);
            let why = match &raw {
                // UTC is what this means.
                Err(HostError::NotFound) => None,
                Err(e) => Some(e.message()),
                Ok(_) => Some("not a time zone file".into()),
            };
            let zone = raw.ok().and_then(|raw| Zone::parse(&raw));
            if let (None, Some(why)) = (&zone, why) {
                self.note(LOCALTIME, &format!("{why}, log times are taken as UTC"));
            }
            let _ = self.zone.set(zone.unwrap_or_default());
        }
        self.zone.get_or_init(Zone::default)
    }

    pub fn reply(self, next_cursor: String) -> Reply {
        let mut errors: Vec<String> = self
            .errors
            .into_iter()
            .map(|((about, what), n)| match n {
                0 => format!("{about}: {what}"),
                n => format!("{about}: {n} {what}"),
            })
            .collect();
        if self.more_errors > 0 {
            errors.push(format!("and {} more problems", self.more_errors));
        }
        Reply {
            done: next_cursor.is_empty(),
            next_cursor,
            events: self.events,
            truncated: self.truncated,
            errors,
            sources_status: self.statuses,
        }
    }
}
