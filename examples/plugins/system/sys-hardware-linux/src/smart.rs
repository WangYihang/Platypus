//! What a disk says about itself (SMART), asked with smartctl.

use crate::item::{Attribute, Health, Item};
use collector::host::{ExecOutput, HostError};
use collector::page::Page;
use collector::text::clean;
use serde_json::Value;

/// The manifest allows the program with any arguments, and some switch SMART
/// off or start a test. The plugin has only these, and the device after them.
/// `-n standby` leaves a sleeping disk asleep.
const ARGS: [&str; 6] = ["--json=c", "-H", "-A", "-i", "-n", "standby"];
const PATHS: [&str; 2] = ["/usr/sbin/smartctl", "/usr/bin/smartctl"];
pub const ENV: [(&str, &str); 2] = [("LC_ALL", "C"), ("PATH", "/usr/sbin:/usr/bin:/sbin:/bin")];
/// A page asks three disks: that ends in max_invocation_ms, whatever they do.
pub const TIMEOUT_MS: u32 = 8_000;
const COST: usize = 6 << 20;
pub const MAX_OUTPUT: usize = 1 << 20;
const MAX_ATTRIBUTES: usize = 64;

pub trait Commands {
    fn exec(&self, command: &str, args: &[String]) -> Result<ExecOutput, HostError>;
}

/// ask adds what the disk with this name in /sys/class/block says to health,
/// or why it says nothing.
pub fn ask(page: &Page<Item>, commands: &dyn Commands, name: &str, health: &mut Health) {
    if !valid(name) {
        health.missing = "unsupported";
        return;
    }
    let mut args: Vec<String> = ARGS.map(String::from).to_vec();
    args.push(format!("/dev/{name}"));
    for path in PATHS {
        let answer = commands.exec(path, &args);
        if matches!(answer, Err(HostError::NotFound)) {
            continue;
        }
        page.charge(COST);
        match answer {
            Err(HostError::PermissionDenied) => {
                health.missing = "needs_root";
                return;
            }
            Err(e) => return no_answer(health, &e.message()),
            Ok(out) => return read(&out, health),
        }
    }
    health.missing = "not_installed";
}

/// valid is a name that is one file in /dev.
fn valid(name: &str) -> bool {
    let plain = |c: char| c.is_ascii_alphanumeric() || c == '-' || c == '_';
    !name.is_empty() && name.len() <= 64 && name.chars().all(plain)
}

fn no_answer(health: &mut Health, why: &str) {
    health.missing = "no_answer";
    health.detail = clean(why, 200);
}

/// read takes the output of smartctl. The bits of its exit status say what is
/// wrong with the disk too, so they are no errors here.
fn read(out: &ExecOutput, health: &mut Health) {
    let Ok(answer) = serde_json::from_str::<Value>(&out.stdout) else {
        // Before 7.0 there is no JSON, and it prints that and its help.
        if out.stdout.contains("UNRECOGNIZED OPTION") || out.stderr.contains("UNRECOGNIZED OPTION")
        {
            health.missing = "too_old";
        } else {
            let why = format!("smartctl ended with {} and no values", out.exit_code);
            no_answer(health, &why);
        }
        return;
    };
    values(&answer, health);
    // Not a value of its own: without the disk's judgement nothing is known.
    if health.passed.is_none() {
        why_not(&answer, health);
    }
}

fn why_not(answer: &Value, health: &mut Health) {
    let messages = answer["smartctl"]["messages"].as_array();
    let messages = messages.into_iter().flatten();
    let texts: Vec<&str> = messages.filter_map(|m| m["string"].as_str()).collect();
    let said = |parts: &[&str]| texts.iter().any(|t| parts.iter().any(|p| t.contains(p)));
    let support = &answer["smart_support"];
    health.missing = match () {
        _ if said(&["STANDBY", "SLEEP"]) => "standby",
        _ if said(&["Permission denied", "Operation not permitted"]) => "needs_root",
        _ if said(&["RAID controller", "MegaRaid controller", "try adding '-d "]) => {
            "raid_controller"
        }
        _ if support["enabled"] == false && support["available"] == true => "disabled",
        _ if support["available"] == false
            || said(&["Unable to detect device type", "Unknown USB bridge"]) =>
        {
            "unsupported"
        }
        _ => {
            let why = texts.first().copied();
            return no_answer(health, why.unwrap_or("the disk did not say how it is"));
        }
    };
}

fn values(answer: &Value, health: &mut Health) {
    health.passed = answer["smart_status"]["passed"].as_bool();
    health.power_on_hours = answer["power_on_time"]["hours"].as_u64();
    let temperature = &answer["temperature"];
    if health.temperature_c.is_none() {
        health.temperature_c = temperature["current"].as_i64();
    }
    if health.temperature_limit_c.is_none() {
        let limit = temperature["op_limit_max"].as_i64();
        health.temperature_limit_c = limit.or(temperature["drive_trip"].as_i64());
    }
    // Since 7.5, for SATA and SAS too.
    health.wear_percent = answer["endurance_used"]["current_percent"].as_u64();
    let log = &answer["nvme_smart_health_information_log"];
    if log.is_object() {
        nvme(log, health);
    }
    let table = answer["ata_smart_attributes"]["table"].as_array();
    for a in table.into_iter().flatten().take(MAX_ATTRIBUTES) {
        ata(a, health);
    }
    if let Some(n) = answer["scsi_grown_defect_list"].as_u64() {
        shown(health, 0, "Grown defects", n.to_string());
    }
}

fn nvme(log: &Value, health: &mut Health) {
    let number = |key: &str| log[key].as_u64();
    health.critical_warning = number("critical_warning").unwrap_or_default();
    health.media_errors = number("media_errors");
    health.wear_percent = number("percentage_used");
    health.spare_percent = number("available_spare");
    health.spare_limit_percent = number("available_spare_threshold");
    for (key, name) in [
        ("unsafe_shutdowns", "Unsafe shutdowns"),
        ("num_err_log_entries", "Entries in the error log"),
        ("warning_temp_time", "Minutes too warm"),
        ("critical_comp_time", "Minutes far too hot"),
    ] {
        if let Some(n) = number(key) {
            shown(health, 0, name, n.to_string());
        }
    }
}

/// ata reads an attribute. Only those that mean the same with every maker
/// have a field; the others are shown as they are.
fn ata(attribute: &Value, health: &mut Health) {
    let id = attribute["id"].as_u64().unwrap_or_default();
    let raw = attribute["raw"]["string"].as_str().unwrap_or_default();
    // Some have more after it: "31 (Min/Max 31/31)".
    let count = raw.split_whitespace().next().and_then(|n| n.parse().ok());
    match id {
        5 => health.reallocated_sectors = count,
        197 => health.pending_sectors = count,
        198 => health.uncorrectable_sectors = count,
        199 => health.cable_errors = count,
        190 | 194 if attribute["when_failed"] == "now" => health.too_hot = true,
        _ => {}
    }
    let name = attribute["name"].as_str().unwrap_or_default();
    shown(health, id, &name.replace('_', " "), clean(raw, 64));
}

fn shown(health: &mut Health, id: u64, name: &str, value: String) {
    health.attributes.push(Attribute {
        id,
        name: clean(name, 64),
        value,
    });
}

#[cfg(test)]
#[path = "smart_test.rs"]
mod tests;
