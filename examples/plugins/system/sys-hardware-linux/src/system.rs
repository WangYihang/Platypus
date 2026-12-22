//! System, CPU and memory.

use crate::item::{Cpu, Dimm, Item, Memory, Node, System, Vulnerability};
use crate::kernel::boot;
use crate::reader::Reader;
use collector::text::clean;
use std::collections::BTreeSet;

pub const PARTS: [(&str, fn(&mut Reader)); 6] = [
    ("boot", boot),
    ("cpu", cpu),
    ("dimms", dimms),
    ("memory", memory),
    ("nodes", nodes),
    ("system", system),
];

const NODES: &str = "/sys/devices/system/node";
const VULNERABILITIES: &str = "/sys/devices/system/cpu/vulnerabilities";
const EDAC: &str = "/sys/devices/system/edac/mc";
const SMBIOS: &str = "/sys/firmware/dmi/entries";

fn system(r: &mut Reader) {
    let mut dmi = |file: &str| {
        let value = r.text(&format!("/sys/devices/virtual/dmi/id/{file}"));
        if is_filler(&value) {
            String::new()
        } else {
            value
        }
    };
    let mut system = System {
        vendor: dmi("sys_vendor"),
        product: dmi("product_name"),
        version: dmi("product_version"),
        serial: dmi("product_serial"),
        uuid: dmi("product_uuid"),
        board_vendor: dmi("board_vendor"),
        board: dmi("board_name"),
        board_version: dmi("board_version"),
        board_serial: dmi("board_serial"),
        chassis_type: dmi("chassis_type").parse().unwrap_or_default(),
        chassis_serial: dmi("chassis_serial"),
        bios_vendor: dmi("bios_vendor"),
        bios_version: dmi("bios_version"),
        bios_date: dmi("bios_date"),
    };
    // Boards with a device tree have no SMBIOS.
    if system.product.is_empty() {
        system.product = r.text("/sys/firmware/devicetree/base/model");
        system.serial = r.text("/sys/firmware/devicetree/base/serial-number");
    }
    r.items.push(Item::System(Box::new(system)));
}

/// is_filler says whether a vendor left the field as it was.
fn is_filler(value: &str) -> bool {
    let v = value.to_lowercase();
    v.contains("o.e.m.")
        || v.starts_with("default string")
        || [
            "none",
            "not specified",
            "not applicable",
            "unknown",
            "system serial number",
            "system product name",
            "system version",
            "0123456789",
            "n/a",
        ]
        .contains(&v.as_str())
}

/// field splits "model name	: Intel" of /proc/cpuinfo and "MemTotal: 1 kB".
fn field(line: &str) -> Option<(&str, &str)> {
    let (name, value) = line.split_once(':')?;
    Some((name.trim(), value.trim()))
}

fn cpu(r: &mut Reader) {
    let info = r.raw("/proc/cpuinfo");
    let mut cpu = Cpu::default();
    let (mut sockets, mut cores) = (BTreeSet::new(), BTreeSet::new());
    let mut socket = "";
    let (mut implementer, mut part) = ("", "");
    for (name, value) in info.lines().filter_map(field) {
        let once = |to: &mut String| {
            if to.is_empty() {
                *to = clean(value, 256);
            }
        };
        match name {
            "processor" if value.parse::<u32>().is_ok() => cpu.threads += 1,
            // s390x: "processor 0: version = FF, ...".
            _ if is_numbered(name, "processor ") => cpu.threads += 1,
            "model name" | "cpu model" => once(&mut cpu.model),
            "vendor_id" => once(&mut cpu.vendor),
            "microcode" => once(&mut cpu.microcode),
            "physical id" => {
                socket = value;
                sockets.insert(value);
            }
            "core id" => {
                cores.insert((socket, value));
            }
            "CPU implementer" => implementer = value,
            "CPU part" => part = value,
            _ => {}
        }
    }
    // ARM names no model, only these numbers.
    if cpu.model.is_empty() && !implementer.is_empty() {
        cpu.model = clean(&format!("ARM implementer {implementer} part {part}"), 256);
    }
    (cpu.sockets, cpu.cores) = (sockets.len(), cores.len());
    for name in r.names(VULNERABILITIES, 100) {
        let state = r.text(&format!("{VULNERABILITIES}/{name}"));
        cpu.vulnerabilities.push(Vulnerability { name, state });
    }
    r.items.push(Item::Cpu(Box::new(cpu)));
}

fn memory(r: &mut Reader) {
    let info = r.raw("/proc/meminfo");
    let mut memory = Memory {
        total_bytes: kilobytes(&info, "MemTotal"),
        swap_bytes: kilobytes(&info, "SwapTotal"),
        ..Default::default()
    };
    let controllers = r.names(EDAC, 64);
    for mc in controllers.iter().filter(|n| is_numbered(n, "mc")) {
        memory.errors_counted = true;
        memory.corrected_errors += r.number::<u64>(&format!("{EDAC}/{mc}/ce_count"));
        memory.uncorrected_errors += r.number::<u64>(&format!("{EDAC}/{mc}/ue_count"));
    }
    r.items.push(Item::Memory(memory));
}

/// kilobytes finds "MemTotal: 5 kB" or "Node 0 MemTotal: 5 kB", in bytes.
fn kilobytes(info: &str, name: &str) -> u64 {
    let mut fields = info.lines().filter_map(field);
    let found = fields.find(|(n, _)| n.rsplit(' ').next() == Some(name));
    let number = found.and_then(|(_, v)| v.split(' ').next()?.parse::<u64>().ok());
    number.unwrap_or_default().saturating_mul(1024)
}

fn is_numbered(name: &str, prefix: &str) -> bool {
    let rest = name.strip_prefix(prefix);
    rest.is_some_and(|n| n.parse::<u32>().is_ok())
}

fn nodes(r: &mut Reader) {
    let mut ids: Vec<u32> = r
        .names(NODES, 1100)
        .iter()
        .filter_map(|n| n.strip_prefix("node")?.parse().ok())
        .collect();
    ids.sort_unstable();
    // A single node says nothing that cpu and memory do not.
    if ids.len() < 2 {
        return;
    }
    for id in ids {
        let info = r.raw(&format!("{NODES}/node{id}/meminfo"));
        let node = Node {
            id,
            cpus: r.text(&format!("{NODES}/node{id}/cpulist")),
            total_bytes: kilobytes(&info, "MemTotal"),
        };
        r.items.push(Item::Node(node));
    }
}

fn dimms(r: &mut Reader) {
    let mut names = r.names(SMBIOS, 2000);
    names.retain(|n| n.starts_with("17-"));
    for name in names.iter().take(256) {
        let raw = r.bytes(&format!("{SMBIOS}/{name}/raw"), 4096);
        if let Some(dimm) = dimm(&raw) {
            r.items.push(Item::Dimm(dimm));
        }
    }
}

const MEMORY_TYPES: &[(u8, &str)] = &[
    (0x12, "DDR"),
    (0x13, "DDR2"),
    (0x14, "DDR2 FB-DIMM"),
    (0x18, "DDR3"),
    (0x1a, "DDR4"),
    (0x1b, "LPDDR"),
    (0x1c, "LPDDR2"),
    (0x1d, "LPDDR3"),
    (0x1e, "LPDDR4"),
    (0x20, "HBM"),
    (0x21, "HBM2"),
    (0x22, "DDR5"),
    (0x23, "LPDDR5"),
    (0x24, "HBM3"),
];

/// dimm reads a "Memory Device" of SMBIOS: fixed fields, then the texts they
/// name by number.
fn dimm(raw: &[u8]) -> Option<Dimm> {
    let len = usize::from(*raw.get(1)?);
    let fields = raw.get(..len).filter(|f| f[0] == 17 && len >= 0x15)?;
    let byte = |at: usize| fields.get(at).copied().unwrap_or_default();
    let word = |at: usize| u32::from(byte(at)) | u32::from(byte(at + 1)) << 8;
    let texts: Vec<&[u8]> = raw[len..].split(|b| *b == 0).collect();
    let text = |at: usize| {
        let number = usize::from(byte(at)).checked_sub(1);
        let found = number
            .and_then(|n| texts.get(n))
            .copied()
            .unwrap_or_default();
        let value = clean(String::from_utf8_lossy(found).trim(), 128);
        if is_filler(&value) {
            String::new()
        } else {
            value
        }
    };
    // Bit 15 of the size says kilobytes; 0x7fff that it is in another field.
    let size_bytes = match word(0x0c) {
        0xffff => 0,
        0x7fff => u64::from(word(0x1c) | (word(0x1e) & 0x7fff) << 16) << 20,
        kb if kb & 0x8000 != 0 => u64::from(kb & 0x7fff) << 10,
        mb => u64::from(mb) << 20,
    };
    let kind = MEMORY_TYPES.iter().find(|(n, _)| *n == byte(0x12));
    Some(Dimm {
        locator: text(0x10),
        bank: text(0x11),
        size_bytes,
        kind: kind.map_or("", |(_, name)| name).to_string(),
        speed_mts: match (word(0x20), word(0x15)) {
            (0 | 0xffff, 0xffff) => 0,
            (0 | 0xffff, rated) => rated,
            (configured, _) => configured,
        },
        manufacturer: text(0x17),
        serial: text(0x18),
        part_number: text(0x1a),
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    /// A DDR4 module of 32 GiB, as SMBIOS 3 has it.
    pub fn raw_dimm(size: u16, extended: u32) -> Vec<u8> {
        let mut raw = vec![0; 0x28];
        (raw[0], raw[1]) = (17, 0x28);
        raw[0x0c..0x0e].copy_from_slice(&size.to_le_bytes());
        raw[0x1c..0x20].copy_from_slice(&extended.to_le_bytes());
        (raw[0x10], raw[0x11], raw[0x12]) = (1, 2, 0x1a);
        raw[0x15..0x17].copy_from_slice(&3200u16.to_le_bytes());
        raw[0x20..0x22].copy_from_slice(&2933u16.to_le_bytes());
        (raw[0x17], raw[0x18], raw[0x1a]) = (3, 4, 5);
        raw.extend(b"DIMM_A1\0BANK 0\0Samsung\0S3R1AL\0M393A4K40\0\0");
        raw
    }

    #[test]
    fn memory_modules() {
        let d = dimm(&raw_dimm(0x7fff, 32 << 10)).unwrap();
        assert_eq!(
            (d.size_bytes, d.kind.as_str(), d.speed_mts),
            (32 << 30, "DDR4", 2933)
        );
        assert_eq!(
            [d.locator, d.bank, d.manufacturer, d.serial, d.part_number],
            ["DIMM_A1", "BANK 0", "Samsung", "S3R1AL", "M393A4K40"]
        );
        assert_eq!(dimm(&raw_dimm(16 << 10, 0)).unwrap().size_bytes, 16 << 30);
        assert_eq!(
            dimm(&raw_dimm(0x8000 | 512, 0)).unwrap().size_bytes,
            512 << 10
        );
        assert_eq!(dimm(&raw_dimm(0, 0)).unwrap().size_bytes, 0);
        // Cut short, or something else.
        assert_eq!(dimm(&raw_dimm(1, 0)[..0x20]), None);
        assert_eq!(dimm(&[17, 200]), None);
        assert_eq!(dimm(&[]), None);
    }

    #[test]
    fn fillers() {
        assert!(
            is_filler("To Be Filled By O.E.M.") && is_filler("Default string") && is_filler("None")
        );
        assert!(!is_filler("PowerEdge R740"));
    }
}
