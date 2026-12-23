use super::*;
use collector::fake::FakeHost;
use collector::host::{ExecOutput, HostError};
use serde_json::{json, Value};

const PCI: &str = "/sys/devices/pci0000:00";

/// scope is what the manifest allows.
fn scope(path: &str) -> bool {
    collector::fake::allowed(include_str!("../plugin.yaml"), path)
}

/// A server with an NVMe disk, two SATA disks in a RAID and a USB stick.
fn server() -> FakeHost {
    let disk = |h: FakeHost, name: &str, parent: &str, sectors: &str| {
        let dir = format!("{parent}/{name}");
        h.link(&format!("/sys/class/block/{name}"), &dir)
            .file(&format!("{dir}/size"), sectors)
            .file(&format!("{dir}/ro"), "0\n")
    };
    let mut h = FakeHost::new(scope)
        .file("/proc/cpuinfo", "processor\t: 0\nvendor_id\t: GenuineIntel\nmodel name\t: Xeon\nphysical id\t: 0\ncore id\t: 0\n\nprocessor\t: 1\nmodel name\t: Xeon\nphysical id\t: 1\ncore id\t: 0\n")
        .file("/sys/devices/system/cpu/vulnerabilities/mds", "Vulnerable: no microcode\n")
        .file("/proc/meminfo", "MemTotal:  2048 kB\nSwapTotal: 1024 kB\n")
        .file("/sys/devices/system/edac/mc/mc0/ce_count", "3\n")
        .file("/sys/devices/system/edac/mc/mc0/ue_count", "0\n")
        .file("/sys/devices/virtual/dmi/id/product_name", "PowerEdge R740\n")
        .error("/sys/devices/virtual/dmi/id/product_serial", HostError::PermissionDenied)
        .error("/sys/devices/virtual/dmi/id/product_uuid", HostError::PermissionDenied)
        .file("/proc/stat", "cpu 1 2\nbtime 1700000000\n")
        .file("/proc/vmstat", "nr_free 1\noom_kill 2\n")
        .file("/proc/cmdline", "root=/dev/sda1 quiet\n")
        .file("/proc/sys/kernel/tainted", "4096\n")
        .file("/run/reboot-required", "x")
        .stat_as("/run/reboot-required", |s| s.mtime_unix = 1_700_000_100)
        .file("/lib/modules/6.1.0-9/modules.dep", "x")
        .file("/var/crash/202401011200/dump.202401011200", "x")
        .file("/var/crash/kdump_lock", "x")
        .file("/sys/fs/pstore/dmesg-efi-1", "x")
        .link("/sys/bus/pci/devices/0000:00:02.0", &format!("{PCI}/0000:00:02.0"))
        .file(&format!("{PCI}/0000:00:02.0/class"), "0x030000\n")
        .file(&format!("{PCI}/0000:00:02.0/vendor"), "0x10DE\n")
        .file(&format!("{PCI}/0000:00:02.0/device"), "0x1db6\n")
        .link(&format!("{PCI}/0000:00:02.0/driver"), "../../../bus/pci/drivers/nvidia")
        .file("/usr/share/misc/pci.ids", "10de  NVIDIA Corporation\n\t1db6  GV100GL [Tesla V100]\n")
        .link("/sys/bus/usb/devices/1-1", &format!("{PCI}/usb1/1-1"))
        .file(&format!("{PCI}/usb1/1-1/idVendor"), "0781\n")
        .file(&format!("{PCI}/usb1/1-1/idProduct"), "5581\n")
        .file(&format!("{PCI}/usb1/1-1/product"), "Ultra\n")
        .file(&format!("{PCI}/usb1/1-1/serial"), "4C53\n")
        .file("/sys/bus/usb/devices/1-1:1.0/bInterfaceClass", "08\n")
        .file("/proc/modules", "nvidia 100 1 - Live 0x0 (POE)\nwl 50 0 - Live 0x0\n")
        .file("/sys/module/wl/parameters/debug", "0\n")
        .file("/sys/module/wl/parameters/wep_key", "hunter2\n")
        .file("/sys/module/wl/parameters/trigger", "x")
        .stat_as("/sys/module/wl/parameters/trigger", |s| s.mode = 0o200);
    let ata = format!("{PCI}/ata1/0:0:0:0");
    h = disk(h, "nvme0n1", &format!("{PCI}/nvme/nvme0"), "1000\n");
    h = disk(
        h,
        "nvme0n1p1",
        &format!("{PCI}/nvme/nvme0/nvme0n1"),
        "900\n",
    );
    h = disk(h, "sda", &format!("{ata}/block"), "2000\n");
    h = disk(h, "sda1", &format!("{ata}/block/sda"), "1990\n");
    h = disk(h, "md0", "/sys/devices/virtual/block", "2000\n");
    h = disk(h, "loop0", "/sys/devices/virtual/block", "0\n");
    h.link(
        &format!("{PCI}/nvme/nvme0/nvme0n1/device"),
        &format!("{PCI}/nvme/nvme0"),
    )
    .file(&format!("{PCI}/nvme/nvme0/serial"), "S4EV    \n")
    .file(&format!("{PCI}/nvme/nvme0/state"), "live\n")
    .link(&format!("{ata}/block/sda/device"), &ata)
    .file(&format!("{ata}/vendor"), "ATA     \n")
    .file(&format!("{ata}/model"), "WDC WD20\n")
    .file(&format!("{ata}/state"), "offline\n")
    .file(&format!("{ata}/block/sda/queue/rotational"), "1\n")
    .bytes(&format!("{ata}/vpd_pg80"), b"\0\x80\0\x04WD-1")
    .file("/sys/devices/virtual/block/md0/md/level", "raid1\n")
    .file("/sys/devices/virtual/block/md0/md/degraded", "1\n")
    .file("/sys/devices/virtual/block/md0/md/array_state", "clean\n")
    .file("/sys/devices/virtual/block/md0/md/raid_disks", "2\n")
    .file("/sys/devices/virtual/block/md0/md/sync_action", "recover\n")
    .file(
        "/sys/devices/virtual/block/md0/md/sync_completed",
        "244941 / 612352\n",
    )
    .file("/sys/devices/virtual/block/md0/md/mismatch_cnt", "0\n")
    .file(
        "/sys/devices/virtual/block/md0/md/dev-sda/state",
        "in_sync\n",
    )
    .file("/sys/devices/virtual/block/md0/md/dev-sdb/state", "spare\n")
    .file(&format!("{PCI}/nvme/nvme0/hwmon1/temp1_input"), "49850\n")
    .file(&format!("{PCI}/nvme/nvme0/hwmon1/temp1_max"), "69850\n")
}

/// A host where every disk answers with this, or that has no smartctl.
impl Commands for Option<&'static str> {
    fn exec(&self, _: &str, _: &[String]) -> Result<ExecOutput, HostError> {
        let stdout = self.ok_or(HostError::NotFound)?.to_string();
        Ok(ExecOutput {
            stdout,
            ..Default::default()
        })
    }
}

/// all walks the pages of one size, as the server does.
fn all(host: &FakeHost, max_items: usize) -> Vec<Value> {
    all_with(host, None, max_items)
}

fn all_with(host: &FakeHost, smartctl: Option<&'static str>, max_items: usize) -> Vec<Value> {
    let mut out = Vec::new();
    let mut req = Request {
        max_items,
        ..Default::default()
    };
    loop {
        let page = collect(host, &smartctl, &req).unwrap();
        assert!(page.items.len() <= max_items);
        out.extend(page.items.iter().map(|i| serde_json::to_value(i).unwrap()));
        assert!(out.len() < 1000, "it does not end");
        if page.done {
            return out;
        }
        req.cursor = page.next_cursor;
    }
}

fn of<'a>(items: &'a [Value], kind: &str) -> Vec<&'a Value> {
    items.iter().filter(|i| i["item"] == kind).collect()
}

#[test]
fn a_server() {
    let items = all(&server(), 500);
    assert_eq!(
        *of(&items, "boot")[0],
        json!({
            "item": "boot", "booted_at_unix": 1_700_000_000, "command_line": "root=/dev/sda1 quiet", "taint": 4096, "oom_kills": 2,
            "installed_kernels": ["6.1.0-9"], "reboot_required_unix": 1_700_000_100,
            "crash_dumps": [{"path": "/var/crash/202401011200"}, {"path": "/sys/fs/pstore/dmesg-efi-1"}],
        })
    );
    assert_eq!(
        *of(&items, "cpu")[0],
        json!({
            "item": "cpu", "model": "Xeon", "vendor": "GenuineIntel", "sockets": 2, "cores": 2, "threads": 2,
            "vulnerabilities": [{"name": "mds", "state": "Vulnerable: no microcode"}],
        })
    );
    assert_eq!(
        *of(&items, "memory")[0],
        json!({"item": "memory", "total_bytes": 2 << 20, "swap_bytes": 1 << 20, "errors_counted": true, "corrected_errors": 3})
    );
    assert_eq!(
        *of(&items, "system")[0],
        json!({"item": "system", "product": "PowerEdge R740"})
    );
    assert_eq!(
        *of(&items, "pci")[0],
        json!({
            "item": "pci", "address": "0000:00:02.0", "class": "030000", "class_name": "Display", "vendor_id": "10de", "device_id": "1db6",
            "vendor": "NVIDIA Corporation", "device": "GV100GL [Tesla V100]", "driver": "nvidia",
        })
    );
    assert_eq!(
        of(&items, "usb"),
        [
            &json!({"item": "usb", "address": "1-1", "vendor_id": "0781", "product_id": "5581", "product": "Ultra", "serial": "4C53"})
        ]
    );
    let notes = of(&items, "warning");
    assert_eq!(notes.len(), 1, "{notes:?}");
    assert_eq!(notes[0]["message"], "not readable, with 2 files in all");
}

#[test]
fn disks_and_modules() {
    let items = all(&server(), 500);
    assert_eq!(
        of(&items, "disk"),
        [
            &json!({"item": "disk", "name": "md0", "kind": "raid", "size_bytes": 1_024_000, "raid_level": "raid1", "raid_missing": 1}),
            &json!({
                "item": "disk", "name": "nvme0n1", "kind": "disk", "size_bytes": 512_000, "serial": "S4EV", "state": "live",
                "health": {"missing": "not_installed", "temperature_c": 50, "temperature_limit_c": 70},
                "partitions": [{"name": "nvme0n1p1", "size_bytes": 460_800}],
            }),
            &json!({
                "item": "disk", "name": "sda", "kind": "disk", "size_bytes": 1_024_000, "model": "WDC WD20", "serial": "WD-1", "state": "offline",
                "rotational": true, "partitions": [{"name": "sda1", "size_bytes": 1_018_880}], "health": {"missing": "offline"},
            }),
        ]
    );
    assert_eq!(
        of(&items, "module"),
        [
            &json!({"item": "module", "name": "nvidia", "size_bytes": 100, "taints": "POE"}),
            &json!({
                "item": "module", "name": "wl", "size_bytes": 50,
                "parameters": [{"name": "debug", "value": "0"}, {"name": "trigger"}, {"name": "wep_key", "withheld": true}],
            }),
        ]
    );
    assert!(!json!(items).to_string().contains("hunter2"));
}

const FS: &str = "/sys/fs/btrfs/7109c1f7-3c70-4f6b-9ea3-b1842714da10";

/// btrfs adds a device as Linux 6.8 shows it.
fn btrfs(host: FakeHost, fs: &str, id: u32, missing: u32) -> FakeHost {
    let stats = "write_errs 1\nread_errs 2\nflush_errs 0\ncorruption_errs 0\ngeneration_errs 0\n";
    host.file(&format!("{fs}/label"), "data\n")
        .file(
            &format!("{fs}/devinfo/{id}/missing"),
            &format!("{missing}\n"),
        )
        .file(&format!("{fs}/devinfo/{id}/error_stats"), stats)
}

#[test]
fn arrays() {
    let mut host = btrfs(btrfs(server(), FS, 1, 0), FS, 2, 1)
        .file("/sys/fs/btrfs/features/raid56", "0\n")
        .file("/proc/spl/kstat/zfs/arcstats", "1 2\n")
        .file("/proc/spl/kstat/zfs/tank/state", "DEGRADED\n");
    host = btrfs(host, "/sys/fs/btrfs/one-disk", 1, 0);
    let items = all(&host, 500);
    assert_eq!(
        of(&items, "array"),
        [
            &json!({
                "item": "array", "name": "data", "kind": "btrfs", "uuid": "7109c1f7-3c70-4f6b-9ea3-b1842714da10", "devices": 2, "missing": 1,
                "members": [{"name": "device 1", "state": "present", "errors": 3}, {"name": "device 2", "state": "missing", "errors": 3}],
            }),
            &json!({
                "item": "array", "name": "md0", "kind": "md", "level": "raid1", "state": "clean", "devices": 2, "missing": 1,
                "members": [{"name": "sda", "state": "in_sync"}, {"name": "sdb", "state": "spare"}],
                "action": "recover", "progress_percent": 40,
            }),
            &json!({"item": "array", "name": "tank", "kind": "zfs", "state": "DEGRADED"}),
        ]
    );
    assert!(of(&items, "warning")
        .iter()
        .all(|w| w["code"] != "out_of_scope"));
}

#[test]
fn small_pages_have_the_same() {
    let host = server();
    let whole = all(&host, 500);
    for size in [1, 2, 5] {
        assert_eq!(all(&host, size), whole, "pages of {size}");
    }
    assert!(collect(
        &host,
        &None,
        &Request {
            cursor: "x".into(),
            ..Default::default()
        }
    )
    .is_err());
}

#[test]
fn an_empty_host_has_no_devices() {
    let items = all(&FakeHost::new(|_| true), 500);
    let kinds: Vec<_> = items.iter().map(|i| i["item"].as_str().unwrap()).collect();
    assert_eq!(kinds, ["boot", "cpu", "memory", "system"]);
}

#[test]
fn a_link_out_of_scope_is_reported() {
    let host = server().error("/sys/bus/pci/devices", HostError::OutOfScope);
    let items = all(&host, 500);
    let notes = of(&items, "warning");
    assert!(
        notes
            .iter()
            .any(|w| w["code"] == "out_of_scope" && w["path"] == "/sys/bus/pci/devices"),
        "{notes:?}"
    );
    assert!(of(&items, "pci").is_empty());
}

/// Which disks are asked, and what is said of the others.
#[test]
fn smart() {
    let sata = include_str!("../testdata/sata-healthy.json");
    let mut host = server();
    let mut add = |name: &str, bus: &str, files: &[(&str, &str)]| {
        let device = format!("{PCI}/{bus}");
        let dir = format!("{device}/block/{name}");
        let mut h = std::mem::replace(&mut host, FakeHost::new(scope))
            .link(&format!("/sys/class/block/{name}"), &dir)
            .link(&format!("{dir}/device"), &device)
            .file(&format!("{dir}/size"), "2048\n");
        for (file, text) in files {
            h = h.file(&format!("{device}/{file}"), text);
        }
        host = h;
    };
    add("vda", "0000:00:09.0/virtio3", &[]);
    add(
        "sdc",
        "0000:00:0a.0/host9/target9:0:0/9:0:0:0",
        &[("model", "QEMU HARDDISK\n")],
    );
    add(
        "sdd",
        "0000:00:0b.0/host8/target8:0:0/8:0:0:0",
        &[("model", "LOGICAL VOLUME\n")],
    );
    add(
        "sde",
        "0000:00:1f.2/ata7/host7/target7:0:0/7:0:0:0",
        &[("model", "WDC\n"), ("state", "running\n")],
    );
    let controller = format!("{PCI}/0000:00:0b.0/driver");
    let host = host.link(&controller, "../../../bus/pci/drivers/megaraid_sas");
    let items = all_with(&host, Some(sata), 500);
    let said = |name: &str| {
        let disk = of(&items, "disk").into_iter().find(|d| d["name"] == name);
        let health = &disk.unwrap()["health"];
        (health["missing"].clone(), health["passed"].clone())
    };
    assert_eq!(said("sde"), (Value::Null, json!(true)));
    assert_eq!(said("nvme0n1"), (Value::Null, json!(true)));
    for (name, why) in [
        ("vda", "virtual"),
        ("sdc", "virtual"),
        ("sdd", "raid_controller"),
        ("sda", "offline"),
    ] {
        assert_eq!(said(name), (json!(why), Value::Null), "{name}");
    }
}
