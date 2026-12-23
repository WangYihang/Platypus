import type { HardwarePart, HostCPU, PCIDevice, USBDevice } from "@/lib/api";
import { t, type TextKey } from "@/i18n";

// The rules about kernel modules and disks in internal/hardware/rules.go: the
// rows of their tables have these flags.
export const MODULE_FLAGS: Record<string, TextKey> = { module_unsigned: "system:hardware.flags.unsigned" };
export const DISK_FLAGS: Record<string, TextKey> = {
    raid_degraded: "system:hardware.flags.diskMissing",
    disk_offline: "system:hardware.flags.offline",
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
