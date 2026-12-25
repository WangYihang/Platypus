import { clock } from "./clock";
import type { HostRow, ProjectData } from "./contract";
import { world } from "./current";
import { newDir } from "./files";
import { type Facts, Host, type System } from "./host";
import { remember } from "./remember";
import { BASES } from "./systems/bases";
import { GB, MB } from "./time";
import type { Disk } from "./tree";

/** Two disks as one. */
export const RAID = "/dev/md0";

const FIRST: Partial<Record<System["os"], [mountpoint: string, device: string, fstype: string]>> = { windows: ["/C:", "C:", "NTFS"], darwin: ["/", "/dev/disk3s5", "apfs"] };

function disksOf({ rootGB, data, hardware, system }: HostRow): Disk[] {
    const disk = (mountpoint: string, device: string, fstype: string, gb: number, dailyGB: number): Disk => ({
        mountpoint, device, fstype, total: gb * GB, dailyGrowth: dailyGB * GB, changes: [],
    });
    const other = FIRST[system.os];
    if (other) return [disk(...other, rootGB, 0.04)];
    const [first, second] = !hardware ? ["/dev/vda1", "/dev/vdb1"] : data ? ["/dev/sda2", RAID] : ["/dev/mmcblk0p2", ""];
    const root = disk("/", first!, "ext4", rootGB, (12 * MB) / GB);
    return data ? [root, disk(data[0], second!, "xfs", data[1], data[2])] : [root];
}

export function build(project: ProjectData, row: HostRow, index: number): Host {
    const role = world.roles[row.role]!;
    const { memoryGB, installed, booted, place } = row;
    const facts: Facts = {
        ...row,
        memory: Math.round((memoryGB * (0.968 + 0.004 * (index % 3)) * GB) / 4096) * 4096,
        installedAt: clock(...installed, place.timezone),
        bootedAt: typeof booted === "number" ? booted : clock(...booted, place.timezone),
    };
    const host = new Host(facts, disksOf(row), index + 1, role, project);
    const base = BASES[host.os];
    base.files(host);
    for (const disk of host.files.disks) if (!host.files.find(disk.mountpoint)) host.files.put(disk.mountpoint, newDir(facts.bootedAt));
    base.services(host);
    role.build(host);
    base.after?.(host, index);
    remember(host);
    base.end?.(host);
    return host;
}
