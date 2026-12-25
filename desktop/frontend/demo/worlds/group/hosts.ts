import type { HostRow } from "../../world/contract";
import { ANOLIS } from "../../world/distributions/anolis";
import { DEBIAN, DEBIAN_ARM } from "../../world/distributions/debian";
import { OPENCLOUDOS } from "../../world/distributions/opencloudos";
import { OPENEULER } from "../../world/distributions/openeuler";
import { ROCKY } from "../../world/distributions/rocky";
import { UBUNTU } from "../../world/distributions/ubuntu";
import type { Place } from "../../world/host";
import { MACOS } from "../../world/systems/darwin";
import { WINDOWS, WINDOWS_PATCHED } from "../../world/systems/windows";
import { DEPLOYED, DEPLOYED_API, DISK_FAILED, LINE_02_STARTED, LINE_LOST, NEW_VERSION, OLD_VERSION, PASSWORDS_ALLOWED, RESTARTED_WEB_02 } from "./events";

const place = (city: string, province: string, lat: number, lon: number): Place => ({ city, province, country: "China", code: "CN", lat, lon, timezone: "Asia/Shanghai" });
const HEFEI = place("Hefei", "Anhui", 31.82, 117.23);
const WUHU = place("Wuhu", "Anhui", 31.35, 118.43);
const XUANCHENG = place("Xuancheng", "Anhui", 30.94, 118.76);
const SHANGHAI = place("Shanghai", "Shanghai", 31.23, 121.47);

/** The computers of the workshop, before and after the updates of this month: only Server 2022 is tested. */
const [WORKSHOP, WORKSHOP_PATCHED] = [WINDOWS, WINDOWS_PATCHED];

const PC = { vendor: "Example Industrial", model: "Industrial PC 4U", cpu: "Intel(R) Core(TM) i5-12500 CPU @ 3.00GHz" };
/** Those inside go out through the router of their site. */
const behind = (publicIP: string, rows: HostRow[]): HostRow[] => rows.map((row) => ({ publicIP, ...row }));

/** 集团信息中心 */
export const CENTRE = behind("203.0.113.34", [
    { name: "oa-01", role: "oa", env: "prod", hardened: true, system: OPENEULER, place: HEFEI, ip: "10.10.1.11", cores: 8, memoryGB: 32, latency: 1, installed: [437, "10:16:42"], booted: [58, "21:34:07"], rootGB: 100, data: ["/data", 1000, 0.7], updatesByHand: true, mds: { accepted: "仅运行本集团程序，宿主机微码由虚拟化平台统一更新。" } },
    { name: "fin-app-01", role: "finance", env: "prod", hardened: true, system: OPENEULER, place: HEFEI, ip: "10.10.1.21", cores: 8, memoryGB: 16, latency: 1, installed: [421, "14:52:18"], booted: [58, "21:51:33"], rootGB: 100, updatesByHand: true },
    { name: "fin-db-01", role: "findb", env: "prod", hardened: true, system: OPENEULER, place: HEFEI, ip: "10.10.1.31", cores: 16, memoryGB: 64, latency: 1, installed: [428, "09:41:55"], booted: [121, "20:18:26"], rootGB: 80, data: ["/var/lib/pgsql", 465, 0.5], hardware: { vendor: "Example Computers", model: "Rack Server 1U", cpu: "Intel(R) Xeon(R) Silver 4309Y CPU @ 2.80GHz", rack: true, diskFailed: DISK_FAILED }, updatesByHand: true },
    { name: "backup-01", role: "backup", env: "ops", hardened: true, system: ROCKY, place: HEFEI, ip: "10.10.1.41", cores: 4, memoryGB: 8, latency: 1, installed: [509, "16:27:03"], booted: [86, "20:44:51"], rootGB: 60, data: ["/srv", 2000, 1.1], updatesByHand: true },
    { name: "jump-01", role: "jump", env: "ops", system: DEBIAN, place: HEFEI, ip: "10.10.1.9", publicIP: "203.0.113.30", cores: 2, memoryGB: 4, latency: 2, installed: [366, "11:08:37"], booted: [47, "20:06:12"], rootGB: 40, passwordsSince: PASSWORDS_ALLOWED },
    { name: "ad-01", role: "domain", env: "prod", system: WINDOWS, place: HEFEI, ip: "10.10.1.5", cores: 4, memoryGB: 16, latency: 1, installed: [612, "15:33:29"], booted: [29, "21:12:44"], rootGB: 200 },
]);

/** 生产基地 */
export const PLANT = behind("203.0.113.38", [
    { name: "mes-01", role: "mes", env: "prod", hardened: true, system: ANOLIS, place: WUHU, ip: "10.20.1.11", cores: 8, memoryGB: 32, latency: 5, installed: [533, "09:22:14"], booted: [81, "13:07:39"], rootGB: 100, data: ["/var/lib/pgsql", 500, 0.8], updatesByHand: true },
    { name: "files-01", role: "files", env: "prod", system: ANOLIS, place: WUHU, ip: "10.20.1.21", cores: 4, memoryGB: 8, latency: 5, installed: [547, "10:49:51"], booted: [81, "13:31:05"], rootGB: 60, data: ["/srv", 500, 0.9], updatesByHand: true, mds: {} },
    { name: "line-01", role: "line", env: "workshop", system: WORKSHOP, place: WUHU, ip: "10.20.8.11", cores: 4, memoryGB: 8, latency: 6, installed: [318, "13:44:20"], booted: [34, "12:21:58"], rootGB: 200, hardware: PC },
    { name: "line-02", role: "line", env: "workshop", system: WORKSHOP_PATCHED, patched: true, autologon: "operator", place: WUHU, ip: "10.20.8.12", cores: 4, memoryGB: 8, latency: 6, installed: [311, "15:09:46"], booted: LINE_02_STARTED, rootGB: 200, hardware: PC },
    { name: "qc-01", role: "quality", env: "workshop", system: WORKSHOP, smb1: true, place: WUHU, ip: "10.20.8.21", cores: 4, memoryGB: 16, latency: 6, installed: [276, "10:37:12"], booted: [34, "12:48:16"], rootGB: 200, hardware: PC },
    { name: "gw-xc", role: "gateway", env: "workshop", system: DEBIAN_ARM, place: XUANCHENG, ip: "192.168.10.2", publicIP: "203.0.113.208", cores: 4, memoryGB: 4, latency: 0, installed: [163, "14:25:31"], booted: [26, "08:14:09"], rootGB: 58, hardware: { vendor: "Example Industrial", model: "Edge Gateway 200", cpu: "Cortex-A72" }, offlineSince: LINE_LOST },
]);

/** 电商业务 */
export const COMMERCE: HostRow[] = [
    { name: "web-01", role: "web", env: "prod", hardened: true, system: OPENCLOUDOS, place: SHANGHAI, ip: "198.51.100.11", cores: 4, memoryGB: 8, latency: 12, installed: [288, "10:31:27"], booted: [41, "03:22:50"], rootGB: 60, updatesByHand: true, deployed: { at: DEPLOYED, containers: ["mall"], from: OLD_VERSION, to: NEW_VERSION } },
    { name: "web-02", role: "web", env: "prod", hardened: true, system: OPENCLOUDOS, place: SHANGHAI, ip: "198.51.100.12", cores: 4, memoryGB: 8, latency: 12, installed: [288, "11:02:09"], booted: RESTARTED_WEB_02, rootGB: 60, updatesByHand: true },
    { name: "api-01", role: "api", env: "prod", hardened: true, system: UBUNTU, place: SHANGHAI, ip: "198.51.100.21", cores: 8, memoryGB: 16, latency: 12, installed: [284, "14:18:54"], booted: [27, "03:40:13"], rootGB: 80, deployed: { at: DEPLOYED_API, containers: ["orders", "stock", "worker"], from: OLD_VERSION, to: NEW_VERSION } },
    { name: "db-01", role: "db", env: "prod", hardened: true, system: DEBIAN, place: SHANGHAI, ip: "198.51.100.31", cores: 8, memoryGB: 32, latency: 11, installed: [290, "09:56:40"], booted: [64, "03:05:28"], rootGB: 40, data: ["/var/lib/postgresql", 250, 0.6] },
    { name: "edge-01", role: "edge", env: "prod", hardened: true, system: DEBIAN, place: SHANGHAI, ip: "203.0.113.14", cores: 2, memoryGB: 4, latency: 11, installed: [287, "16:43:35"], booted: [39, "04:11:02"], rootGB: 30 },
    { name: "mac-design", role: "pictures", env: "office", system: MACOS, place: HEFEI, ip: "10.10.2.58", publicIP: "203.0.113.34", cores: 10, memoryGB: 24, latency: 2, installed: [152, "09:47:22"], booted: [13, "08:36:15"], rootGB: 460, hardware: { vendor: "Apple Inc.", model: "Mac16,10", cpu: "Apple M4" } },
];
