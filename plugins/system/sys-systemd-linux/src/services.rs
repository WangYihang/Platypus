//! collect_services: what systemd or OpenRC says about every service (#583).
//! It reports, the server judges. Paged; see docs/plugins/COLLECTORS.md.

use collector::host::{ExecOutput, Host, HostError};
use collector::page::Page;
use collector::text::clean;
use collector::walk::Request;
use serde::Serialize;
use std::collections::BTreeMap;

const SYSTEMCTL: [&str; 2] = ["/usr/bin/systemctl", "/bin/systemctl"];
const RC_STATUS: &str = "/bin/rc-status";

/// Never ExecStart or Environment: they hold passwords. Without --all, units
/// that are inactive are left out, and with them the last run of a job.
const SHOW: [&str; 6] = [
    "show",
    "--all",
    "--no-pager",
    "--property=Id,LoadState,ActiveState,SubState,Result,NRestarts,ExecMainCode,ExecMainStatus,\
     ExecMainExitTimestamp,StateChangeTimestamp,Unit,LastTriggerUSec",
    "*.service",
    "*.timer",
];

/// systemctl writes times in the time zone of its environment.
pub const ENV: [(&str, &str); 2] = [("LC_ALL", "C"), ("TZ", "UTC")];
/// Under the max_invocation_ms of the manifest.
pub const TIMEOUT_MS: u32 = 12_000;
pub const MAX_OUTPUT: usize = 4 << 20;

type Run<'a> = &'a dyn Fn(&str, &[&str]) -> Result<ExecOutput, HostError>;

/// What is empty, 0 or unknown is left out of the answer.
#[derive(Serialize, Default, Debug, Clone, PartialEq)]
pub struct Item {
    /// Of systemd with .service or .timer.
    pub name: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub load: String,
    /// ActiveState, or the state that OpenRC names.
    pub active: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub sub: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub result: String,
    /// Automatic restarts. None: not counted, by systemd before 235 or for a
    /// service that OpenRC does not supervise.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub restarts: Option<u64>,
    /// How the main process ended the last time: one of the two, or none if
    /// it runs or has not run since the host started.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub exit_code: Option<i32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub signal: Option<i32>,
    #[serde(skip_serializing_if = "is_zero")]
    pub exited_at_unix: i64,
    #[serde(skip_serializing_if = "is_zero")]
    pub changed_at_unix: i64,
    /// Of a timer: what it starts, and when it last did.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub triggers: String,
    #[serde(skip_serializing_if = "is_zero")]
    pub triggered_at_unix: i64,
}

fn is_zero(n: &i64) -> bool {
    *n == 0
}

#[derive(Serialize, Debug)]
pub struct Response {
    /// systemd or openrc.
    pub manager: &'static str,
    /// By name.
    pub items: Vec<Item>,
    /// Pass it back as cursor, until done.
    pub next_cursor: String,
    pub done: bool,
    /// Why this host has no services to report.
    #[serde(skip_serializing_if = "str::is_empty")]
    pub unavailable: &'static str,
}

/// collect returns the services after the one that the cursor names.
pub fn collect(host: &dyn Host, run: Run, req: &Request) -> Result<Response, String> {
    let mut page = Page::new(host, req.max_items, req.max_bytes, Item::clone);
    let (manager, services) = read(run)?;
    let mut left = services
        .into_values()
        .filter(|s| s.name > req.cursor)
        .peekable();
    while let Some(service) = left.peek() {
        if page.push(service.clone()).is_err() {
            break;
        }
        left.next();
    }
    let done = left.peek().is_none();
    Ok(Response {
        next_cursor: match page.items.last() {
            Some(last) if !done => last.name.clone(),
            _ => String::new(),
        },
        items: page.items,
        done,
        unavailable: match manager {
            "" => "neither systemd nor OpenRC",
            _ => "",
        },
        manager,
    })
}

type Services = BTreeMap<String, Item>;

/// read asks systemd, and OpenRC where systemd does not run. The manager is
/// empty with neither.
fn read(run: Run) -> Result<(&'static str, Services), String> {
    if let Some(out) = first(run, &SYSTEMCTL, &SHOW)? {
        // What systemctl says in a container, or where it is only installed.
        if !out.stderr.contains("not been booted with systemd") {
            return Ok(("systemd", systemd(&whole("systemctl", out)?)));
        }
    }
    let services = match first(run, &[RC_STATUS], &["-f", "ini"])? {
        Some(out) => openrc(&whole("rc-status", out)?),
        None => Services::new(),
    };
    // It answers without services where OpenRC is only installed.
    let manager = if services.is_empty() { "" } else { "openrc" };
    Ok((manager, services))
}

/// first runs the command at the first of the paths that has it.
fn first(run: Run, paths: &[&str], args: &[&str]) -> Result<Option<ExecOutput>, String> {
    for path in paths {
        match run(path, args) {
            Ok(out) => return Ok(Some(out)),
            Err(HostError::NotFound) => {}
            Err(e) => return Err(format!("{path}: {}", e.message())),
        }
    }
    Ok(None)
}

fn whole(name: &str, out: ExecOutput) -> Result<String, String> {
    match out.exit_code {
        0 if out.stdout_truncated => Err(format!("{name}: the answer is over 4 MiB")),
        0 => Ok(out.stdout),
        -1 => Err(format!("{name}: no answer within 12 seconds")),
        code => Err(format!(
            "{name}: exit code {code}: {}",
            clean(&out.stderr, 300)
        )),
    }
}

/// systemd reads the answer of systemctl show: a block for each unit.
fn systemd(stdout: &str) -> Services {
    let items = stdout.split("\n\n").map(unit);
    items
        // Units that others only refer to.
        .filter(|s| !s.name.is_empty() && (s.load != "not-found" || s.active != "inactive"))
        .map(|s| (s.name.clone(), s))
        .collect()
}

fn unit(block: &str) -> Item {
    let mut s = Item::default();
    let (mut how, mut status) = ("", None);
    for (key, value) in block.lines().filter_map(|l| l.split_once('=')) {
        match key {
            "Id" => s.name = value.into(),
            "LoadState" => s.load = value.into(),
            "ActiveState" => s.active = value.into(),
            "SubState" => s.sub = value.into(),
            "Result" => s.result = value.into(),
            "NRestarts" => s.restarts = value.parse().ok(),
            "ExecMainCode" => how = value,
            "ExecMainStatus" => status = value.parse().ok(),
            "ExecMainExitTimestamp" => s.exited_at_unix = unix(value),
            "StateChangeTimestamp" => s.changed_at_unix = unix(value),
            "Unit" => s.triggers = value.into(),
            "LastTriggerUSec" => s.triggered_at_unix = unix(value),
            _ => {}
        }
    }
    // CLD_EXITED, CLD_KILLED and CLD_DUMPED of waitid(2).
    match how {
        "1" => s.exit_code = status,
        "2" | "3" => s.signal = status,
        _ => {}
    }
    s
}

/// unix reads "Wed 2026-12-23 06:36:16 UTC"; 0 is never.
fn unix(text: &str) -> i64 {
    let mut parts = text.split(' ').skip(1);
    let (date, time, zone) = (parts.next(), parts.next(), parts.next());
    let numbers = |s: Option<&str>, by| -> Option<[i64; 3]> {
        let n: Result<Vec<i64>, _> = s?.split(by).map(str::parse).collect();
        n.ok()?.try_into().ok()
    };
    match (numbers(date, '-'), numbers(time, ':'), zone) {
        (Some([y, m, d]), Some([hour, min, sec]), Some("UTC")) => {
            days(y, m, d) * 86_400 + hour * 3600 + min * 60 + sec
        }
        _ => 0,
    }
}

/// days since 1970-01-01, with years that start in March.
fn days(y: i64, m: i64, d: i64) -> i64 {
    let (y, m) = if m > 2 { (y, m - 3) } else { (y - 1, m + 9) };
    y * 365 + y / 4 - y / 100 + y / 400 + (153 * m + 2) / 5 + d - 1 - 719_468
}

/// openrc reads lines like "sshd =  started 00:01:02 (3)", where the last is
/// how often a supervised service was restarted. The lines "[default]"
/// between them are runlevels.
fn openrc(stdout: &str) -> Services {
    let mut out = Services::new();
    for (name, state) in stdout.lines().filter_map(|l| l.split_once(" = ")) {
        let mut words = state.split_whitespace();
        let active = words.next().unwrap_or_default().to_string();
        let restarts = words.last().and_then(|w| {
            let count = w.strip_prefix('(')?.strip_suffix(')')?;
            count.parse().ok()
        });
        out.entry(name.to_string()).or_insert(Item {
            name: name.to_string(),
            active,
            restarts,
            ..Default::default()
        });
    }
    out
}

#[cfg(test)]
#[path = "services_test.rs"]
mod tests;
