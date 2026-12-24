import { baseFiles, baseServices } from "./base";
import { type Facts, Host, type Place, type System } from "./host";
import { ROLES, mountPoint } from "./roles";
import { DAY, GB, HOUR, MB, ago } from "./time";
import type { Disk } from "./tree";

const FRANKFURT: Place = { city: "Frankfurt am Main", province: "Hesse", country: "Germany", code: "DE", lat: 50.11, lon: 8.68, timezone: "Europe/Berlin" };
const AMSTERDAM: Place = { city: "Amsterdam", province: "North Holland", country: "Netherlands", code: "NL", lat: 52.37, lon: 4.9, timezone: "Europe/Amsterdam" };
const SINGAPORE: Place = { city: "Singapore", province: "Singapore", country: "Singapore", code: "SG", lat: 1.35, lon: 103.82, timezone: "Asia/Singapore" };
const SAO_PAULO: Place = { city: "São Paulo", province: "São Paulo", country: "Brazil", code: "BR", lat: -23.55, lon: -46.63, timezone: "America/Sao_Paulo" };

const UBUNTU: System = { platform: "ubuntu", family: "debian", version: "24.04", name: "Ubuntu 24.04.3 LTS", kernel: "6.8.0-51-generic", arch: "amd64" };
const DEBIAN: System = { platform: "debian", family: "debian", version: "12", name: "Debian GNU/Linux 12 (bookworm)", kernel: "6.1.0-28-amd64", arch: "amd64" };
const DEBIAN_ARM: System = { ...DEBIAN, kernel: "6.1.0-28-arm64", arch: "arm64" };

type Row = Omit<Facts, "memory" | "bootedAt"> & {
    memoryGB: number;
    upDays: number;
    /** The size of / in GB, and a second disk with its mount point, size and daily growth. */
    rootGB: number;
    data?: [mountpoint: string, gb: number, dailyGB: number];
};

const FLEET: Row[] = [
    { name: "web-01", role: "web", env: "prod", system: UBUNTU, place: FRANKFURT, ip: "192.0.2.11", cores: 4, memoryGB: 8, latency: 11, upDays: 41, rootGB: 60 },
    { name: "web-02", role: "web", env: "prod", system: UBUNTU, place: FRANKFURT, ip: "192.0.2.12", cores: 4, memoryGB: 8, latency: 12, upDays: 41, rootGB: 60 },
    { name: "api-01", role: "api", env: "prod", system: UBUNTU, place: FRANKFURT, ip: "192.0.2.21", cores: 8, memoryGB: 16, latency: 11, upDays: 27, rootGB: 80 },
    { name: "db-01", role: "db", env: "prod", system: DEBIAN, place: FRANKFURT, ip: "192.0.2.31", cores: 8, memoryGB: 32, latency: 10, upDays: 118, rootGB: 40, data: ["/var/lib/postgresql", 250, 0.6] },
    { name: "db-02", role: "db", env: "prod", system: DEBIAN, place: AMSTERDAM, ip: "198.51.100.31", cores: 8, memoryGB: 32, latency: 18, upDays: 96, rootGB: 40, data: ["/var/lib/postgresql", 250, 0.6] },
    { name: "cache-01", role: "cache", env: "prod", system: DEBIAN, place: FRANKFURT, ip: "192.0.2.41", cores: 2, memoryGB: 16, latency: 11, upDays: 118, rootGB: 40 },
    { name: "queue-01", role: "queue", env: "prod", system: DEBIAN, place: FRANKFURT, ip: "192.0.2.42", cores: 4, memoryGB: 8, latency: 12, upDays: 63, rootGB: 40 },
    { name: "files-01", role: "files", env: "office", system: DEBIAN, place: AMSTERDAM, ip: "198.51.100.26", cores: 4, memoryGB: 8, latency: 19, upDays: 63, rootGB: 40, data: ["/srv", 500, 0.9] },
    { name: "mail-01", role: "mail", env: "office", system: DEBIAN, place: AMSTERDAM, ip: "198.51.100.45", cores: 2, memoryGB: 4, latency: 18, upDays: 63, rootGB: 60 },
    { name: "metrics-01", role: "metrics", env: "ops", system: UBUNTU, place: FRANKFURT, ip: "192.0.2.87", cores: 4, memoryGB: 8, latency: 12, upDays: 27, rootGB: 120 },
    { name: "ci-01", role: "ci", env: "dev", system: UBUNTU, place: AMSTERDAM, ip: "198.51.100.63", cores: 8, memoryGB: 16, latency: 0, upDays: 12, rootGB: 80, offlineSince: 3 * HOUR },
    { name: "edge-01", role: "edge", env: "prod", system: DEBIAN_ARM, place: SINGAPORE, ip: "203.0.113.14", cores: 2, memoryGB: 4, latency: 168, upDays: 33, rootGB: 30 },
    { name: "edge-02", role: "edge", env: "prod", system: DEBIAN_ARM, place: SAO_PAULO, ip: "203.0.113.208", cores: 2, memoryGB: 4, latency: 203, upDays: 33, rootGB: 30 },
];

function disksOf({ rootGB, data }: Row): Disk[] {
    const disk = (mountpoint: string, device: string, fstype: string, gb: number, dailyGB: number): Disk => ({
        mountpoint, device, fstype, total: gb * GB, dailyGrowth: dailyGB * GB, changes: [],
    });
    const root = disk("/", "/dev/vda1", "ext4", rootGB, (12 * MB) / GB);
    return data ? [root, disk(data[0], "/dev/vdb1", "xfs", data[1], data[2])] : [root];
}

function build(row: Row, index: number): Host {
    const { memoryGB, upDays, offlineSince } = row;
    const facts: Facts = {
        ...row,
        memory: memoryGB * GB * 0.97,
        bootedAt: ago(upDays * DAY + 5 * HOUR),
        offlineSince: offlineSince && ago(offlineSince),
    };
    const host = new Host(facts, disksOf(row), index + 1);
    baseFiles(host);
    for (const disk of host.files.disks.slice(1)) mountPoint(host, disk.mountpoint);
    baseServices(host);
    ROLES[row.role]!(host);
    host.journal.sort((a, b) => a.at - b.at);
    return host;
}

/** The hosts of the demo, as new each time. */
export const newFleet = (): Host[] => FLEET.map(build);
