import { t, word } from "@/i18n";
import type { DiskArray, DiskHealth, HardwarePart, HostCPU, PCIDevice, USBDevice } from "@/lib/api";

// The rules about kernel modules and disks in internal/hardware/rules.go: the
// rows of their tables have these flags.
export const MODULE_FLAGS: Record<string, string> = { module_unsigned: "No valid signature" };
const DISK_FLAGS: Record<string, string> = { raid_degraded: "Disk missing", disk_offline: "Offline" };
const HEALTH_FLAGS = [
    "disk_hot", "disk_failing", "disk_unreadable_sectors", "disk_media_errors", "disk_reallocated_sectors", "disk_worn", "disk_cable_errors",
] as const;
export const diskFlags = (): Record<string, string> => ({
    ...DISK_FLAGS,
    ...Object.fromEntries(HEALTH_FLAGS.map((f) => [f, t(`hardware:disk.flag.${f}`)])),
});
export const arrayFlags = (): Record<string, string> => ({
    raid_degraded: t("hardware:array.flag.raid_degraded"),
    pool_degraded: t("hardware:array.flag.pool_degraded"),
    raid_rebuilding: t("hardware:array.flag.raid_rebuilding"),
});

/** Joins what is known. */
export const words = (...parts: (string | number | undefined)[]) => parts.filter(Boolean).join(" ") || undefined;

const count = (n: number | undefined, one: string, many: string) => (n ? `${n} ${n === 1 ? one : many}` : undefined);

export const processors = (c: HostCPU) =>
    [count(c.sockets, "socket", "sockets"), count(c.cores, "core", "cores"), count(c.threads, "thread", "threads")]
        .filter(Boolean)
        .join(", ") || undefined;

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
const CHASSIS: Record<number, string> = {
    3: "Desktop", 4: "Desktop", 6: "Tower", 7: "Tower", 8: "Portable", 9: "Laptop", 10: "Notebook", 13: "All in one",
    17: "Server chassis", 23: "Rack server", 28: "Blade", 29: "Blade enclosure", 30: "Tablet", 31: "Convertible", 35: "Mini PC",
};
export const chassis = (type?: number) => (type ? CHASSIS[type] : undefined);

/** What the bits of /proc/sys/kernel/tainted mean. */
const TAINTS = [
    "a proprietary module is loaded", "a module was loaded by force", "the kernel runs on hardware it was not made for",
    "a module was unloaded by force", "the processor reported a hardware error", "memory was found in a bad state",
    "a program marked it", "the kernel had an internal error (oops)", "an ACPI table was replaced", "the kernel warned of a problem",
    "a driver in staging is loaded", "it works around a bug in the firmware", "a module from outside the kernel is loaded",
    "a module without a valid signature is loaded", "a task hung", "it was patched while running", "the distribution marked it",
];
// Shifting would lose the bits above 31.
export const taints = (bits = 0) => TAINTS.filter((_, i) => Math.floor(bits / 2 ** i) % 2 === 1);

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
