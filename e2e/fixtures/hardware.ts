// The hardware of a made-up server and its kernel log.

const now = () => Math.floor(Date.now() / 1000);
const GB = 1024 ** 3;
const HOUR = 3600;
const DAY = 24 * HOUR;
const MASK = "[redacted]";

type Part = { type: string; flags?: { flag: string; severity: string }[]; [field: string]: unknown };

// A server with a RAID that lost a disk and a module without a signature.
function parts(hidden: boolean): Part[] {
    const secret = (v: string) => (hidden ? MASK : v);
    const dimm = (n: number, serial?: string) => ({
        type: "dimm",
        dimm: {
            locator: `DIMM_A${n}`, bank: "P0", size_bytes: serial ? 32 * GB : 0,
            ...(serial && { kind: "DDR5", speed_mts: 4800, manufacturer: "Samsung", part_number: "M321R4GA3BB6", serial: secret(serial) }),
        },
    });
    const disk = (name: string, over: object, flags: Part["flags"] = []) => ({ type: "disk", flags, disk: { name, kind: "disk", ...over } });
    const pci = (address: string, class_name: string, vendor: string, device: string, driver?: string) => ({
        type: "pci", pci: { address, class: "020000", class_name, vendor_id: "8086", device_id: "1593", vendor, device, driver },
    });
    const module = (name: string, size_bytes: number, used_by: string[], over: object = {}, flags: Part["flags"] = []) => ({
        type: "module", flags, module: { name, size_bytes, used_by, ...over },
    });
    return [
        {
            type: "boot",
            boot: {
                boot_id: "5f0c8c1e-6b0e-4a53-9d1c-0a5f4f1f7b2d", booted_at_unix: now() - 41 * DAY, kernel: "6.8.0-45-generic",
                command_line: secret("BOOT_IMAGE=/vmlinuz-6.8.0-45-generic root=/dev/md0 ro quiet"), taint: 12_288,
                installed_kernels: ["6.8.0-45-generic", "6.8.0-51-generic"], reboot_required_unix: now() - 6 * DAY,
            },
        },
        {
            type: "cpu",
            cpu: {
                model: "AMD EPYC 9124 16-Core Processor", vendor: "AuthenticAMD", sockets: 1, cores: 16, threads: 32, microcode: "0xa101148",
                vulnerabilities: [
                    { name: "meltdown", state: "Not affected" },
                    { name: "spectre_v2", state: "Mitigation: Enhanced / Automatic IBRS; IBPB: conditional" },
                    { name: "tsa", state: "Vulnerable: No microcode" },
                ],
            },
        },
        { type: "memory", memory: { total_bytes: 62.6 * GB, swap_bytes: 8 * GB, errors_counted: true, corrected_errors: 0, uncorrected_errors: 0 } },
        { type: "node", node: { id: 0, cpus: "0-31", total_bytes: 62.6 * GB } },
        {
            type: "system",
            system: {
                vendor: "Supermicro", product: "AS-1015A-MT", serial: secret("S515412X3A12345"), uuid: secret("4c4c4544-0042-3510-8051-b4c04f4e4a32"),
                board_vendor: "Supermicro", board: "H13SAE-MF", board_serial: secret("ZM234S012345"), chassis_type: 23,
                bios_vendor: "American Megatrends", bios_version: "1.4a", bios_date: "03/18/2026",
            },
        },
        dimm(1, "80CE012316045B2F1A"),
        dimm(2, "80CE012316045B2F1B"),
        dimm(3),
        {
            type: "array", flags: [{ flag: "raid_rebuilding", severity: "low" }],
            array: {
                name: "md0", kind: "md", level: "raid1", state: "clean", devices: 2, missing: 1, action: "recover", progress_percent: 40,
                members: [{ name: "nvme0n1p2", state: "in_sync" }, { name: "nvme1n1p2", state: "spare" }],
            },
        },
        disk("md0", { kind: "raid", raid_level: "raid1", raid_missing: 1, size_bytes: 894 * GB }, [{ flag: "raid_degraded", severity: "high" }]),
        disk("nvme0n1", {
            model: "SAMSUNG MZQL2960HCJR", serial: secret("S64FNE0T512345"), size_bytes: 894 * GB, state: "live",
            health: {
                passed: true, temperature_c: 41, temperature_limit_c: 80, wear_percent: 12, spare_percent: 100, spare_limit_percent: 10,
                media_errors: 0, power_on_hours: 20_114, attributes: [{ name: "Unsafe shutdowns", value: "3" }],
            },
            partitions: [{ name: "nvme0n1p1", size_bytes: 0.5 * GB }, { name: "nvme0n1p2", size_bytes: 893 * GB }],
        }),
        disk("sda", {
            model: "Samsung 870", serial: secret("S5Y1NG0N1234F2"), size_bytes: 1863 * GB, state: "running", rotational: true,
            health: {
                missing: "standby", read_at_unix: now() - 9 * HOUR, passed: true, pending_sectors: 24, reallocated_sectors: 8,
                grew: [{ counter: "pending_sectors", from: 0, at_unix: now() - 2 * DAY }],
            },
        }, [{ flag: "disk_unreadable_sectors", severity: "high" }]),
        disk("sdb", { model: "WDC WD20", size_bytes: 1863 * GB, state: "running", health: { missing: "not_installed" } }),
        pci("0000:01:00.0", "Non-volatile memory controller", "Samsung Electronics Co Ltd", "NVMe SSD Controller PM9A3", "nvme"),
        pci("0000:41:00.0", "Ethernet controller", "Intel Corporation", "Ethernet Controller E810-C for SFP", "ice"),
        { type: "usb", usb: { address: "1-1", vendor_id: "0557", product_id: "2419", vendor: "ATEN", product: "Virtual Keyboard and Mouse", speed_mbps: "480" } },
        module("ice", 2_199_552, [], { parameters: [] }),
        module("nvme_core", 208_896, ["nvme"], { parameters: [{ name: "max_retries", value: secret("5") }, { name: "auth_key", withheld: true }] }),
        module("zfs", 6_651_904, [], { taints: "POE" }, [{ flag: "module_unsigned", severity: "low" }]),
    ];
}

export function hardware() {
    const finding = (flag: string, severity: string, title: string, evidence: string, remediation: string) => ({
        check_id: `hardware.${flag}`, severity, confidence: "high", title, evidence, remediation,
    });
    const all = parts(false);
    return {
        host_id: "host-web",
        collected: true,
        collected_at_unix: now() - 2 * HOUR,
        incomplete: false,
        items_total: all.length,
        types: Object.fromEntries(all.map(({ type }) => [type, all.filter((p) => p.type === type).length])),
        users: [],
        counts: {},
        warnings: [],
        policy_mode: "full",
        findings: [
            finding("disk_unreadable_sectors", "high", "A disk has sectors that cannot be read", "sda Samsung 870: 24 sectors cannot be read (0 before)", "Copy what matters, then replace the disk."),
            finding("raid_degraded", "high", "A RAID is missing a disk", "md0 (raid1): 1 missing", "Replace the disk and add it with `mdadm --add`."),
            finding("cpu_vulnerable", "medium", "A weakness of the processor is not mitigated", "tsa: Vulnerable: No microcode", "Install the newest microcode and kernel, and restart the host."),
            finding("reboot_pending", "low", "The host waits for a reboot", "/run/reboot-required, 6 days ago", "Restart the host when it suits."),
            finding("module_unsigned", "low", "A kernel module without a valid signature is loaded", "zfs", "Check where the module comes from."),
        ],
    };
}

export function hardwareItems(params: URLSearchParams, hidden: boolean) {
    const [types, q, flag] = [params.getAll("type"), params.get("q") ?? "", params.get("flag")];
    const flags = (p: Part) => p.flags ?? [];
    const items = parts(hidden).filter((p) =>
        (!types.length || types.includes(p.type)) && JSON.stringify(p).includes(q) && (!flag || flags(p).some((f) => f.flag === flag)) &&
        (!params.has("flagged") || flags(p).length > 0));
    return { items, total: items.length, redaction: hidden ? "all" : "none", masked_values: 0 };
}

export interface JournalQuery {
    kernel?: boolean;
    priority?: string;
    unit?: string;
}

export function kernelLog({ kernel, priority = "7" }: JournalQuery) {
    if (!kernel) return { entries: [] };
    const line = (ago: number, p: number, message: string) => ({ timestampUs: (now() - ago) * 1e6, priority: p, message, identifier: "kernel", cursor: `s=${ago}` });
    return {
        entries: [
            line(3 * DAY, 3, "I/O error, dev nvme1n1, sector 1953523712 op 0x0:(READ) flags 0x80700"),
            line(3 * DAY - 2, 2, "md/raid1:md0: Disk failure on nvme1n1p2, disabling device."),
            line(9 * DAY, 4, "perf: interrupt took too long (2503 > 2500), lowering kernel.perf_event_max_sample_rate to 79750"),
            line(41 * DAY, 6, "Linux version 6.8.0-45-generic"),
        ].filter((e) => e.priority <= Number(priority)),
    };
}
