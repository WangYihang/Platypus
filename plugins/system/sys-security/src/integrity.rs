//! integrity.*: the kernel tells some things in two places. Where the
//! answers differ, something hides. What hides in both is not noticed;
//! see docs/design/rootkit-indicators.md.

use crate::SecurityFinding;
use collector::host::{Host, HostError};
use collector::text::clean;
use std::collections::BTreeSet;

const MAX_PROCESSES: usize = 200_000;
const MAX_CGROUPS: usize = 5_000;
/// Entries of one cgroup: its files and the groups in it.
const MAX_CGROUP_ENTRIES: usize = 5_000;
const MAX_MODULES: usize = 5_000;
/// Places in the evidence of a finding.
const MAX_PLACES: usize = 20;

/// None when a place cannot be read whole, so there is nothing to compare.
type Outcome = Option<Vec<SecurityFinding>>;

#[cfg(target_arch = "wasm32")]
pub fn run(check: fn(&dyn Host) -> Outcome) -> (Vec<SecurityFinding>, bool) {
    match check(&collector::wasm::WasmHost) {
        Some(findings) => (findings, true),
        None => (Vec::new(), false),
    }
}

fn finding(
    id: &str,
    title: &str,
    description: &str,
    remediation: &str,
    places: Vec<String>,
) -> Vec<SecurityFinding> {
    if places.is_empty() {
        return Vec::new();
    }
    let more = places.len().saturating_sub(MAX_PLACES);
    let shown: Vec<String> = places
        .iter()
        .take(MAX_PLACES)
        .map(|p| clean(p, 256))
        .collect();
    let mut evidence = shown.join("; ");
    if more > 0 {
        evidence.push_str(&format!("; and {more} more"));
    }
    vec![SecurityFinding {
        id: id.to_string(),
        check_id: id.to_string(),
        category: "integrity".to_string(),
        severity: "high".to_string(),
        title: title.to_string(),
        description: description.to_string(),
        evidence,
        remediation: remediation.to_string(),
        references: Vec::new(),
    }]
}

// ---- processes ----

pub fn hidden_process(host: &dyn Host) -> Outcome {
    let listed = processes(host)?;
    let unlisted: Vec<(u32, Process)> = cgroup_processes(host)?
        .difference(&listed)
        .filter_map(|pid| Some((*pid, process(host, *pid)?)))
        .collect();
    if unlisted.is_empty() {
        return Some(Vec::new());
    }
    // Most of these started after the list was read. One that ran before
    // the second list was read and still runs after it has to be in it.
    let listed = processes(host)?;
    let hidden = unlisted
        .into_iter()
        .filter(|(pid, p)| !listed.contains(pid) && process(host, *pid).as_ref() == Some(p))
        .map(|(pid, p)| format!("PID {pid} ({})", p.name))
        .collect();
    Some(finding(
        "integrity.hidden_process",
        "A running process is missing from the process list",
        "The process is in a control group and /proc answers for it by its number, but the list of /proc, which ps and top read, leaves it out. That was so in two lists in a row, so it did not just start or end. Something changes what the kernel answers. That can be software that hides from an intruder on purpose, such as a security or monitoring product, a fault of a patched kernel or a sandbox, or a program that hides from you.",
        "Run the scan again. If the process is still there, look at /proc/<pid>/exe, /proc/<pid>/cmdline and /proc/<pid>/status, and ask whoever installed security or monitoring software on this host. If nobody can explain it, do not trust what this host says about itself: take it off the network and examine its disk from another system.",
        hidden,
    ))
}

#[derive(PartialEq)]
struct Process {
    name: String,
    /// Tells it from a later process with the same number.
    started: String,
}

/// process is None for a thread, which /proc never lists, and for a process
/// that ended or that the agent may not read.
fn process(host: &dyn Host, pid: u32) -> Option<Process> {
    let status = host.read_text(&format!("/proc/{pid}/status")).ok()?;
    let field = |key: &str| {
        let mut lines = status.lines();
        lines.find_map(|l| Some(l.strip_prefix(key)?.strip_prefix(':')?.trim().to_string()))
    };
    if field("Tgid")? != pid.to_string() {
        return None;
    }
    // The name before the last ")" may have spaces and brackets in it.
    let stat = host.read_text(&format!("/proc/{pid}/stat")).ok()?;
    let started = stat.rsplit_once(')')?.1.split_whitespace().nth(19)?;
    Some(Process {
        name: field("Name")?,
        started: started.to_string(),
    })
}

fn processes(host: &dyn Host) -> Option<BTreeSet<u32>> {
    let (entries, more) = host.list("/proc", MAX_PROCESSES).ok()?;
    let pids: BTreeSet<u32> = entries.iter().filter_map(|e| e.name.parse().ok()).collect();
    (!more && !pids.is_empty()).then_some(pids)
}

/// cgroup_processes is None when there are no control groups. Those beyond
/// the limits are left out: that can miss a process, never invent one.
fn cgroup_processes(host: &dyn Host) -> Option<BTreeSet<u32>> {
    let mut pids = BTreeSet::new();
    let mut dirs = vec!["/sys/fs/cgroup".to_string()];
    let mut seen = 0;
    while let Some(dir) = dirs.pop() {
        seen += 1;
        if let Ok(text) = host.read_text(&format!("{dir}/cgroup.procs")) {
            // 0 is a process outside the agent's PID namespace.
            let listed = text.lines().filter_map(|l| l.trim().parse::<u32>().ok());
            pids.extend(listed.filter(|p| *p != 0));
        }
        let Ok((entries, _)) = host.list(&dir, MAX_CGROUP_ENTRIES) else {
            continue;
        };
        let below = entries.into_iter().filter(|e| e.stat.is_dir);
        let room = MAX_CGROUPS.saturating_sub(seen + dirs.len());
        dirs.extend(below.take(room).map(|e| format!("{dir}/{}", e.name)));
    }
    (!pids.is_empty()).then_some(pids)
}

// ---- modules ----

pub fn hidden_module(host: &dyn Host) -> Outcome {
    let listed = proc_modules(host)?;
    let (entries, more) = host.list("/sys/module", MAX_MODULES).ok()?;
    if more || entries.is_empty() {
        return None;
    }
    let sys: BTreeSet<String> = entries.into_iter().map(|e| e.name).collect();
    // What is built into the kernel is in /sys/module too, without a state.
    let is_live = |name: &str| {
        let state = host.read_text(&format!("/sys/module/{name}/initstate"));
        state.is_ok_and(|s| s.trim() == "live")
    };
    let is_gone =
        |name: &str| host.stat(&format!("/sys/module/{name}")).err() == Some(HostError::NotFound);
    let only_sys: Vec<&String> = sys.difference(&listed).filter(|m| is_live(m)).collect();
    let only_proc: Vec<&String> = listed.difference(&sys).filter(|m| is_gone(m)).collect();
    if only_sys.is_empty() && only_proc.is_empty() {
        return Some(Vec::new());
    }
    // A module may have been loaded or removed in between, so ask again.
    let listed = proc_modules(host)?;
    let mut places = Vec::new();
    for m in only_sys {
        if !listed.contains(m) && is_live(m) {
            places.push(format!("{m}: in /sys/module, not in /proc/modules"));
        }
    }
    for m in only_proc {
        if listed.contains(m) && is_gone(m) {
            places.push(format!("{m}: in /proc/modules, not in /sys/module"));
        }
    }
    Some(finding(
        "integrity.hidden_module",
        "A kernel module is missing from one of the kernel's lists",
        "The kernel lists loaded modules in /proc/modules, which lsmod reads, and in /sys/module. Normally both have the same ones; here they differ, twice in a row. A module can take itself out of a list. Security products do that to protect themselves, a faulty driver can leave it half unloaded, and so does a module that hides from you.",
        "Run the scan again. If it stays, find out where the module comes from, with `modinfo <name>` and the kernel log, and ask whoever installed drivers or security software on this host. If nobody can explain it, do not trust what this host says about itself: take it off the network and examine its disk from another system.",
        places,
    ))
}

/// proc_modules has the modules that are fully loaded. None when there are
/// none: a sandbox may cover the file with an empty one.
fn proc_modules(host: &dyn Host) -> Option<BTreeSet<String>> {
    let text = host.read_text("/proc/modules").ok()?;
    let live = |l: &str| {
        let f: Vec<&str> = l.split_whitespace().collect();
        (f.get(4) == Some(&"Live")).then(|| f[0].to_string())
    };
    let modules: BTreeSet<String> = text.lines().filter_map(live).collect();
    (!modules.is_empty()).then_some(modules)
}

// ---- mounts ----

pub fn mount_over_process(host: &dyn Host) -> Outcome {
    // Those of PID 1, the host's; only root may read them. The agent's own
    // are the same unless it runs in a mount namespace.
    let text = host
        .read_text("/proc/1/mountinfo")
        .or_else(|_| host.read_text("/proc/self/mountinfo"))
        .ok()?;
    let places = text
        .lines()
        .filter_map(|l| {
            // id parent major:minor root mountpoint options ... - type source
            let mut fields = l.split(' ').skip(3);
            let (root, point) = (fields.next()?, fields.next()?);
            let pid = point.strip_prefix("/proc/")?.split('/').next()?;
            pid.parse::<u32>().ok()?;
            let kind = l.split_once(" - ")?.1.split(' ').next()?;
            Some(format!("{point}: covered by {root} ({kind})"))
        })
        .collect();
    Some(finding(
        "integrity.mount_over_process",
        "A mount covers a process",
        "Something is mounted over the directory of a process in /proc. ps, top and other programs then show what is mounted there and not the process. This takes root and is a simple way to hide a process. No distribution does it; a sandbox or a test tool might.",
        "See what is mounted with `findmnt`. Unmount it with `umount /proc/<pid>` and look at the process that appears: /proc/<pid>/exe, /proc/<pid>/cmdline, and who started it. Unless someone can explain it, treat it as an attempt to hide that process.",
        places,
    ))
}

#[cfg(test)]
#[path = "integrity_test.rs"]
mod tests;
