import type { DiskArray, DiskHealth, HardwarePart, HostCPU, PCIDevice, USBDevice } from "@/lib/api";
import { t, type TextKey, word } from "@/i18n";

// The rules about kernel modules, disks and arrays in internal/hostfacts/hardware/rules.go:
// the rows of their tables have these flags.
export const MODULE_FLAGS: Record<string, TextKey> = { module_unsigned: "system:hardware.flags.unsigned" };
export const DISK_FLAGS: Record<string, TextKey> = {
    raid_degraded: "system:hardware.flags.diskMissing",
    disk_offline: "system:hardware.flags.offline",
    disk_hot: "hardware:disk.flag.disk_hot",
    disk_failing: "hardware:disk.flag.disk_failing",
    disk_unreadable_sectors: "hardware:disk.flag.disk_unreadable_sectors",
    disk_media_errors: "hardware:disk.flag.disk_media_errors",
    disk_reallocated_sectors: "hardware:disk.flag.disk_reallocated_sectors",
    disk_worn: "hardware:disk.flag.disk_worn",
    disk_cable_errors: "hardware:disk.flag.disk_cable_errors",
};
export const ARRAY_FLAGS: Record<string, TextKey> = {
    raid_degraded: "hardware:array.flag.raid_degraded",
    pool_degraded: "hardware:array.flag.pool_degraded",
    raid_rebuilding: "hardware:array.flag.raid_rebuilding",
};

/** Joins what is known. */
export const words = (...parts: (string | number | undefined)[]) => parts.filter(Boolean).join(" ") || undefined;

export const processors = (c: HostCPU) =>
    [
        c.sockets && t("system:hardware.cpu.sockets", { count: c.sockets }),
        c.cores && t("system:hardware.cpu.cores", { count: c.cores }),
        c.threads && t("system:hardware.cpu.threads", { count: c.threads }),
    ]
        .filter(Boolean)
        .join(t("system:shared.listComma")) || undefined;

const ARRAY_KIND: Record<string, string> = { md: "RAID", btrfs: "Btrfs", zfs: "ZFS" };
export const arrayKind = (a: DiskArray) => words(ARRAY_KIND[a.kind] ?? a.kind, a.level && `(${a.level})`);

export const degrees = (h?: DiskHealth) => (h?.temperature_c === undefined ? undefined : t("hardware:health.degrees", { n: h.temperature_c }));

/** Why SMART says nothing about a disk, in a few words and in a sentence. */
export const missing = ({ missing: reason }: DiskHealth) =>
    reason
        ? {
              short: word("hardware:missing.short", reason, t("hardware:health.notKnown")),
              why: word("hardware:missing.why", reason, t("hardware:missing.other", { reason })),
          }
        : undefined;

/** The reasons that someone can do something about on the host, with the number of disks. */
const FIXABLE = ["not_installed", "too_old", "needs_root", "old_plugin"] as const;
export function smartGaps(disks: readonly HardwarePart[]) {
    return FIXABLE.map((reason) => ({
        reason,
        disks: disks.filter((p) => p.disk?.health?.missing === reason).length,
    })).filter((g) => g.disks > 0);
}

const INSTALL: readonly [RegExp, string][] = [
    [/debian|ubuntu|mint|raspbian/i, "apt install smartmontools"],
    [/fedora|red hat|rhel|centos|rocky|alma|oracle|amazon/i, "dnf install smartmontools"],
    [/suse/i, "zypper install smartmontools"],
    [/alpine/i, "apk add smartmontools"],
    [/arch|manjaro/i, "pacman -S smartmontools"],
];
/** How to install smartctl, for a distribution that is known. */
export const installSmartctl = (distribution = "") => INSTALL.find(([name]) => name.test(distribution))?.[1];

/** The counters of a disk that have a meaning, with their growth. */
const COUNTERS = ["pending_sectors", "uncorrectable_sectors", "reallocated_sectors", "media_errors", "cable_errors"] as const;
export function counters(h: DiskHealth) {
    return COUNTERS.flatMap((key) => {
        const n = h[key];
        if (n === undefined) return [];
        const from = h.grew?.find((g) => g.counter === key)?.from;
        return [{ label: t(`hardware:health.counter.${key}`), value: from === undefined ? `${n}` : t("hardware:health.grew", { n, from }) }];
    });
}

/** The weaknesses that this processor has, those that are open first. */
export function weaknesses(c: HostCPU) {
    const open = (state: string) => state.startsWith("Vulnerable");
    return (c.vulnerabilities ?? [])
        .filter((v) => v.state !== "Not affected")
        .toSorted((a, b) => Number(open(b.state)) - Number(open(a.state)))
        .map((v) => ({ ...v, open: open(v.state) }));
}

/** The forms of a case in the SMBIOS specification that say something. */
const CHASSIS = {
    3: "desktop", 4: "desktop", 6: "tower", 7: "tower", 8: "portable", 9: "laptop", 10: "notebook", 13: "allInOne",
    17: "server", 23: "rack", 28: "blade", 29: "bladeEnclosure", 30: "tablet", 31: "convertible", 35: "mini",
} as const;
export const chassis = (type?: number) =>
    type && type in CHASSIS ? t(`system:hardware.chassis.${CHASSIS[type as keyof typeof CHASSIS]}`) : undefined;

/** What the bits of /proc/sys/kernel/tainted mean. */
const TAINTS = [
    "proprietary", "forced", "wrongHardware", "unloadedByForce", "machineCheck", "badMemory", "byProgram", "oops", "acpiTable",
    "warning", "staging", "firmware", "outOfTree", "unsigned", "hung", "livePatch", "distribution",
] as const;
// Shifting would lose the bits above 31.
export const taints = (bits = 0) =>
    TAINTS.filter((_, i) => Math.floor(bits / 2 ** i) % 2 === 1).map((why) => t(`system:hardware.taints.${why}`));

/** A device on a bus, whichever it is. */
export interface Device {
    bus: "PCI" | "USB";
    address: string;
    name: string;
    class?: string;
    driver?: string;
    ids: string;
    pci?: PCIDevice;
    usb?: USBDevice;
}

export function toDevice({ pci, usb }: HardwarePart): Device {
    if (pci) {
        const ids = `${pci.vendor_id ?? "?"}:${pci.device_id ?? "?"}`;
        // Without pci.ids on the host there are only numbers.
        return {
            bus: "PCI", address: pci.address, name: words(pci.vendor, pci.device) ?? ids, class: pci.class_name ?? pci.class, driver: pci.driver, ids, pci,
        };
    }
    const u = usb ?? { address: "" };
    const ids = `${u.vendor_id ?? "?"}:${u.product_id ?? "?"}`;
    return { bus: "USB", address: u.address, name: words(u.vendor, u.product) ?? ids, ids, usb };
}
