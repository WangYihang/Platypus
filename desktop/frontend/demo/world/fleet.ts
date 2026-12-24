import { baseFiles, baseServices } from "./base";
import { clock } from "./clock";
import { type Facts, Host, type Place, type System } from "./host";
import { plantFirewall } from "./firewall";
import { waitsForRestart } from "./packages";
import { ROLES, mountPoint } from "./roles";
import { plantSources } from "./sources";
import { plant, withMeta } from "./spec";
import { remember } from "./remember";
import { CI_LOST, RAID, RESTARTED_WEB_02 } from "./story";
import { GB, MB } from "./time";
import type { Disk } from "./tree";

const FRANKFURT: Place = { city: "Frankfurt am Main", province: "Hesse", country: "Germany", code: "DE", lat: 50.11, lon: 8.68, timezone: "Europe/Berlin" };
const AMSTERDAM: Place = { city: "Amsterdam", province: "North Holland", country: "Netherlands", code: "NL", lat: 52.37, lon: 4.9, timezone: "Europe/Amsterdam" };
const SINGAPORE: Place = { city: "Singapore", province: "Singapore", country: "Singapore", code: "SG", lat: 1.35, lon: 103.82, timezone: "Asia/Singapore" };
const SAO_PAULO: Place = { city: "São Paulo", province: "São Paulo", country: "Brazil", code: "BR", lat: -23.55, lon: -46.63, timezone: "America/Sao_Paulo" };

// The versions belong together: each kernel is one that its distribution had for this release.
const UBUNTU: System = { platform: "ubuntu", family: "debian", version: "24.04", name: "Ubuntu 24.04.4 LTS", kernel: "6.8.0-155-generic", arch: "amd64" };
const DEBIAN: System = { platform: "debian", family: "debian", version: "12.15", name: "Debian GNU/Linux 12 (bookworm)", kernel: "6.1.0-58-amd64", arch: "amd64" };
const DEBIAN_ARM: System = { ...DEBIAN, kernel: "6.1.0-58-arm64", arch: "arm64" };
const RASPBERRY: System = { ...DEBIAN_ARM, kernel: "6.12.25+rpt-rpi-v8" };
const ROCKY: System = { platform: "rocky", family: "rhel", version: "9.9", name: "Rocky Linux 9.9 (Blue Onyx)", kernel: "5.14.0-741.35.1.el9_9.x86_64", arch: "amd64" };

type Row = Omit<Facts, "memory" | "bootedAt" | "installedAt"> & {
    memoryGB: number;
    /** So many days before today, and at which time of the place. */
    installed: [days: number, time: string];
    booted: [days: number, time: string] | number;
    /** The size of / in GB, and a second disk with its mount point, size and daily growth. */
    rootGB: number;
    data?: [mountpoint: string, gb: number, dailyGB: number];
};

const FLEET: Row[] = [
    { name: "web-01", role: "web", env: "prod", system: UBUNTU, place: FRANKFURT, ip: "192.0.2.11", cores: 4, memoryGB: 8, latency: 11, installed: [402, "10:21:09"], booted: [38, "05:12:44"], rootGB: 60 },
    { name: "web-02", role: "web", env: "prod", system: UBUNTU, place: FRANKFURT, ip: "192.0.2.12", cores: 4, memoryGB: 8, latency: 12, installed: [402, "11:47:53"], booted: RESTARTED_WEB_02, rootGB: 60 },
    { name: "api-01", role: "api", env: "prod", system: UBUNTU, place: FRANKFURT, ip: "192.0.2.21", cores: 8, memoryGB: 16, latency: 11, installed: [395, "14:03:31"], booted: [24, "05:31:07"], rootGB: 80 },
    { name: "db-01", role: "db", env: "prod", system: DEBIAN, place: FRANKFURT, ip: "192.0.2.31", cores: 8, memoryGB: 32, latency: 10, installed: [610, "09:38:16"], booted: [116, "04:47:20"], rootGB: 40, data: ["/var/lib/postgresql", 250, 0.6] },
    { name: "db-02", role: "db", env: "prod", system: DEBIAN, place: AMSTERDAM, ip: "198.51.100.31", cores: 8, memoryGB: 32, latency: 18, installed: [588, "13:55:02"], booted: [93, "21:26:35"], rootGB: 40, data: ["/var/lib/postgresql", 465, 0.6], hardware: { vendor: "Example Computers", model: "Rack Server 1U", cpu: "Intel(R) Xeon(R) E-2334 CPU @ 3.40GHz" } },
    { name: "cache-01", role: "cache", env: "prod", system: DEBIAN, place: FRANKFURT, ip: "192.0.2.41", cores: 2, memoryGB: 16, latency: 11, installed: [377, "15:19:48"], booted: [116, "05:02:51"], rootGB: 40 },
    { name: "queue-01", role: "queue", env: "prod", system: DEBIAN, place: FRANKFURT, ip: "192.0.2.42", cores: 4, memoryGB: 8, latency: 12, installed: [377, "16:42:10"], booted: [61, "05:22:13"], rootGB: 40 },
    { name: "files-01", role: "files", env: "office", system: DEBIAN, place: AMSTERDAM, ip: "198.51.100.26", cores: 4, memoryGB: 8, latency: 19, installed: [633, "10:08:27"], booted: [74, "19:44:58"], rootGB: 40, data: ["/srv", 500, 0.9] },
    { name: "mail-01", role: "mail", env: "office", system: ROCKY, place: AMSTERDAM, ip: "198.51.100.45", cores: 2, memoryGB: 4, latency: 18, installed: [521, "11:30:39"], booted: [52, "20:15:19"], rootGB: 60 },
    { name: "metrics-01", role: "metrics", env: "ops", system: UBUNTU, place: FRANKFURT, ip: "192.0.2.87", cores: 4, memoryGB: 8, latency: 13, installed: [288, "09:57:44"], booted: [31, "05:40:26"], rootGB: 120 },
    { name: "ci-01", role: "ci", env: "dev", system: UBUNTU, place: AMSTERDAM, ip: "198.51.100.63", cores: 8, memoryGB: 16, latency: 0, installed: [241, "12:34:05"], booted: [12, "18:07:33"], rootGB: 80, offlineSince: CI_LOST },
    { name: "edge-01", role: "edge", env: "prod", system: DEBIAN_ARM, place: SINGAPORE, ip: "203.0.113.14", cores: 2, memoryGB: 4, latency: 168, installed: [199, "17:26:58"], booted: [44, "04:09:12"], rootGB: 30 },
    { name: "pi-store", role: "pickup", env: "store", system: RASPBERRY, place: SAO_PAULO, ip: "192.168.1.40", publicIP: "203.0.113.208", cores: 4, memoryGB: 4, latency: 207, installed: [133, "15:48:21"], booted: [19, "08:02:47"], rootGB: 29, hardware: { vendor: "Raspberry Pi", model: "Raspberry Pi 4 Model B Rev 1.5", cpu: "Cortex-A72" } },
];

function disksOf({ rootGB, data, hardware }: Row): Disk[] {
    const disk = (mountpoint: string, device: string, fstype: string, gb: number, dailyGB: number): Disk => ({
        mountpoint, device, fstype, total: gb * GB, dailyGrowth: dailyGB * GB, changes: [],
    });
    const [first, second] = !hardware ? ["/dev/vda1", "/dev/vdb1"] : data ? ["/dev/sda2", RAID] : ["/dev/mmcblk0p2", ""];
    const root = disk("/", first!, "ext4", rootGB, (12 * MB) / GB);
    return data ? [root, disk(data[0], second!, "xfs", data[1], data[2])] : [root];
}

function build(row: Row, index: number): Host {
    const { memoryGB, installed, booted, place } = row;
    const facts: Facts = {
        ...row,
        memory: Math.round((memoryGB * (0.968 + 0.004 * (index % 3)) * GB) / 4096) * 4096,
        installedAt: clock(...installed, place.timezone),
        bootedAt: typeof booted === "number" ? booted : clock(...booted, place.timezone),
    };
    const host = new Host(facts, disksOf(row), index + 1);
    baseFiles(host);
    for (const disk of host.files.disks.slice(1)) mountPoint(host, disk.mountpoint);
    baseServices(host);
    ROLES[row.role]!(host);
    plantSources(host);
    plantFirewall(host);
    if (waitsForRestart(host)) plant(host.files, "/run", { "reboot-required": withMeta({ at: clock(9, "06:21:00", "UTC") + index * 197 }, "*** System restart required ***\n") });
    remember(host);
    return host;
}

/** The hosts of the demo, as new each time. */
export const newFleet = (): Host[] => FLEET.map(build);
