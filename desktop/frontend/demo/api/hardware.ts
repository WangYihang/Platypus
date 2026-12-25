import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import { hash, hex } from "../world/random";
import { installedKernels, waitsForRestart } from "../world/packages";
import { RAID } from "../world/fleet";
import { DAY, GB, HOUR, KB, now } from "../world/time";
import { type Audit, auditRoutes, foundBy } from "./audits";
import { cpuModel, joined, physicalCores } from "./hosts";

type Part = api.Part;

export const MDS = "Vulnerable: Clear CPU buffers attempted, no microcode; SMT Host state unknown";
/** As a virtual machine sees it when its provider hides the microcode. */
export const openToMDS = (h: Host) => !!h.facts.mds;

const GUEST = { gather_data_sampling: "Unknown: Dependent on hypervisor status", meltdown: "Mitigation: PTI", spec_store_bypass: "Mitigation: Speculative Store Bypass disabled via prctl", spectre_v1: "Mitigation: usercopy/swapgs barriers and __user pointer sanitization", spectre_v2: "Mitigation: Retpolines; IBPB: conditional; IBRS_FW; STIBP: disabled; RSB filling" };
const METAL = { gather_data_sampling: "Mitigation: Microcode", mds: "Not affected", meltdown: "Not affected", mmio_stale_data: "Mitigation: Clear CPU buffers; SMT vulnerable", spec_store_bypass: "Mitigation: Speculative Store Bypass disabled via prctl", spectre_v1: GUEST.spectre_v1, spectre_v2: "Mitigation: Enhanced / Automatic IBRS; IBPB: conditional; RSB filling; PBRSB-eIBRS: SW sequence" };
const ARM = { meltdown: "Not affected", spec_store_bypass: "Mitigation: Speculative Store Bypass disabled via prctl", spectre_v1: "Mitigation: __user pointer sanitization", spectre_v2: "Mitigation: CSV2, BHB" };

function vulnerabilities(h: Host): api.HardwareVulnerability[] {
    const known: Record<string, string> = h.facts.system.arch === "arm64" ? ARM : h.facts.hardware ? METAL : { ...GUEST, mds: openToMDS(h) ? MDS : "Mitigation: Clear CPU buffers; SMT Host state unknown" };
    return Object.entries(known).map(([name, state]) => ({ name, state })).sort((a, b) => (a.name < b.name ? -1 : 1));
}

const flagged = (when: boolean, flag: string, severity: api.AuditFlag["severity"]): api.AuditFlag[] => (when ? [{ flag, severity }] : []);
const rounded = (h: Host) => Math.ceil(h.facts.memory / GB) * GB;

function general(h: Host): Part[] {
    const { hardware, system: { kernel }, bootedAt, cores, memory } = h.facts;
    const arm = h.facts.system.arch === "arm64";
    const root = h.files.disks[0]!.device;
    const waits = h.files.find("/run/reboot-required");
    return [
        {
            type: "boot", flags: flagged(waitsForRestart(h) && !!waits, "reboot_pending", "low"),
            boot: { boot_id: hex(`${h.id} boot ${bootedAt}`, 32).replace(/^(.{8})(.{4})(.{4})(.{4})/, "$1-$2-$3-$4-"), booted_at_unix: bootedAt, kernel, command_line: `BOOT_IMAGE=/boot/vmlinuz-${kernel} root=${root} ro ${hardware ? "quiet" : "console=ttyS0"}`, taint: 0, installed_kernels: installedKernels(h), reboot_required_unix: waits?.mtime },
        },
        {
            type: "cpu", flags: flagged(openToMDS(h), "cpu_vulnerable", "medium"),
            cpu: { model: cpuModel(h), vendor: arm ? "ARM" : "GenuineIntel", ...(!arm && { sockets: 1, cores: physicalCores(h) }), threads: cores, ...(hardware && !arm && { microcode: "0x64" }), vulnerabilities: vulnerabilities(h) },
        },
        { type: "memory", memory: { total_bytes: memory, swap_bytes: 0, errors_counted: hasSlots(h), ...(hasSlots(h) && { corrected_errors: 0, uncorrected_errors: 0 }) } },
        { type: "system", system: hasSlots(h) ? { vendor: hardware!.vendor, product: hardware!.model, serial: "EC21X4400731", uuid: hex(`${h.id} uuid`, 32).replace(/^(.{8})(.{4})(.{4})(.{4})/, "$1-$2-$3-$4-"), board: "E3-1U", chassis_type: 23, bios_version: "1.8", bios_date: "02/11/2025" } : { vendor: hardware?.vendor ?? "Example Cloud", product: hardware?.model ?? "Virtual Machine" } },
    ];
}

/** Only the server in the rack says what is in its slots. */
const hasSlots = (h: Host) => !!h.facts.hardware?.rack;

const slots = (h: Host): Part[] =>
    [1, 2, 3, 4].map((n) => {
        const full = n <= 2;
        return { type: "dimm", dimm: { locator: `DIMM_${n > 2 ? "B" : "A"}${2 - (n % 2)}`, size_bytes: full ? rounded(h) / 2 : 0, ...(full && { kind: "DDR4", speed_mts: 3200, manufacturer: "Example Memory", part_number: "EM4-16E32", serial: hex(`${h.id} dimm ${n}`, 8).toUpperCase() }) } };
    });

const disk = (more: Partial<api.Disk> & { name: string }, flags: api.AuditFlag[] = []): Part => ({ type: "disk", flags, disk: { kind: "disk", ...more } });
const TEMPERATURE = 34;

function disks(h: Host): Part[] {
    const { hardware } = h.facts;
    if (!hasSlots(h)) {
        const [name, more]: [RegExp, Partial<api.Disk>] = hardware ? [/p\d+$/, { model: "SD card", removable: false }] : [/\d+$/, { vendor: "0x1af4" }];
        return h.files.disks.map((d) => {
            const partition = d.device.slice(5);
            return disk({ name: partition.replace(name, ""), ...more, size_bytes: d.total + (d.mountpoint === "/" ? 0.5 * GB : 0), rotational: false, health: { missing: hardware ? "unsupported" : "virtual" }, partitions: [{ name: partition, size_bytes: d.total }] });
        });
    }
    const missing = hardware!.diskFailed ? 1 : 0;
    const hours = Math.floor((now() - h.facts.installedAt) / HOUR);
    const [root, raid] = h.files.disks;
    const size = Math.round(476.94 * GB);
    return [
        { type: "array", flags: [], array: { name: "md0", kind: "md", level: "raid1", state: "clean", devices: 2, missing, uuid: "8d1f0c5e:4be7a92f:63c01d7a:90b3e41c", members: [{ name: "nvme0n1p2", state: "in_sync" }] } },
        disk({ name: "md0", kind: "raid", raid_level: "raid1", raid_missing: missing, size_bytes: 488_253_440 * KB, partitions: [] }, flagged(missing > 0 && raid?.device === RAID, "raid_degraded", "high")),
        disk({ name: "nvme0n1", model: "Example NVMe 512", serial: "EN5120A7719", size_bytes: size, state: "live", rotational: false, health: { passed: true, read_at_unix: now() - 2 * HOUR, temperature_c: TEMPERATURE + Math.round(6 * hash(h.seed, 97)), temperature_limit_c: 80, wear_percent: 23, spare_percent: 100, spare_limit_percent: 10, media_errors: 0, power_on_hours: hours + 41 }, partitions: [{ name: "nvme0n1p1", size_bytes: size - 488_253_440 * KB }, { name: "nvme0n1p2", size_bytes: 488_253_440 * KB }] }),
        disk({ name: "sda", model: "Example SSD 64", serial: "ES0640B1183", size_bytes: Math.round(59.6 * GB), state: "running", rotational: false, health: { passed: true, read_at_unix: now() - 2 * HOUR, temperature_c: TEMPERATURE - 3, wear_percent: 6, reallocated_sectors: 0, pending_sectors: 0, power_on_hours: hours + 39 }, partitions: [{ name: "sda1", size_bytes: 0.5 * GB }, { name: "sda2", size_bytes: root!.total }] }),
    ];
}

const pci = (address: string, class_name: string, device: string, driver: string): Part => ({ type: "pci", pci: { address, class_name, device, driver } });
const module = (name: string, size_bytes: number, used_by: string[] = []): Part => ({ type: "module", flags: [], module: { name, size_bytes, used_by } });

function devices(h: Host): Part[] {
    if (hasSlots(h)) return [pci("0000:01:00.0", "Non-volatile memory controller", "NVMe SSD Controller", "nvme"), pci("0000:03:00.0", "Ethernet controller", "I210 Gigabit Network Connection", "igb"), pci("0000:03:00.1", "Ethernet controller", "I210 Gigabit Network Connection", "igb"), pci("0000:00:17.0", "SATA controller", "SATA AHCI Controller", "ahci"), pci("0000:05:00.0", "VGA compatible controller", "Management controller graphics", "ast")];
    if (h.facts.hardware) return [{ type: "usb", usb: { address: "1-1.3", vendor: "Example Labels", product: "Label printer 4x6", speed_mbps: "480" } }, { type: "usb", usb: { address: "1-1.4", vendor: "Example Scanners", product: "Barcode scanner", speed_mbps: "12" } }];
    return [pci("0000:00:03.0", "Ethernet controller", "Virtio network device", "virtio-pci"), ...h.files.disks.map((_, i) => pci(`0000:00:0${4 + i}.0`, "SCSI storage controller", "Virtio block device", "virtio-pci")), pci("0000:00:06.0", "Unclassified device", "Virtio memory balloon", "virtio-pci")];
}

function modules(h: Host): Part[] {
    const all = [module("nf_tables", 356_352, ["nft_ct"]), module("nft_ct", 24_576), module("nf_conntrack", 200_704, h.containers.length > 0 ? ["nft_ct", "nf_nat"] : ["nft_ct"])];
    if (hasSlots(h)) all.push(module("nvme", 61_440), module("nvme_core", 208_896, ["nvme"]), module("igb", 323_584), module("raid1", 57_344), module("md_mod", 208_896, ["raid1"]), module("ahci", 49_152));
    else if (h.facts.hardware) all.push(module("usblp", 28_672), module("brcmfmac", 372_736), module("vc4", 356_352));
    else all.push(module("virtio_net", 98_304), module("virtio_blk", 32_768), module("virtio_balloon", 28_672));
    if (h.containers.length > 0) all.push(module("overlay", 196_608), module("br_netfilter", 32_768), module("nf_nat", 61_440));
    if (h.files.disks.some((d) => d.fstype === "xfs")) all.push(module("xfs", 2_101_248));
    if (h.service("nfs-server")) all.push(module("nfsd", 819_200), module("lockd", 143_360, ["nfsd"]));
    return all.sort((a, b) => (a.module!.name < b.module!.name ? -1 : 1));
}

const partsOf = (h: Host): Part[] => [...general(h), ...(hasSlots(h) ? slots(h) : []), ...disks(h), ...devices(h), ...modules(h)];

function evidence({ boot, cpu, disk: d, type }: Part): string {
    if (cpu) return cpu.vulnerabilities!.filter((v) => v.state.startsWith("Vulnerable")).map((v) => `${v.name}: ${v.state}`).join(", ");
    if (boot) return `/run/reboot-required, ${Math.floor((now() - boot.reboot_required_unix!) / DAY)} days ago`;
    return d ? `${d.name} (${d.raid_level}): ${d.raid_missing} missing` : type;
}

export const hardware: Audit<Part & { user?: string }> = { name: "hardware", path: "hardware", list: "items", items: partsOf, type: (p) => p.type, evidence };
export const hardwareRoutes = auditRoutes(hardware);

const SINCE: Record<string, (h: Host) => number> = { raid_degraded: (h) => h.facts.hardware!.diskFailed!, cpu_vulnerable: (h) => joined(h) + 1400, reboot_pending: (h) => h.files.find("/run/reboot-required")?.mtime ?? now() };
const TITLES: Record<string, string> = { raid_degraded: "A RAID is missing a disk", cpu_vulnerable: "A weakness of the processor is not mitigated", reboot_pending: "The host waits for a reboot" };

/** What is wrong with the parts, with the time since when it is so. */
export const hardwareProblems = (h: Host) =>
    foundBy(hardware, h).map((f) => {
        const problem = f.id.split(".")[1]!;
        return { ...f, problem, item: problem === "raid_degraded" ? "md0" : f.evidence.split(":")[0]!, title: TITLES[problem]!, since: SINCE[problem]!(h) };
    });
