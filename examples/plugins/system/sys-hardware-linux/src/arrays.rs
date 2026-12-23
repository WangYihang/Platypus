//! Arrays of disks: md, Btrfs with several devices, and ZFS pools.

use crate::item::{Array, Item, Member};
use crate::reader::Reader;

const BLOCK: &str = "/sys/devices/virtual/block";
const BTRFS: &str = "/sys/fs/btrfs";
const ZFS: &str = "/proc/spl/kstat/zfs";
const MAX: usize = 1000;

/// list names every array: its kind, a slash, and the name it has there.
pub fn list(r: &mut Reader, blocks: &[(String, String)]) -> Vec<String> {
    let md = blocks.iter().map(|(name, _)| name);
    let mut all: Vec<String> = md
        .filter(|name| crate::disks::kind(name) == "raid")
        .map(|name| format!("md/{name}"))
        .collect();
    // Beside the file systems is one directory with what Btrfs can do.
    let btrfs = r.names(BTRFS, MAX).into_iter().filter(|n| n != "features");
    all.extend(btrfs.map(|n| format!("btrfs/{n}")));
    all.extend(r.names(ZFS, MAX).into_iter().map(|n| format!("zfs/{n}")));
    all
}

pub fn array(r: &mut Reader, id: &str) {
    let found = match id.split_once('/') {
        Some(("md", name)) => md(r, name),
        Some(("btrfs", uuid)) => btrfs(r, uuid),
        Some(("zfs", pool)) => zfs(r, pool),
        _ => None,
    };
    r.items.extend(found.map(|a| Item::Array(Box::new(a))));
}

fn md(r: &mut Reader, name: &str) -> Option<Array> {
    let dir = format!("{BLOCK}/{name}/md");
    let state = r.text(&format!("{dir}/array_state"));
    if state.is_empty() || state == "clear" {
        return None;
    }
    let members = r.names(&dir, MAX);
    let members = members.iter().filter_map(|n| n.strip_prefix("dev-"));
    let members = members
        .map(|n| Member {
            name: n.to_string(),
            state: r.text(&format!("{dir}/dev-{n}/state")),
            ..Default::default()
        })
        .collect();
    let mut array = Array {
        name: name.to_string(),
        kind: "md",
        level: r.text(&format!("{dir}/level")),
        state,
        devices: r.number(&format!("{dir}/raid_disks")),
        missing: r.number(&format!("{dir}/degraded")),
        members,
        mismatches: r.number(&format!("{dir}/mismatch_cnt")),
        ..Default::default()
    };
    // Levels without a spare copy have no such file.
    let action = r.text(&format!("{dir}/sync_action"));
    if !matches!(action.as_str(), "idle" | "frozen" | "") {
        array.action = action;
        array.progress_percent = percent(&r.text(&format!("{dir}/sync_completed")));
    }
    Some(array)
}

/// percent reads "8192 / 612352"; before the work starts it says "none".
fn percent(completed: &str) -> Option<u64> {
    let (done, all) = completed.split_once(" / ")?;
    let (done, all): (u64, u64) = (done.parse().ok()?, all.parse().ok()?);
    done.saturating_mul(100)
        .checked_div(all)
        .map(|p| p.min(100))
}

fn btrfs(r: &mut Reader, uuid: &str) -> Option<Array> {
    let dir = format!("{BTRFS}/{uuid}");
    let ids = r.names(&format!("{dir}/devinfo"), MAX);
    let mut array = Array {
        name: r.text(&format!("{dir}/label")),
        kind: "btrfs",
        uuid: uuid.to_string(),
        devices: ids.len() as u64,
        ..Default::default()
    };
    if array.name.is_empty() {
        array.name = uuid.to_string();
    }
    for id in ids {
        let device = format!("{dir}/devinfo/{id}");
        // Linux before 5.6 does not say.
        let state = match r.text(&format!("{device}/missing")).as_str() {
            "0" => "present",
            "1" => "missing",
            _ => "",
        };
        array.missing += u64::from(state == "missing");
        array.members.push(Member {
            name: format!("device {id}"),
            state: state.to_string(),
            errors: errors(&r.raw(&format!("{device}/error_stats"))),
        });
    }
    // One device is a file system like any other.
    (array.devices > 1 || array.missing > 0).then_some(array)
}

/// errors adds up the lines, such as "write_errs 3".
fn errors(stats: &str) -> u64 {
    let numbers = stats.lines().filter_map(|l| l.split_once(' '));
    numbers
        .filter_map(|(_, n)| n.trim().parse::<u64>().ok())
        .sum()
}

fn zfs(r: &mut Reader, pool: &str) -> Option<Array> {
    // A pool is a directory; files with numbers are beside them.
    let state = r.text(&format!("{ZFS}/{pool}/state"));
    (!state.is_empty()).then(|| Array {
        name: pool.to_string(),
        kind: "zfs",
        state,
        ..Default::default()
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn progress() {
        assert_eq!(percent("8192 / 612352"), Some(1));
        assert_eq!(percent("0 / 612352"), Some(0));
        assert_eq!(percent("none"), None);
        assert_eq!(percent("0 / 0"), None);
    }

    #[test]
    fn error_counts() {
        assert_eq!(errors("write_errs 2\nread_errs 40\nflush_errs 0\n"), 42);
        assert_eq!(errors(""), 0);
    }
}
