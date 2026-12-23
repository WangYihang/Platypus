import { auditAPI } from "./audits";
import type { Severity } from "./hosts";

// The hardware, kernel modules and boot state of a host (#449), as in
// internal/hardware. A value that is not known is left out. Serial numbers,
// UUIDs, module parameters and the kernel command line may be masked.

export interface HostBoot {
    boot_id?: string;
    booted_at_unix?: number;
    kernel?: string;
    command_line?: string;
    // The bits of /proc/sys/kernel/tainted.
    taint?: number;
    oom_kills?: number;
    installed_kernels?: string[];
    reboot_required_unix?: number;
    crash_dumps?: { path: string; mtime_unix?: number }[];
}

export interface HostCPU {
    model?: string;
    vendor?: string;
    sockets?: number;
    cores?: number;
    threads?: number;
    microcode?: string;
    vulnerabilities?: { name: string; state: string }[];
}

export interface HostMemory {
    total_bytes?: number;
    swap_bytes?: number;
    // Whether the kernel counts memory errors; else their numbers say nothing.
    errors_counted?: boolean;
    corrected_errors?: number;
    uncorrected_errors?: number;
}

export interface NUMANode {
    id: number;
    cpus?: string;
    total_bytes?: number;
}

export interface MemoryModule {
    locator?: string;
    bank?: string;
    // 0 for an empty slot.
    size_bytes: number;
    kind?: string;
    speed_mts?: number;
    manufacturer?: string;
    part_number?: string;
    serial?: string;
}

export interface HostSystem {
    vendor?: string;
    product?: string;
    version?: string;
    serial?: string;
    uuid?: string;
    board_vendor?: string;
    board?: string;
    board_version?: string;
    board_serial?: string;
    chassis_type?: number;
    chassis_serial?: string;
    bios_vendor?: string;
    bios_version?: string;
    bios_date?: string;
}

export interface PCIDevice {
    address: string;
    class?: string;
    class_name?: string;
    vendor_id?: string;
    device_id?: string;
    subsystem_id?: string;
    // Missing when the host has no pci.ids.
    vendor?: string;
    device?: string;
    driver?: string;
}

export interface USBDevice {
    address: string;
    vendor_id?: string;
    product_id?: string;
    vendor?: string;
    product?: string;
    serial?: string;
    speed_mbps?: string;
}

export interface BlockDevice {
    name: string;
    kind: string;
    mapped_name?: string;
    vendor?: string;
    model?: string;
    serial?: string;
    size_bytes?: number;
    removable?: boolean;
    read_only?: boolean;
    rotational?: boolean;
    state?: string;
    raid_level?: string;
    raid_missing?: number;
    partitions?: { name: string; size_bytes?: number }[];
    // Of kind disk only.
    health?: DiskHealth;
}

// What a disk says about itself. A counter that it does not have is left out.
export interface DiskHealth {
    // Why it was not asked or did not answer, such as standby.
    missing?: string;
    // The words of smartctl for no_answer.
    detail?: string;
    // Set for values of an earlier collection.
    read_at_unix?: number;
    // Its own judgement.
    passed?: boolean;
    temperature_c?: number;
    temperature_limit_c?: number;
    too_hot?: boolean;
    power_on_hours?: number;
    wear_percent?: number;
    spare_percent?: number;
    spare_limit_percent?: number;
    critical_warning?: number;
    media_errors?: number;
    reallocated_sectors?: number;
    pending_sectors?: number;
    uncorrectable_sectors?: number;
    cable_errors?: number;
    attributes?: { id?: number; name: string; value: string }[];
    // Counters that grew in the last 7 days.
    grew?: { counter: string; from: number; at_unix: number }[];
}

// Several disks as one.
export interface DiskArray {
    name: string;
    // md, btrfs or zfs.
    kind: string;
    uuid?: string;
    level?: string;
    state?: string;
    // Not known for ZFS.
    devices?: number;
    missing?: number;
    members?: { name: string; state?: string; errors?: number }[];
    // resync, recover, reshape, check or repair.
    action?: string;
    progress_percent?: number;
    mismatches?: number;
}

export interface KernelModule {
    name: string;
    size_bytes?: number;
    used_by?: string[];
    // Letters of the kernel: P proprietary, O out of tree, E unsigned.
    taints?: string;
    // A withheld value never left the host.
    parameters?: { name: string; value?: string; withheld?: boolean }[];
    truncated?: boolean;
}

export type HardwareType = "boot" | "cpu" | "dimm" | "memory" | "node" | "system" | "pci" | "usb" | "array" | "disk" | "module";

/** A part of a host: the field named by its type is set. */
export interface HardwarePart {
    type: HardwareType;
    boot?: HostBoot;
    cpu?: HostCPU;
    dimm?: MemoryModule;
    memory?: HostMemory;
    node?: NUMANode;
    system?: HostSystem;
    pci?: PCIDevice;
    usb?: USBDevice;
    array?: DiskArray;
    disk?: BlockDevice;
    module?: KernelModule;
    flags?: { flag: string; severity: Severity }[];
}

export const hostHardware = auditAPI<HardwarePart>("hardware", "items");
