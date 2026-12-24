//! The answer of `report`, put together from both servers.

use crate::certificate;
use crate::logs::{self, Log, Requests};
use crate::{caddy, nginx};
use collector::host::Host;
use collector::text::clean;
use report::{note, now, Commands, Note};
use serde::Serialize;
use std::collections::BTreeMap;

/// More than this of one kind is not a page anybody reads.
const MAX_ROWS: usize = 500;

#[derive(Serialize, Default, Debug, PartialEq)]
pub struct Server {
    pub level: &'static str,
    pub server: &'static str,
    pub version: String,
    pub running: bool,
    /// valid, syntax_ok, invalid or not_tested.
    pub configuration: &'static str,
    pub problem: String,
    /// The file and line of the problem.
    #[serde(rename = "where")]
    pub place: String,
}

#[derive(Serialize, Debug, PartialEq)]
pub struct Site {
    pub server: &'static str,
    pub names: Vec<String>,
    pub addresses: Vec<String>,
}

#[derive(Serialize, Debug, PartialEq)]
pub struct Certificate {
    pub level: &'static str,
    pub names: Vec<String>,
    pub ends_unix: i64,
    pub file: String,
}

/// What the module of a server found.
#[derive(Default, Debug)]
pub struct Found {
    pub server: Server,
    pub sites: Vec<Site>,
    /// The file of each certificate and the names of the sites with it.
    pub certificates: BTreeMap<String, Vec<String>>,
    pub logs: Vec<Log>,
    pub notes: Vec<Note>,
}

#[derive(Serialize, Default, Debug)]
pub struct Summary {
    pub servers: Vec<Server>,
    pub sites: Vec<Site>,
    pub certificates: Vec<Certificate>,
    pub requests: Vec<Requests>,
    pub notes: Vec<Note>,
}

pub fn summary(host: &dyn Host, commands: &dyn Commands) -> Summary {
    let mut out = Summary::default();
    let now = now(host).unwrap_or_default();
    let mut budget = logs::TOTAL;
    for found in [nginx::find(host, commands), caddy::find(host, commands)]
        .into_iter()
        .flatten()
    {
        let server = found.server.server;
        out.servers.push(found.server);
        out.sites.extend(found.sites);
        out.notes.extend(found.notes);
        for (file, names) in found.certificates {
            match certificate::read(host, &file, now) {
                Ok((level, ends_unix)) => out.certificates.push(Certificate {
                    level,
                    names,
                    ends_unix,
                    file: clean(&file, 300),
                }),
                Err(code) => out.notes.push(note(&file, code)),
            }
        }
        for log in found.logs {
            match logs::count(host, server, &log, now, &mut budget, &mut out.notes) {
                Ok(requests) => out.requests.push(requests),
                Err(n) => out.notes.push(n),
            }
        }
    }
    if out.servers.is_empty() {
        out.notes.push(note("nginx, caddy", "none_found"));
    }
    out.certificates.sort_by_key(|c| c.ends_unix);
    if out.sites.len() > MAX_ROWS || out.certificates.len() > MAX_ROWS {
        out.sites.truncate(MAX_ROWS);
        out.certificates.truncate(MAX_ROWS);
        out.notes.push(note("", "list_cut"));
    }
    out
}

/// words cleans names from a configuration, each once.
pub fn words<'a>(from: impl Iterator<Item = &'a str>) -> Vec<String> {
    let mut out: Vec<String> = Vec::new();
    for word in from.take(100).map(|w| clean(w, 253)) {
        if !out.contains(&word) {
            out.push(word);
        }
    }
    out
}
