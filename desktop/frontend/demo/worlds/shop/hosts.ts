import type { HostRow } from "../../world/contract";
import type { Place, System } from "../../world/host";
import { CI_LOST, DEPLOYED, DEPLOYED_API, DISK_FAILED, NEW_VERSION, OLD_VERSION, PASSWORDS_ALLOWED, RESTARTED_WEB_02 } from "./events";

const FRANKFURT: Place = { city: "Frankfurt am Main", province: "Hesse", country: "Germany", code: "DE", lat: 50.11, lon: 8.68, timezone: "Europe/Berlin" };
const AMSTERDAM: Place = { city: "Amsterdam", province: "North Holland", country: "Netherlands", code: "NL", lat: 52.37, lon: 4.9, timezone: "Europe/Amsterdam" };
const SINGAPORE: Place = { city: "Singapore", province: "Singapore", country: "Singapore", code: "SG", lat: 1.35, lon: 103.82, timezone: "Asia/Singapore" };
const SAO_PAULO: Place = { city: "São Paulo", province: "São Paulo", country: "Brazil", code: "BR", lat: -23.55, lon: -46.63, timezone: "America/Sao_Paulo" };

// The versions belong together: each kernel is one that its distribution had for this release.
const UBUNTU: System = { os: "linux", platform: "ubuntu", family: "debian", version: "24.04", name: "Ubuntu 24.04.4 LTS", kernel: "6.8.0-155-generic", arch: "amd64" };
const DEBIAN: System = { os: "linux", platform: "debian", family: "debian", version: "12.15", name: "Debian GNU/Linux 12 (bookworm)", kernel: "6.1.0-58-amd64", arch: "amd64" };
const DEBIAN_ARM: System = { ...DEBIAN, kernel: "6.1.0-58-arm64", arch: "arm64" };
const RASPBERRY: System = { ...DEBIAN_ARM, kernel: "6.12.25+rpt-rpi-v8" };
const ROCKY: System = { os: "linux", platform: "rocky", family: "rhel", version: "9.9", name: "Rocky Linux 9.9 (Blue Onyx)", kernel: "5.14.0-741.35.1.el9_9.x86_64", arch: "amd64" };
const WINDOWS: System = { os: "windows", platform: "Microsoft Windows Server 2022 Standard", family: "Server", version: "10.0.20348.5873 Build 20348.5873", name: "Windows Server 2022 Standard", kernel: "10.0.20348.5873 Build 20348.5873", arch: "amd64" };
const MACOS: System = { os: "darwin", platform: "darwin", family: "Standalone Workstation", version: "26.7.3", name: "macOS 26.7.3", kernel: "25.6.0", arch: "arm64" };

export const HOSTS: HostRow[] = [
    { name: "web-01", role: "web", env: "prod", hardened: true, system: UBUNTU, place: FRANKFURT, ip: "192.0.2.11", cores: 4, memoryGB: 8, latency: 11, installed: [402, "10:21:09"], booted: [38, "05:12:44"], rootGB: 60, deployed: { at: DEPLOYED, containers: ["shop"], from: OLD_VERSION, to: NEW_VERSION } },
    { name: "web-02", role: "web", env: "prod", hardened: true, system: UBUNTU, place: FRANKFURT, ip: "192.0.2.12", cores: 4, memoryGB: 8, latency: 12, installed: [402, "11:47:53"], booted: RESTARTED_WEB_02, rootGB: 60 },
    { name: "api-01", role: "api", env: "prod", hardened: true, system: UBUNTU, place: FRANKFURT, ip: "192.0.2.21", cores: 8, memoryGB: 16, latency: 11, installed: [395, "14:03:31"], booted: [24, "05:31:07"], rootGB: 80, deployed: { at: DEPLOYED_API, containers: ["orders", "stock", "worker"], from: OLD_VERSION, to: NEW_VERSION } },
    { name: "db-01", role: "db", env: "prod", hardened: true, system: DEBIAN, place: FRANKFURT, ip: "192.0.2.31", cores: 8, memoryGB: 32, latency: 10, installed: [610, "09:38:16"], booted: [116, "04:47:20"], rootGB: 40, data: ["/var/lib/postgresql", 250, 0.6] },
    { name: "db-02", role: "db", env: "prod", hardened: true, system: DEBIAN, place: AMSTERDAM, ip: "198.51.100.31", cores: 8, memoryGB: 32, latency: 18, installed: [588, "13:55:02"], booted: [93, "21:26:35"], rootGB: 40, data: ["/var/lib/postgresql", 465, 0.6], hardware: { vendor: "Example Computers", model: "Rack Server 1U", cpu: "Intel(R) Xeon(R) E-2334 CPU @ 3.40GHz", rack: true, diskFailed: DISK_FAILED }, updatesByHand: true },
    { name: "files-01", role: "files", env: "office", system: DEBIAN, place: AMSTERDAM, ip: "198.51.100.26", cores: 4, memoryGB: 8, latency: 19, installed: [633, "10:08:27"], booted: [74, "19:44:58"], rootGB: 40, data: ["/srv", 500, 0.9], updatesByHand: true, mds: {} },
    { name: "mail-01", role: "mail", env: "office", system: ROCKY, place: AMSTERDAM, ip: "198.51.100.45", cores: 2, memoryGB: 4, latency: 18, installed: [521, "11:30:39"], booted: [52, "20:15:19"], rootGB: 60, updatesByHand: true, passwordsSince: PASSWORDS_ALLOWED, mds: { accepted: "Only our own programs run there. The provider updates the hypervisor." } },
    { name: "win-office", role: "accounting", env: "office", system: WINDOWS, place: AMSTERDAM, ip: "198.51.100.34", cores: 4, memoryGB: 16, latency: 20, installed: [447, "14:17:36"], booted: [36, "20:52:03"], rootGB: 200, smb1: true },
    { name: "mac-design", role: "pictures", env: "office", system: MACOS, place: AMSTERDAM, ip: "198.51.100.58", cores: 10, memoryGB: 24, latency: 21, installed: [174, "09:33:12"], booted: [16, "08:26:41"], rootGB: 460, hardware: { vendor: "Apple Inc.", model: "Mac16,10", cpu: "Apple M4" } },
    { name: "metrics-01", role: "metrics", env: "ops", system: UBUNTU, place: FRANKFURT, ip: "192.0.2.87", cores: 4, memoryGB: 8, latency: 13, installed: [288, "09:57:44"], booted: [31, "05:40:26"], rootGB: 120 },
    { name: "ci-01", role: "ci", env: "dev", system: UBUNTU, place: AMSTERDAM, ip: "198.51.100.63", cores: 8, memoryGB: 16, latency: 0, installed: [241, "12:34:05"], booted: [12, "18:07:33"], rootGB: 80, offlineSince: CI_LOST },
    { name: "edge-01", role: "edge", env: "prod", hardened: true, system: DEBIAN_ARM, place: SINGAPORE, ip: "203.0.113.14", cores: 2, memoryGB: 4, latency: 168, installed: [199, "17:26:58"], booted: [44, "04:09:12"], rootGB: 30 },
    { name: "pi-store", role: "pickup", env: "store", system: RASPBERRY, place: SAO_PAULO, ip: "192.168.1.40", publicIP: "203.0.113.208", cores: 4, memoryGB: 4, latency: 207, installed: [133, "15:48:21"], booted: [19, "08:02:47"], rootGB: 29, hardware: { vendor: "Raspberry Pi", model: "Raspberry Pi 4 Model B Rev 1.5", cpu: "Cortex-A72" }, lineFailed: true },
];
