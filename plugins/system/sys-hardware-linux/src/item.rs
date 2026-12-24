//! What a page holds. Values the host does not tell are left out.

use collector::text::Warning;
use serde::Serialize;

#[derive(Serialize, Debug, Clone, PartialEq)]
#[serde(tag = "item", rename_all = "snake_case")]
pub enum Item {
    System(Box<System>),
    Cpu(Box<Cpu>),
    Memory(Memory),
    Node(Node),
    Dimm(Dimm),
    Pci(Pci),
    Usb(Usb),
    Array(Box<Array>),
    Disk(Box<Disk>),
    Module(Module),
    Boot(Box<Boot>),
    Warning(Warning),
}

macro_rules! item {
    ($(#[$doc:meta])* $name:ident { $($(#[$fdoc:meta])* $field:ident: $ty:ty,)* }) => {
        $(#[$doc])*
        #[derive(Serialize, Debug, Clone, Default, PartialEq)]
        pub struct $name {
            $($(#[$fdoc])* #[serde(skip_serializing_if = "is_default")] pub $field: $ty,)*
        }
    };
}

fn is_default<T: Default + PartialEq>(v: &T) -> bool {
    *v == T::default()
}

item!(System {
    vendor: String,
    product: String,
    version: String,
    serial: String,
    uuid: String,
    board_vendor: String,
    board: String,
    board_version: String,
    board_serial: String,
    /// The number of the SMBIOS specification.
    chassis_type: u32,
    chassis_serial: String,
    bios_vendor: String,
    bios_version: String,
    bios_date: String,
});

item!(Cpu {
    model: String,
    vendor: String,
    sockets: usize,
    cores: usize,
    threads: usize,
    microcode: String,
    vulnerabilities: Vec<Vulnerability>,
});

item!(Vulnerability {
    name: String,
    /// What the kernel says, such as "Mitigation: PTI".
    state: String,
});

item!(Memory {
    total_bytes: u64,
    swap_bytes: u64,
    /// Whether the kernel counts memory errors.
    errors_counted: bool,
    corrected_errors: u64,
    uncorrected_errors: u64,
});

item!(Node {
    id: u32,
    cpus: String,
    total_bytes: u64,
});

item!(
    /// A slot for a memory module; size_bytes is 0 when it is empty.
    Dimm {
        locator: String,
        bank: String,
        size_bytes: u64,
        kind: String,
        speed_mts: u32,
        manufacturer: String,
        part_number: String,
        serial: String,
    }
);

item!(Pci {
    address: String,
    /// Six hexadecimal digits: class, subclass and interface.
    class: String,
    class_name: &'static str,
    vendor_id: String,
    device_id: String,
    subsystem_id: String,
    vendor: String,
    device: String,
    driver: String,
});

item!(Usb {
    address: String,
    vendor_id: String,
    product_id: String,
    vendor: String,
    product: String,
    serial: String,
    speed_mbps: String,
});

item!(Disk {
    name: String,
    /// disk, raid, mapper, loop or virtual.
    kind: &'static str,
    /// Of a mapped device, such as vg0-root.
    mapped_name: String,
    vendor: String,
    model: String,
    serial: String,
    size_bytes: u64,
    removable: bool,
    read_only: bool,
    rotational: bool,
    /// As the kernel's driver sees it, such as running or live.
    state: String,
    raid_level: String,
    /// Disks that are missing from a RAID.
    raid_missing: u64,
    partitions: Vec<Partition>,
    /// Always there for a disk, also without a value.
    health: Option<Health>,
});

item!(
    /// What a disk says about itself.
    Health {
        /// Why SMART says nothing, and the words of smartctl for it.
        missing: &'static str,
        detail: String,
        /// The disk's own judgement; false when it expects to fail.
        passed: Option<bool>,
        temperature_c: Option<i64>,
        /// Above it the disk calls itself too hot.
        temperature_limit_c: Option<i64>,
        /// SATA disks without that number only say so.
        too_hot: bool,
        power_on_hours: Option<u64>,
        /// How much of the writes it is made for were done; can be over 100.
        wear_percent: Option<u64>,
        spare_percent: Option<u64>,
        spare_limit_percent: Option<u64>,
        /// The bits of NVMe.
        critical_warning: u64,
        media_errors: Option<u64>,
        reallocated_sectors: Option<u64>,
        pending_sectors: Option<u64>,
        uncorrectable_sectors: Option<u64>,
        cable_errors: Option<u64>,
        /// All of them, also those that nobody judges.
        attributes: Vec<Attribute>,
    }
);

item!(Attribute {
    /// The number of ATA.
    id: u64,
    name: String,
    value: String,
});

item!(
    /// Several disks as one: md, Btrfs or ZFS.
    Array {
        name: String,
        kind: &'static str,
        /// Of a Btrfs file system, whose label can be there twice.
        uuid: String,
        level: String,
        /// As the kernel says it, such as clean or DEGRADED.
        state: String,
        /// How many it should have.
        devices: u64,
        missing: u64,
        members: Vec<Member>,
        /// What md is doing: resync, recover, reshape, check or repair.
        action: String,
        progress_percent: Option<u64>,
        /// Sectors that differed at the last check.
        mismatches: u64,
    }
);

item!(Member {
    name: String,
    state: String,
    /// Errors since they were last set to 0; only Btrfs counts them here.
    errors: u64,
});

item!(Partition {
    name: String,
    size_bytes: u64,
});

item!(Module {
    name: String,
    size_bytes: u64,
    used_by: Vec<String>,
    /// Letters as in /proc/modules: O out of tree, E unsigned, P proprietary.
    taints: String,
    parameters: Vec<Parameter>,
    /// There are more parameters than returned.
    truncated: bool,
});

item!(Parameter {
    name: String,
    value: String,
    /// The value is not returned: the name is like that of a credential.
    withheld: bool,
});

item!(Boot {
    boot_id: String,
    booted_at_unix: i64,
    kernel: String,
    command_line: String,
    /// The bits of /proc/sys/kernel/tainted.
    taint: u64,
    oom_kills: u64,
    installed_kernels: Vec<String>,
    /// Since when the distribution asks for a reboot.
    reboot_required_unix: i64,
    crash_dumps: Vec<CrashDump>,
});

item!(CrashDump {
    path: String,
    mtime_unix: i64,
});

impl From<Warning> for Item {
    fn from(w: Warning) -> Self {
        Item::Warning(w)
    }
}
