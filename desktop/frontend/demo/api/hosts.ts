import type * as api from "@/lib/api/schema.gen";

import { baseMAC } from "../world/address";
import type { ProjectData } from "../world/contract";
import type { Host } from "../world/host";
import { outside } from "../world/paths";
import { hash, hex } from "../world/random";
import { DAY, HOUR, OPENED, iso, now } from "../world/time";
import { fleet, hostsIn, projectOf } from "../world/world";
import { USER, VERSION } from "./about";
import { actionsOn, readingSince } from "./at_work";
import { collectedAt } from "./audits";
import { placeID } from "./places";
import { preparing } from "./preparation";
import { type Call, HOST, P, type Routes, hostOf, liveHost, notFound } from "./server";

const CPU = { amd64: "Virtual CPU 2.6 GHz", arm64: "Virtual CPU (Arm) 2.8 GHz" } as Record<string, string>;

export const cpuModel = (h: Host) => h.facts.hardware?.cpu ?? CPU[h.facts.system.arch]!;
/** The processor of the server in the rack runs two threads on a core. */
export const physicalCores = (h: Host) => (h.facts.hardware?.rack ? h.facts.cores / 2 : h.facts.cores);

const publicIP = (h: Host) => h.facts.publicIP ?? h.facts.ip;
const info = (h: Host, ip = publicIP(h), { place } = h.facts): api.Info => ({ ip, version: 4, country: place.country, country_code: place.code, province: place.province, city: place.city });

const machineType = (h: Host) => (h.facts.hardware ? "physical" : "vm");

/** When its agent came: Platypus is younger than most of the hosts. */
export const joined = (h: Host) => Math.max(h.facts.installedAt + 2210, OPENED - 207 * DAY + h.seed * 1931 + Math.floor(hash(h.seed, 95) * 1900));

/** As the agents say it: on Windows it is the account of the machine. Nobody has a home below /home on a Mac, so none is named. */
const userOf = (h: Host) => ({ linux: "root", windows: `WORKGROUP\\${h.facts.name.toUpperCase()}$`, darwin: undefined })[h.os];

/** What an answer about the host and one about its system have in common. */
const system = (h: Host) => ({
    os: h.os, arch: h.facts.system.arch, hostname: h.facts.name, platform: h.facts.system.platform, platform_family: h.facts.system.family,
    platform_version: h.facts.system.version, kernel_version: h.facts.system.kernel, machine_id: hex(h.id, 32), machine_type: machineType(h),
    product_vendor: h.facts.hardware?.vendor ?? "Example Cloud", product_name: h.facts.hardware?.model ?? "Virtual Machine", num_cpu: h.facts.cores, cpu_model: cpuModel(h), boot_time_unix: h.facts.bootedAt,
    primary_ip: h.facts.ip, primary_mac: baseMAC(h), public_ip: publicIP(h), public_ipv4: publicIP(h), timezone: h.facts.place.timezone, current_user: userOf(h),
    build_version: VERSION, protocol_version: 2,
});

export function hostView(h: Host): api.HostResponse {
    const { disk, percent } = h.fullest();
    return {
        ...system(h), id: h.id, agent_id: h.agentID, project_id: h.project.id, approval_status: "approved", approval_decided_by: USER.id,
        approval_decided_at: iso(joined(h)), first_seen_at: iso(joined(h)), last_seen_at: iso(h.lastSeen()), online: h.online,
        fingerprint: hex(`${h.id} key`, 64), fingerprint_fallback: false, forwards_ports: true, serves_ssh: true, takes_files: h.linux, look_only: false, mem_total_bytes: h.facts.memory,
        egress_ip: publicIP(h), egress_ip_info: info(h), primary_ip_info: info(h), public_ip_info: info(h), public_ipv4_info: info(h),
        public_addresses: [{ ip: publicIP(h), source: "link", info: info(h) }],
        tags: h.tags, preparing: preparing(h), ...(h.online && { latency_ms: Math.round(h.latency()) }),
        usage: { at: h.measuredAt(), cpu: h.cpuPercent(h.measuredAt()), memory: (h.memoryUsed(h.measuredAt()) / h.facts.memory) * 100, disk: percent, disk_mount: outside(disk.mountpoint) },
    };
}

/** A host that was replaced, and is kept for its recordings. */
function archived({ archived: old }: ProjectData): api.HostResponse[] {
    if (!old) return [];
    const at = OPENED - 96 * DAY - 5 * HOUR - 1342;
    const { usage: _usage, latency_ms: _latency, ...like } = hostView(fleet.find((h) => h.facts.name === old.like)!);
    return [{ ...like, id: `host-${old.name}`, agent_id: `agent-${old.name}`, hostname: old.name, primary_ip: old.ip, egress_ip: old.ip, online: false, last_seen_at: iso(at - 3 * HOUR - 517), archived_at: iso(at), archived_by: USER.id, archived_reason: old.reason }];
}

const SORTS: Record<string, (h: api.HostResponse) => string | number> = {
    hostname: (h) => h.hostname!, name: (h) => h.hostname!, last_seen: (h) => h.last_seen_at, first_seen: (h) => h.first_seen_at, status: (h) => (h.online ? 0 : 1),
    latency: (h) => h.latency_ms ?? Infinity, cpu: (h) => h.usage?.cpu ?? -1, memory: (h) => h.usage?.memory ?? -1, disk: (h) => h.usage?.disk ?? -1,
    ip: (h) => h.primary_ip!, os: (h) => h.platform!,
};

const tagText = (t: { key: string; value?: string }) => (t.value ? `${t.key}=${t.value}` : t.key);

function matches(h: Host, query: URLSearchParams): boolean {
    const any = (name: string, values: string[]) => {
        const asked = query.getAll(name).flatMap((v) => v.split(","));
        return asked.length === 0 || asked.some((a) => values.includes(a));
    };
    const { name, ip, system, place } = h.facts;
    const text = [name, ip, system.name, place.city, ...h.tags.map(tagText)].join(" ").toLowerCase();
    return (
        text.includes((query.get("q") ?? "").toLowerCase()) && any("status", [h.online ? "online" : "offline"]) && any("os", [h.os]) && any("machine_type", [machineType(h)]) &&
        any("tag", h.tags.flatMap((t) => [t.key, tagText(t)])) && any("place", [placeID(h)])
    );
}

function list({ at, query }: Call): api.HostListResponse {
    const by = SORTS[query.get("sort") ?? ""] ?? SORTS.hostname!;
    const down = ["true", "1"].includes(query.get("desc") ?? "") ? -1 : 1;
    const hosts = hostsIn(at.project).filter((h) => matches(h, query)).map(hostView);
    hosts.sort((a, b) => (by(a) < by(b) ? -down : by(a) > by(b) ? down : 0));
    return { hosts, total: hosts.length };
}

function facets(hosts: Host[]): api.HostFacets {
    const count = (values: string[]): api.HostFacet[] => [...Map.groupBy(values, (v) => v)].map(([value, all]) => ({ value, count: all.length })).sort((a, b) => (a.value < b.value ? -1 : 1));
    return {
        status: count(hosts.map((h) => (h.online ? "online" : "offline"))), os: count(hosts.map((h) => h.os)), machine_type: count(hosts.map(machineType)),
        machines: hosts.length, shared_machine: 0, tag: count(hosts.flatMap((h) => h.tags.map(tagText))),
    };
}

function sysinfo(h: Host): api.SysInfoResponse {
    const { disk } = h.fullest();
    const used = Math.round(h.memoryUsed());
    const { memory } = h.facts;
    return {
        ...system(h), num_cpu_physical: physicalCores(h), cpu_percent: h.cpuPercent(), load1: h.load(), load5: h.load(5), load15: h.load(15),
        mem_total: memory, mem_used: used, mem_free: Math.round((memory - used) * 0.4), mem_available: memory - used, swap_total: 0, swap_used: 0,
        disk_total: disk.total, disk_used: h.files.used(disk),
        disks: h.files.disks.map((d) => ({ device: d.device, mountpoint: outside(d.mountpoint), fstype: d.fstype, total_bytes: d.total, used_bytes: h.files.used(d) })),
        interfaces: [
            { name: h.kind.network, addrs: [`${h.facts.ip}/24`], mac: baseMAC(h), mtu: 1500, flags: "up|broadcast|multicast", is_up: true },
            { name: h.kind.loopback, addrs: ["127.0.0.1/8"], mtu: 65536, flags: "up|loopback", is_up: true, is_loopback: true },
        ],
        default_gateway: `${h.facts.ip.slice(0, h.facts.ip.lastIndexOf("."))}.1`, virtualization: h.facts.hardware ? "" : "kvm", container_runtime: h.containers.length > 0 ? "docker" : undefined,
        process_count: h.processes().length, uptime_seconds: now() - h.facts.bootedAt, sampled_at_unix: now(),
        users: [], agent_support: { features: [], host_functions: [] },
    };
}

function processes(h: Host, query: URLSearchParams): api.ProcessListResponse {
    const all = h.processes().map((p): api.ProcessInfo => ({
        pid: p.pid, ppid: p.ppid, name: p.name, cmdline: p.command, user: p.user, cpu_percent: p.busy, mem_percent: (p.memory / h.facts.memory) * 100,
        rss_bytes: Math.round(p.memory), num_threads: p.threads ?? 1, created_at_unix: p.started, status: p.busy > 50 ? "running" : "sleep",
    }));
    const by = { mem: (p: api.ProcessInfo) => -p.rss_bytes!, rss: (p: api.ProcessInfo) => -p.rss_bytes!, pid: (p: api.ProcessInfo) => p.pid! }[query.get("sort") ?? ""] ?? ((p: api.ProcessInfo) => -p.cpu_percent!);
    return { processes: all.sort((a, b) => by(a) - by(b)).slice(0, Number(query.get("top")) || 500), total_count: all.length };
}

const annotations = (h: Host): api.HostAnnotationsResult => ({ can_edit: true, note: { note: h.note, ...(h.note && { updated_by: h.noteBy ?? USER.username, updated_at_unix: h.noteAt }) }, tags: h.tags });

const KINDS: [kind: api.InventoryKindStatus["kind"], plugin: string][] = [
    ["environment", "env"], ["command_history", "command-history"], ["ssh_audit", "ssh-audit"], ["auth_events", "logins"], ["autostart", "autostart"], ["containers", "containers"], ["credential_files", "credential-files"],
    ["network_security", "net-security"], ["package_audit", "pkg-audit"], ["hardware", "hardware"], ["developer_tools", "devtools"], ["git_repositories", "git-repos"], ["file_integrity", "files"], ["neighbours", "neighbours"],
    ["services", "systemd"], ["backups", "files"], ["vulnerabilities", "pkg"],
];

/** What is collected on the systems other than Linux. */
const ELSEWHERE: Record<Host["os"], string[]> = { linux: [], windows: ["environment", "command_history", "package_audit"], darwin: ["environment", "command_history"] };

function inventoryStatus(h: Host): api.InventoryStatusResult {
    const kind = (name: api.InventoryKindStatus["kind"], plugin: string): api.InventoryKindStatus => ({
        kind: name, plugin_id: `com.platypus.sys-${plugin}-${h.os}`, auto_collect: true, consecutive_failures: 0, interval_seconds: 3600, last_trigger: "schedule",
        reading_since_unix: readingSince(h, name), last_attempt_unix: collectedAt(h), last_success_unix: collectedAt(h), next_run_unix: collectedAt(h) + 3600,
    });
    return { host_id: h.id, online: h.online, policy_mode: "full", schedule_interval_seconds: 3600, reads: [], actions: actionsOn(h), kinds: KINDS.filter(([name]) => h.linux || ELSEWHERE[h.os].includes(name)).map(([name, plugin]) => kind(name, plugin)) };
}

const proof = (h: Host): api.HostControlProofResponse => ({ host_id: h.id, project_id: h.project.id, issued_at: "", last_error: "", path: "", token: "", updated_at_unix: 0, written_at: "" });

export const hostRoutes: Routes = {
    [`GET ${P}/hosts`]: list,
    [`GET ${P}/hosts/archived`]: ({ at }) => ({ hosts: archived(projectOf(at.project)) }),
    [`GET ${P}/hosts/filters`]: ({ at }) => facets(hostsIn(at.project)),
    [`GET ${HOST}`]: (c) => hostView(hostOf(c)),
    [`GET ${HOST}/sysinfo`]: (c) => sysinfo(liveHost(c)),
    [`GET ${HOST}/processes`]: (c) => processes(liveHost(c), c.query),
    [`GET ${HOST}/control-proof`]: (c) => proof(hostOf(c)),
    [`GET ${HOST}/inventory/status`]: (c) => inventoryStatus(hostOf(c)),
    [`GET ${HOST}/annotations`]: (c) => annotations(hostOf(c)),
    [`PUT ${HOST}/note`]: async (c) => {
        const host = hostOf(c);
        Object.assign(host, { note: (await c.json<{ note: string }>()).note, noteAt: now(), noteBy: undefined });
        return annotations(host).note;
    },
    [`POST ${HOST}/tags`]: async (c) => {
        const { key, value } = await c.json<{ key: string; value?: string }>();
        const { tags } = hostOf(c);
        const old = tags.find((t) => t.key === key);
        if (old) old.value = value;
        else tags.push({ key, value });
        return { key, value };
    },
    [`DELETE ${HOST}/tags/:key`]: (c) => {
        const { tags } = hostOf(c);
        const at = tags.findIndex((t) => t.key === c.at.key);
        if (at < 0) throw notFound("tag");
        tags.splice(at, 1);
        return { deleted: true };
    },
};
