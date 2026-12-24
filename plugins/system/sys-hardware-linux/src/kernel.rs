//! The running kernel: its boot, its modules and what went wrong.

use crate::item::{Boot, CrashDump, Item, Module, Parameter};
use crate::reader::Reader;
use collector::host::HostError;
use collector::text::clean;
use std::collections::BTreeMap;

const MAX_MODULES: usize = 1000;
const MAX_PARAMETERS: usize = 64;
const MAX_KERNELS: usize = 50;
const MAX_DUMPS: usize = 50;
const MAX_COMMAND_LINE: usize = 4096;

pub fn boot(r: &mut Reader) {
    let command_line = r.raw("/proc/cmdline");
    let boot = Boot {
        boot_id: r.text("/proc/sys/kernel/random/boot_id"),
        booted_at_unix: field(&r.raw("/proc/stat"), "btime"),
        kernel: r.text("/proc/sys/kernel/osrelease"),
        command_line: clean(command_line.trim(), MAX_COMMAND_LINE),
        taint: r.number("/proc/sys/kernel/tainted"),
        oom_kills: field(&r.raw("/proc/vmstat"), "oom_kill"),
        installed_kernels: r.names("/lib/modules", MAX_KERNELS),
        reboot_required_unix: r
            .page
            .stat("/run/reboot-required")
            .map_or(0, |s| s.mtime_unix),
        crash_dumps: crash_dumps(r),
    };
    r.items.push(Item::Boot(Box::new(boot)));
}

/// field is a number after its name, as in /proc/stat and /proc/vmstat.
fn field<T: std::str::FromStr + Default>(text: &str, name: &str) -> T {
    let mut lines = text.lines().filter_map(|l| l.split_once(' '));
    let value = lines.find(|(n, _)| *n == name).map(|(_, v)| v.trim());
    value.and_then(|v| v.parse().ok()).unwrap_or_default()
}

/// crash_dumps lists what kdump and the firmware kept. The dumps hold memory
/// and are not read.
fn crash_dumps(r: &mut Reader) -> Vec<CrashDump> {
    let mut dumps = Vec::new();
    // Files in /var/crash are the state of kdump, or reports on programs.
    for (dir, only_dirs) in [("/var/crash", true), ("/sys/fs/pstore", false)] {
        let listed = r.page.list(dir, MAX_DUMPS).unwrap_or_default();
        let found = listed.0.into_iter().filter(|e| e.stat.is_dir || !only_dirs);
        dumps.extend(found.map(|e| CrashDump {
            path: clean(&format!("{dir}/{}", e.name), 512),
            mtime_unix: e.stat.mtime_unix,
        }));
    }
    dumps
}

/// The lines of /proc/modules by module.
pub struct Modules(BTreeMap<String, Module>);

impl Modules {
    pub fn read(r: &mut Reader) -> Self {
        let text = r.raw("/proc/modules");
        let mut modules: BTreeMap<_, _> = text.lines().filter_map(parse).collect();
        if modules.len() > MAX_MODULES {
            let msg = format!("only the first {MAX_MODULES} modules were read");
            r.warn("too_many_modules", "/proc/modules", &msg);
            modules = modules.into_iter().take(MAX_MODULES).collect();
        }
        Modules(modules)
    }

    pub fn names(&self) -> Vec<String> {
        self.0.keys().cloned().collect()
    }

    pub fn module(&self, r: &mut Reader, name: &str) {
        let Some(mut module) = self.0.get(name).cloned() else {
            return;
        };
        let dir = format!("/sys/module/{name}/parameters");
        let (entries, more) = match r.page.list(&dir, MAX_PARAMETERS) {
            Ok(listed) => listed,
            Err(HostError::NotFound) => Default::default(),
            Err(e) => {
                r.warn(e.code(), &dir, &e.message());
                Default::default()
            }
        };
        module.truncated = more;
        for entry in entries {
            // Some can only be written, and some only root may read.
            let withheld = like_a_credential(&entry.name);
            let readable = entry.stat.mode & 0o444 != 0;
            let value = match readable && !withheld {
                true => r.text(&format!("{dir}/{}", entry.name)),
                false => String::new(),
            };
            module.parameters.push(Parameter {
                name: clean(&entry.name, 128),
                value,
                withheld,
            });
        }
        r.items.push(Item::Module(module));
    }
}

/// parse reads "nf_nat 57344 2 xt_nat,nft_chain_nat, Live 0x0 (OE)".
fn parse(line: &str) -> Option<(String, Module)> {
    let mut fields = line.split(' ');
    let name = fields.next()?;
    let size_bytes = fields.next()?.parse().ok()?;
    let used_by = fields
        .nth(1)?
        .split(',')
        .filter(|u| !u.is_empty() && *u != "-");
    let taints = fields.nth(2).unwrap_or_default();
    // It becomes part of a path.
    let plain = |c: char| c.is_ascii_alphanumeric() || c == '_' || c == '-';
    let module = Module {
        name: name.to_string(),
        size_bytes,
        used_by: used_by.map(|u| clean(u, 128)).take(100).collect(),
        taints: clean(taints.trim_matches(|c| "()+-".contains(c)), 16),
        ..Default::default()
    };
    name.chars().all(plain).then(|| (name.to_string(), module))
}

fn like_a_credential(name: &str) -> bool {
    let name = name.to_lowercase();
    ["key", "pass", "secret", "token", "psk"]
        .iter()
        .any(|w| name.contains(w))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn module_lines() {
        let (name, m) =
            parse("nf_nat 57344 2 xt_nat,nft_chain_nat, Live 0x0000000000000000 (OE)").unwrap();
        assert_eq!(
            (name.as_str(), m.size_bytes, m.taints.as_str()),
            ("nf_nat", 57344, "OE")
        );
        assert_eq!(m.used_by, ["xt_nat", "nft_chain_nat"]);
        let (_, m) = parse("ext4 1000 1 - Live 0x0").unwrap();
        assert_eq!((m.used_by.len(), m.taints.as_str()), (0, ""));
        assert!(parse("../../etc 1 1 - Live 0x0").is_none());
        assert!(parse("").is_none());
    }
}
