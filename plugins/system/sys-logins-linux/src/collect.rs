//! collect_auth_events: one page of login, failed login, sudo and su
//! events, source by source.

use crate::host::Host;
use crate::journal::{self, JournalPosition, TextNeed};
use crate::logfile::{self, Log, Position};
use crate::page::{Page, Reply};
use base64::engine::general_purpose::URL_SAFE_NO_PAD;
use base64::Engine;
use serde::{Deserialize, Serialize};
use std::collections::BTreeMap;

const DEFAULT_DAYS: i64 = 30;

#[derive(Deserialize, Default, Debug, Clone)]
pub struct Request {
    /// Empty: all.
    #[serde(default)]
    pub sources: Vec<String>,
    /// Per source, seconds since 1970, inclusive. A source that is not
    /// here goes back 30 days; utmp is always returned in full.
    #[serde(default)]
    pub since: BTreeMap<String, i64>,
    /// The time at the caller. The plugin has no clock; without this it
    /// takes the newest time it finds on the host.
    #[serde(default)]
    pub now: i64,
    /// next_cursor of the previous page; sources, since and now are then
    /// ignored.
    #[serde(default)]
    pub cursor: String,
    /// Leave out failed attempts to log in. Not part of the cursor: a
    /// caller can go on without them from any page.
    #[serde(default)]
    pub without_failed: bool,
    #[serde(default)]
    pub max_items: i64,
    #[serde(default)]
    pub max_bytes: i64,
}

pub const SOURCES: [&str; 5] = ["utmp", "journal", "auth_log", "wtmp", "btmp"];

struct Stage {
    source: usize,
    path: &'static str,
}

/// In reading order: the journal decides what the text logs are read for.
const STAGES: [Stage; 6] = [
    Stage {
        source: 0,
        path: "/run/utmp",
    },
    Stage {
        source: 1,
        path: "",
    },
    Stage {
        source: 2,
        path: "/var/log/auth.log",
    },
    Stage {
        source: 2,
        path: "/var/log/secure",
    },
    Stage {
        source: 3,
        path: "/var/log/wtmp",
    },
    Stage {
        source: 4,
        path: "/var/log/btmp",
    },
];

#[derive(Debug, Clone, Default, Serialize, Deserialize)]
struct Cursor {
    stage: usize,
    since: [Option<i64>; 5],
    now: i64,
    text: TextNeed,
    journal: JournalPosition,
    file: Position,
}

impl Cursor {
    fn encode(&self) -> String {
        URL_SAFE_NO_PAD.encode(serde_json::to_vec(self).unwrap_or_default())
    }

    fn decode(s: &str) -> Option<Cursor> {
        let raw = URL_SAFE_NO_PAD.decode(s).ok()?;
        serde_json::from_slice(&raw).ok()
    }

    fn start(page: &mut Page, req: &Request) -> Cursor {
        let mut cur = Cursor {
            now: req.now,
            ..Default::default()
        };
        for name in req.sources.iter().chain(req.since.keys()) {
            if !SOURCES.contains(&name.as_str()) {
                page.note(name, "not a source, ignored");
            }
        }
        if cur.now <= 0 {
            cur.now = newest_time(page, &mut cur.journal);
        }
        let default = cur.now - DEFAULT_DAYS * 86_400;
        let mut dated = true;
        for (since, name) in cur.since.iter_mut().zip(SOURCES) {
            if !req.sources.is_empty() && !req.sources.iter().any(|s| s == name) {
                continue;
            }
            let given = req.since.get(name).copied();
            let given = given.or((name == "utmp").then_some(0));
            dated &= given.is_some() || cur.now > 0;
            *since = Some(given.unwrap_or(default).max(0));
        }
        if !dated {
            page.note("since", "the host's time is not known, everything is read");
        }
        cur
    }
}

/// newest_time stands in for the current time: when a log was last
/// written. It is never too late, so nothing is left out for it.
fn newest_time(page: &mut Page, pos: &mut JournalPosition) -> i64 {
    let files = STAGES.iter().filter(|s| !s.path.is_empty());
    let times = files.filter_map(|s| Some(page.host.stat(s.path).ok()?.mtime_unix));
    let newest = times.max().unwrap_or(0);
    // Errors are reported when the journal is read.
    let journal = journal::newest(page, pos).ok().flatten();
    newest.max(journal.unwrap_or(0)).max(0)
}

pub fn collect(host: &dyn Host, req: &Request) -> Reply {
    let mut page = Page::new(host, req.max_items, req.max_bytes);
    page.without_failed = req.without_failed;
    let mut cur = if req.cursor.is_empty() {
        let cur = Cursor::start(&mut page, req);
        if cur.since[3].is_some() {
            let why = "wtmpdb is not supported, it is not read or looked for";
            page.status("wtmpdb", "/var/lib/wtmpdb/wtmp.db", false, why, None);
        }
        cur
    } else if let Some(cur) = Cursor::decode(&req.cursor) {
        cur
    } else {
        page.lost("cursor", "not valid, nothing was read");
        return page.reply(String::new());
    };
    while let Some(stage) = STAGES.get(cur.stage) {
        if page.spent() || !run_stage(&mut page, stage, &mut cur) {
            return page.reply(cur.encode());
        }
        cur.stage += 1;
        cur.file = Position::default();
    }
    page.reply(String::new())
}

/// run_stage says whether the stage is finished; if not, the page is.
fn run_stage(page: &mut Page, stage: &Stage, cur: &mut Cursor) -> bool {
    let Some(since) = cur.since[stage.source] else {
        return true;
    };
    let source = SOURCES[stage.source];
    if source == "journal" {
        let done = journal::step(page, since, &mut cur.journal);
        if done {
            cur.text = cur.journal.text_need();
        }
        return done;
    }
    let text = source == "auth_log";
    let until = match cur.text {
        TextNeed::Nothing if text => {
            let there = page.host.stat(stage.path);
            let reason = match &there {
                Ok(_) => "not read, the journal has these events".into(),
                Err(e) => e.message(),
            };
            page.status(source, stage.path, there.is_ok(), &reason, None);
            return true;
        }
        TextNeed::Until(t) if text => Some(t),
        _ => None,
    };
    let log = Log {
        source,
        path: stage.path,
        text,
        rotated: source != "utmp",
        since,
        until,
        now: cur.now,
    };
    logfile::step(page, &log, &mut cur.file)
}
