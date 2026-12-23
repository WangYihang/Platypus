//! Block devices with their partitions.

use crate::item::{Disk, Health, Item, Partition};
use crate::reader::Reader;
use collector::text::clean;

const CLASS: &str = "/sys/class/block";
/// The kernel counts in these, whatever the disk does.
const SECTOR: u64 = 512;

/// list returns every block device with the one it is a partition of: the
/// links lead to .../block/sda and .../block/sda/sda1.
pub fn list(r: &mut Reader, max: usize) -> Vec<(String, String)> {
    let names = r.names(CLASS, max);
    let parent = |name: &String| {
        let target = r.page.readlink(&format!("{CLASS}/{name}"));
        let target = target.unwrap_or_default();
        let parent = target.rsplit('/').nth(1).unwrap_or_default();
        if parent == "block" {
            String::new()
        } else {
            parent.to_string()
        }
    };
    let parents: Vec<String> = names.iter().map(parent).collect();
    let mut all: Vec<_> = names.into_iter().zip(parents).collect();
    // What is a partition of nothing listed is a disk: an NVMe disk of
    // several controllers has its own place.
    let known: Vec<String> = all.iter().map(|(n, _)| n.clone()).collect();
    for (_, of) in &mut all {
        if known.binary_search(of).is_err() {
            of.clear();
        }
    }
    all
}

pub fn disk(r: &mut Reader, name: &str, all: &[(String, String)]) {
    let dir = r.real(&format!("{CLASS}/{name}"));
    let size_bytes = size(r, &dir);
    let kind = kind(name);
    // Loop devices are made in advance; one without a file has no size.
    if size_bytes == 0 && (kind == "loop" || kind == "virtual") {
        return;
    }
    let mut disk = Disk {
        name: name.to_string(),
        kind,
        size_bytes,
        removable: r.text(&format!("{dir}/removable")) == "1",
        read_only: r.text(&format!("{dir}/ro")) == "1",
        ..Default::default()
    };
    match kind {
        "disk" => hardware(r, &dir, &mut disk),
        "raid" => {
            disk.raid_level = r.text(&format!("{dir}/md/level"));
            disk.raid_missing = r.number(&format!("{dir}/md/degraded"));
        }
        "mapper" => disk.mapped_name = r.text(&format!("{dir}/dm/name")),
        _ => {}
    }
    for (partition, _) in all.iter().filter(|(_, of)| of == name) {
        disk.partitions.push(Partition {
            name: partition.clone(),
            size_bytes: size(r, &format!("{dir}/{partition}")),
        });
    }
    r.items.push(Item::Disk(Box::new(disk)));
}

fn size(r: &mut Reader, dir: &str) -> u64 {
    let sectors: u64 = r.number(&format!("{dir}/size"));
    sectors.saturating_mul(SECTOR)
}

pub fn kind(name: &str) -> &'static str {
    let is = |prefix: &str| {
        let rest = name.strip_prefix(prefix);
        rest.is_some_and(|r| r.starts_with(|c: char| c.is_ascii_digit()))
    };
    match () {
        _ if is("loop") => "loop",
        _ if is("md") || name.starts_with("md_") => "raid",
        _ if is("dm-") => "mapper",
        _ if is("zram") || is("ram") || is("nbd") => "virtual",
        _ => "disk",
    }
}

fn hardware(r: &mut Reader, dir: &str, disk: &mut Disk) {
    disk.rotational = r.text(&format!("{dir}/queue/rotational")) == "1";
    let device = r.real(&format!("{dir}/device"));
    disk.model = r.text(&format!("{device}/model"));
    disk.vendor = r.text(&format!("{device}/vendor"));
    // "ATA" is no vendor, and virtio has the number of one.
    if disk.vendor == "ATA" || disk.vendor.starts_with("0x") {
        disk.vendor.clear();
    }
    disk.state = r.text(&format!("{device}/state"));
    // NVMe, then virtio, then SCSI, SAS and SATA.
    disk.serial = r.text(&format!("{device}/serial"));
    if disk.serial.is_empty() {
        disk.serial = r.text(&format!("{dir}/serial"));
    }
    if disk.serial.is_empty() {
        disk.serial = vpd_serial(&r.bytes(&format!("{device}/vpd_pg80"), 256));
    }
    disk.health = Some(nvme_temperature(r, &device));
}

/// nvme_temperature reads what the kernel measures of an NVMe controller.
fn nvme_temperature(r: &mut Reader, device: &str) -> Health {
    let mut health = Health::default();
    if !device.contains("/nvme/") {
        return health;
    }
    let names = r.names(device, 1000);
    if let Some(hwmon) = names.iter().find(|n| n.starts_with("hwmon")) {
        let mut degrees = |file: &str| {
            let text = r.text(&format!("{device}/{hwmon}/{file}"));
            let millis: i64 = text.parse().ok()?;
            // A sensor or limit that is not there can be a number like -273.
            let degrees = (millis + 500).div_euclid(1000);
            (1..=200).contains(&degrees).then_some(degrees)
        };
        health.temperature_c = degrees("temp1_input");
        health.temperature_limit_c = degrees("temp1_max");
    }
    health
}

/// vpd_serial reads the serial number page of SCSI: four bytes of header, the
/// last two of them the length.
fn vpd_serial(page: &[u8]) -> String {
    let Some((head, rest)) = page.split_at_checked(4) else {
        return String::new();
    };
    let len = usize::from(head[2]) << 8 | usize::from(head[3]);
    let serial = String::from_utf8_lossy(&rest[..len.min(rest.len())]).into_owned();
    clean(
        serial.trim_matches(|c: char| c == '\0' || c.is_whitespace()),
        256,
    )
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn serial_page() {
        assert_eq!(vpd_serial(b"\0\x80\0\x08  WD-123garbage"), "WD-123");
        assert_eq!(vpd_serial(b"\0\x80\0\xffAB"), "AB");
        assert_eq!(vpd_serial(b"\0\x80"), "");
    }

    #[test]
    fn kinds() {
        let of = [
            "sda", "nvme0n1", "md127", "dm-3", "loop7", "zram0", "mmcblk0",
        ]
        .map(kind);
        assert_eq!(
            of,
            ["disk", "disk", "raid", "mapper", "loop", "virtual", "disk"]
        );
    }
}
