import { auditAPI } from "./audits";
import type * as api from "./schema.gen";

// The hardware, kernel modules and boot state of a host (#449), as in
// internal/hostfacts/hardware. A value that is not known is left out. Serial numbers,
// UUIDs, module parameters and the kernel command line may be masked.

export type HostBoot = api.Boot;

export type HostCPU = api.CPU;

export type HostMemory = api.Memory;

export type NUMANode = api.Node;

export type MemoryModule = api.DIMM;

export type HostSystem = api.System;

export type PCIDevice = api.PCI;

export type USBDevice = api.USB;

export type BlockDevice = api.Disk;

/** What a disk says about itself. A counter that it does not have is left out. */
export type DiskHealth = api.Health;

/** Several disks as one. */
export type DiskArray = api.Array;

export type KernelModule = api.Module;

export type HardwareType = api.Part["type"];

/** A part of a host: the field named by its type is set. */
export type HardwarePart = api.Part;

export const hostHardware = auditAPI<HardwarePart>("hardware", "items");
