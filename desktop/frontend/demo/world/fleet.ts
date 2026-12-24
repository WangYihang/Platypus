import { baseFiles, baseServices } from "./base";
import { clock } from "./clock";
import type { HostRow, ProjectData } from "./contract";
import { world } from "./current";
import { newDir } from "./files";
import { type Facts, Host } from "./host";
import { plantFirewall } from "./firewall";
import { waitsForRestart } from "./packages";
import { plantSources } from "./sources";
import { asText } from "./live";
import { plant, withMeta } from "./spec";
import { remember } from "./remember";
import { GB, MB } from "./time";
import type { Disk } from "./tree";

/** Two disks as one. */
export const RAID = "/dev/md0";

function disksOf({ rootGB, data, hardware }: HostRow): Disk[] {
    const disk = (mountpoint: string, device: string, fstype: string, gb: number, dailyGB: number): Disk => ({
        mountpoint, device, fstype, total: gb * GB, dailyGrowth: dailyGB * GB, changes: [],
    });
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
    baseFiles(host);
    for (const disk of host.files.disks.slice(1)) host.files.put(disk.mountpoint, newDir(facts.bootedAt));
    baseServices(host);
    role.build(host);
    plantSources(host);
    plantFirewall(host);
    if (waitsForRestart(host)) plant(host.files, "/run", { "reboot-required": withMeta({ at: clock(9, "06:21:00", "UTC") + index * 197 }, "*** System restart required ***\n") });
    remember(host);
    plant(host.files, host.syslog, withMeta({ days: 0 }, host.journal.filter((l) => l.unit !== host.sshd).slice(-60).map((l) => asText(host, l)).join("")));
    return host;
}
