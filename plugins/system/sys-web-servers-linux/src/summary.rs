//! The answer of `report`, put together from both servers.

use crate::certificate;
use crate::logs::{self, Log, Requests};
use crate::{caddy, nginx};
use collector::host::Host;
use collector::text::clean;
use report::{note, now, FixedCommands, Note};
use serde::Serialize;
use std::collections::BTreeMap;

/// More than this of one kind is not a page anybody reads.
const MAX_ROWS: usize = 500;

#[derive(Serialize, Default, Debug, PartialEq)]
pub struct Server {
    pub level: &'static str,
    pub server: &'static str,
    pub version: String,
    /// None: not all processes could be looked at.
    pub running: Option<bool>,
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

pub fn summary(host: &dyn Host, commands: &dyn FixedCommands) -> Summary {
    let mut out = Summary::default();
    let now = now(host).unwrap_or_default();
    let mut budget = logs::TOTAL;
    for found in [nginx::find(host, commands), caddy::find(host, commands)]
        .into_iter()
        .flatten()
    {
        let server = found.server.server;
        // One that did not start and does not run may not be there at all.
        if found.server.running == Some(true) || !found.server.version.is_empty() {
            out.servers.push(found.server);
        }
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
    if out.servers.is_empty() && out.notes.is_empty() {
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

/// when_running is the level of a server that nothing else is known about.
pub fn when_running(running: Option<bool>) -> &'static str {
    match running {
        Some(true) => "ok",
        Some(false) => "warning",
        None => "unknown",
    }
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

#[cfg(test)]
mod tests {
    use super::*;
    use collector::fake::FakeHost;
    use collector::host::{ExecOutput, HostError};

    struct Refused(&'static str);

    impl FixedCommands for Refused {
        fn command(&self, _: &str) -> Result<ExecOutput, HostError> {
            Err(HostError::classify(self.0))
        }
    }

    struct Installed;

    impl FixedCommands for Installed {
        fn command(&self, name: &str) -> Result<ExecOutput, HostError> {
            match name {
                "nginx-version" => Ok(ExecOutput {
                    stderr: "nginx version: nginx/1.22.1\n".into(),
                    ..Default::default()
                }),
                "caddy-version" => Ok(ExecOutput {
                    stdout: "v2.10.2 h1:x=\n".into(),
                    ..Default::default()
                }),
                _ => Ok(ExecOutput {
                    stdout: "{}".into(),
                    ..Default::default()
                }),
            }
        }
    }

    #[test]
    fn does_not_say_stopped_where_it_may_not_look() {
        let out = summary(&FakeHost::new(|_| false), &Installed);
        let servers: Vec<_> = out.servers.iter().map(|s| (s.running, s.level)).collect();
        assert_eq!(servers, [(None, "unknown"), (None, "unknown")]);
        for server in ["nginx", "caddy"] {
            assert!(out.notes.contains(&note(server, "processes_not_granted")));
        }
    }

    #[test]
    fn a_program_that_was_not_started_is_named_once_and_nothing_is_guessed() {
        let host = FakeHost::new(|_| true).file("/proc/7/comm", "nginx\n");
        let of = |why| {
            let out = summary(&host, &Refused(why));
            let servers: Vec<_> = out.servers.iter().map(|s| (s.server, s.level)).collect();
            (servers, out.notes)
        };
        let unsafe_ = ["nginx", "caddy"]
            .map(|p| note(p, "unsafe_client"))
            .to_vec();
        assert_eq!(
            of("unsafe_program: x"),
            (vec![("nginx", "warning")], unsafe_)
        );
        assert_eq!(
            of("no such file"),
            (vec![], vec![note("nginx, caddy", "none_found")])
        );
    }
}
