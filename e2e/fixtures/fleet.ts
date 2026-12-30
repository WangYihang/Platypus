import type { Page, Route } from "@playwright/test";

import type { InstalledPlugin, PluginCompatJSON, PluginReports } from "@/lib/api/schema.gen";

import { hostTimeline } from "./timeline";
import { fakeCompare } from "./compare";
import { fileIntegrity } from "./file_integrity";
import { developerTools, gitRepositories, repositoryList, toolList } from "./devtools_git";
import { hardware, hardwareItems, kernelLog, type JournalQuery } from "./hardware";
import { hostListeners } from "./listeners";
import { fakeDiskSpace } from "./disk_space";
import { fakeBackups } from "./backups";
import { fakeProblems } from "./problems";
import { fakeVulnerabilities } from "./vulnerabilities";
import { KILLED, usageBetween } from "./usage";
import { failedServices, hostServices, serviceLog } from "./services";
import { fakeMachines } from "./neighbours";

/** An entry of a plugin's list: what it is, its flags, and what its type has. */
type ListedItem = { type: string; flags: { flag: string }[]; [what: string]: unknown };

// A made-up fleet, answered in the browser: hosts in every state (online,
// offline, waiting for approval) with complete data. The real baseline agent
// has one state, no sshd and no login logs, and its figures change all the
// time. What a page changes on the server (approving, tags) is kept.

const now = () => Math.floor(Date.now() / 1000);
const iso = (secondsAgo: number) => new Date(Date.now() - secondsAgo * 1000).toISOString();
const GB = 1024 ** 3;
const HOUR = 3600;
const DAY = 24 * HOUR;

const sys = (...names: string[]) => names.map((n) => `com.platypus.sys-${n}`);
// Everything but the config audit, which so "needs a plugin".
const INSTALLED = sys(
    "info", "files-read", "files-write", "procs-linux", "process", "systemd-linux", "pkg-linux", "cron-linux",
    "users-linux", "disk-linux", "mounts-linux", "env-linux", "security", "ssh-audit-linux", "logins-linux",
    "autostart-linux", "containers-linux", "credential-files-linux", "net-security-linux", "pkg-audit-linux", "hardware-linux", "devtools-linux", "git-repos-linux", "security-windows", "pkg-audit-windows", "net-linux", "firewall-linux", "file-caps-linux", "journald-linux", "command-history-linux",
);

const installedPlugin = (id: string): InstalledPlugin => ({
    id,
    name: id,
    author: "Platypus",
    version: "1.0.0",
    enabled: true,
    granted_capabilities: [],
    install_unix: now() - 30 * DAY,
    publisher_key_id: "9f2c1ab4",
    publisher_status: "system",
});

type FakeTag = { key: string; value?: string };
type FakeHost = Record<string, unknown> & {
    id: string;
    hostname: string;
    approval_status: string;
    online: boolean;
    tags?: FakeTag[];
};

function hosts(): FakeHost[] {
    const base = {
        project_id: "default",
        fingerprint: "SHA256:q8Zt4mVx1cN0rLw7Yp2K",
        fingerprint_fallback: false,
        os: "linux",
        arch: "amd64",
        platform_family: "debian",
        latency_ms: 12,
        timezone: "Europe/Berlin",
        cpu_model: "AMD EPYC 9354P",
        current_user: "root",
        build_version: "v2.0.0",
        build_commit: "61c75f2",
        build_date: "2026-12-24",
        protocol_version: 7,
        machine_type: "vm",
        product_vendor: "QEMU",
        product_name: "Q35",
        first_seen_at: iso(120 * DAY),
        approval_status: "approved",
        online: true,
        forwards_ports: true,
        serves_ssh: true,
        takes_files: true,
        last_seen_at: iso(2),
    };
    return [
        {
            ...base,
            id: "host-web",
            agent_id: "7c1e4b90-52d3-4f6a-9b0e-2fd81a63c755",
            hostname: "web-fra-01",
            platform: "ubuntu",
            platform_version: "24.04",
            kernel_version: "6.8.0-51-generic",
            machine_id: "b2f7d04c9e1843a6a5c07e6d3f918b24",
            num_cpu: 8,
            mem_total_bytes: 31.3 * GB,
            primary_ip: "192.0.2.11",
            primary_mac: "02:00:5e:10:0b:11",
            egress_ip: "192.0.2.11",
            public_ipv4: "192.0.2.11",
            public_ipv4_info: { ip: "192.0.2.11", version: 4, country: "Germany", country_code: "DE", province: "Hesse", city: "Frankfurt am Main", isp: "Hetzner Online" },
            public_ipv6: "2001:db8:42::11",
            security_severity_counts: { critical: 0, high: 2, medium: 1, low: 0, info: 4 },
            tags: [{ key: "env", value: "prod" }, { key: "role", value: "web" }, { key: "team", value: "shop" }],
            usage: { at: now() - 60, cpu: 36.4, memory: 58.9, disk: 83.9, disk_mount: "/var" },
        },
        {
            ...base,
            id: "host-cache",
            agent_id: "agent-cache",
            hostname: "cache-fra-01",
            platform: "alpine",
            platform_family: "",
            platform_version: "3.21",
            kernel_version: "6.12.13-0-virt",
            machine_id: "5ab93f0e27c1460d8e52b7a9c3f61d04",
            machine_type: "container",
            product_vendor: "",
            product_name: "",
            num_cpu: 4,
            mem_total_bytes: 16 * GB,
            primary_ip: "198.51.100.20",
            egress_ip: "198.51.100.1",
            online: false,
            latency_ms: undefined,
            last_seen_at: iso(2 * HOUR),
            tags: [{ key: "env", value: "prod" }, { key: "role", value: "cache" }],
        },
        {
            ...base,
            id: "host-pending",
            agent_id: "agent-pending",
            hostname: "edge-sin-03",
            platform: "debian",
            platform_family: "",
            platform_version: "12",
            arch: "arm64",
            kernel_version: "6.1.0-28-arm64",
            machine_id: "71ea0c5fb2984d06b3ac12f7e85d9046",
            primary_ip: "203.0.113.33",
            egress_ip: "203.0.113.33",
            approval_status: "pending",
            online: false,
            latency_ms: undefined,
            first_seen_at: iso(12 * 60),
            last_seen_at: iso(12 * 60),
        },
        {
            ...base,
            id: "host-ad",
            agent_id: "agent-ad",
            hostname: "ad-ams-01",
            os: "windows",
            platform: "Windows Server",
            platform_family: "",
            platform_version: "2025",
            primary_ip: "203.0.113.51",
            egress_ip: "10.8.0.51",
            egress_ip_info: { ip: "10.8.0.51", version: 4, is_private: true },
            latency_ms: 0,
        },
    ];
}

// What uses most while the host is busy.
const SERVICES = [
    { name: "postgresql.service", cpu: 41.3, memory: 38.2 },
    { name: "5fd0a1c3b2e4", container: true, cpu: 22.8, memory: 12.5 },
    { name: "nginx.service", cpu: 6.1, memory: 0.9 },
    { name: "rsync", cpu: 3.4, memory: 0.2 },
];

// usage is a web server's (usage.ts), with file systems that fill up and
// what used most in the busy minutes.
function usage(params: URLSearchParams, host: FakeHost) {
    const [since, until] = ["since", "until"].map((k) => Number(params.get(k)));
    const step = [60, 300, HOUR, 2 * HOUR].find((s) => (until - since) / s < 500)!;
    const recorded = host.os === "linux";
    const points = (recorded ? usageBetween(since, until, step) : []).map(({ ago, ...p }) => ({
        ...p,
        disks: { "/": 48.9, "/var": 83.9 - ago / 690, "/boot": 33.3, "/srv/shop": 15.6 - ago / 9000, "/home": 12.6 },
        services: until - since <= 2 * DAY && [p.cpu.max / 90, p.cpu_pressure.max / 20, p.memory_pressure.max / 20].some((v) => v >= 1) ? SERVICES : undefined,
    }));
    const oom_kills = recorded
        ? [
              { at: until - KILLED.container * 60, process: "node", pid: 41873, memory_bytes: 5.9 * GB, service: "5fd0a1c3b2e4", container: true, service_limit: true, count: 1 },
              { at: until - KILLED.database * 60, process: "postgres", pid: 1182, memory_bytes: 10.6 * GB, service: "postgresql.service", count: 1 },
          ].filter((k) => k.at >= since)
        : [];
    return { host_id: host.id, since, until, step_seconds: step, supported: recorded, recording: true, points, oom_kills };
}

// More hosts like the first, node-001 up, for lists longer than a page.
function moreHosts(n: number): FakeHost[] {
    const [web] = hosts();
    return Array.from({ length: n }, (_, i) => ({
        ...web,
        id: `host-node-${i + 1}`,
        agent_id: `agent-node-${i + 1}`,
        hostname: `node-${String(i + 1).padStart(3, "0")}`,
        primary_ip: `192.0.2.${(i % 200) + 20}`,
        egress_ip: `192.0.2.${(i % 200) + 20}`,
        num_cpu: 2 ** (1 + (i % 5)),
        online: i % 3 !== 0,
        last_seen_at: iso(i % 3 !== 0 ? 2 : (i + 1) * HOUR),
        tags: [{ key: "env", value: i % 2 ? "dev" : "prod" }],
    }));
}

// The places of the hosts in overview.ts, with the start of their addresses.
const PLACES: Record<string, [ip: string, code: string, country: string, province: string, city: string, isp: string]> = {
    fra: ["192.0.2", "DE", "Germany", "Hesse", "Frankfurt am Main", "Hetzner Online"],
    ams: ["203.0.113", "NL", "Netherlands", "North Holland", "Amsterdam", "Leaseweb"],
    sin: ["198.51.100", "SG", "Singapore", "Singapore", "Singapore", "DigitalOcean"],
    sjc: ["198.51.100", "US", "United States", "California", "San Jose", "Linode"],
    gru: ["203.0.113", "BR", "Brazil", "São Paulo", "São Paulo", "Vultr"],
};
const UBUNTU = ["ubuntu", "24.04"], OLDER = ["ubuntu", "22.04"], DEBIAN = ["debian", "12"];

// With the three approved ones of hosts() they are the 18 of overview.ts.
const PROJECT: [name: string, address: number, ms: number, system: string[], role: string, env: string, away?: number][] = [
    ["web-fra-02", 12, 11, UBUNTU, "web", "prod"],
    ["api-fra-01", 21, 13, UBUNTU, "api", "prod"],
    ["db-fra-01", 31, 12, DEBIAN, "db", "prod"],
    ["db-fra-02", 32, 14, DEBIAN, "db", "prod"],
    ["mail-fra-01", 45, 17, DEBIAN, "mail", "prod"],
    ["metrics-fra-01", 87, 12, UBUNTU, "metrics", "ops"],
    ["web-ams-01", 18, 21, OLDER, "web", "staging"],
    ["files-ams-01", 26, 0, DEBIAN, "files", "prod", 26 * HOUR],
    ["ci-ams-03", 63, 0, UBUNTU, "ci", "dev", 12 * 60],
    ["edge-sin-01", 14, 168, DEBIAN, "edge", "prod"],
    ["edge-sin-02", 19, 171, DEBIAN, "edge", "prod"],
    ["web-sjc-01", 142, 149, UBUNTU, "web", "prod"],
    ["db-sjc-01", 151, 152, OLDER, "db", "prod"],
    ["build-mac-01", 173, 157, ["darwin", "15.3"], "ci", "dev"],
    ["edge-gru-01", 208, 203, DEBIAN, "edge", "prod"],
];

function projectHosts(): FakeHost[] {
    const [web] = hosts();
    return PROJECT.map(([hostname, address, ms, [platform, platform_version], role, env, away]) => {
        const [net, country_code, country, province, city, isp] = (PLACES[hostname.split("-")[1]!] ?? PLACES.sjc)!;
        const ip = `${net}.${address}`, mac = platform === "darwin";
        return {
            ...web,
            id: `host-${hostname}`,
            agent_id: `agent-${hostname}`,
            hostname,
            platform,
            platform_version,
            ...(mac && { os: "darwin", arch: "arm64", platform_family: "" }),
            primary_ip: ip,
            egress_ip: ip,
            public_ipv4: ip,
            public_ipv4_info: { ip, version: 4, country, country_code, province, city, isp },
            public_ipv6: undefined,
            build_version: hostname.startsWith("db-fra") ? "v2.0.0-rc.3" : "v2.0.0",
            online: !away,
            latency_ms: away ? undefined : ms,
            last_seen_at: iso(away ?? 2),
            tags: [{ key: "env", value: env }, { key: "role", value: role }],
        };
    });
}

const tagName = (t: FakeTag) => (t.value ? `${t.key}=${t.value}` : t.key);

// What each filter of the host list compares, and each order sorts by.
const FILTERS: Record<string, (h: FakeHost) => string[]> = {
    status: (h) => [h.approval_status !== "approved" ? h.approval_status : h.online ? "online" : "offline"],
    os: (h) => [String(h.platform)],
    machine_type: (h) => [String(h.machine_type)],
    agent: (h) => [h.build_version === "v2.0.0" ? "current" : "outdated"],
};
const SORTS: Record<string, (h: FakeHost) => string | number> = {
    hostname: (h) => h.hostname,
    os: (h) => `${String(h.platform)} ${String(h.platform_version)}`,
    first_seen: (h) => String(h.first_seen_at),
    last_seen: (h) => String(h.last_seen_at),
    cpu: (h) => Number(h.num_cpu ?? 0),
    memory: (h) => Number(h.mem_total_bytes ?? 0),
};

// hostPage answers GET /hosts as the server does: the matching hosts in
// the order asked for, a page of them.
function hostPage(fleet: FakeHost[], params: URLSearchParams) {
    const q = (params.get("q") ?? "").toLowerCase();
    const key = SORTS[params.get("sort") ?? "hostname"];
    const matching = fleet
        .filter((h) => [h.hostname, h.platform, h.primary_ip].some((v) => String(v).toLowerCase().includes(q)))
        .filter((h) => Object.entries(FILTERS).every(([f, of]) => !params.has(f) || of(h).some((v) => params.getAll(f).includes(v))))
        .filter((h) => params.getAll("tag").every((t) => h.tags?.some((x) => t === x.key || t === tagName(x))))
        .sort((a, b) => (key(a) < key(b) ? -1 : key(a) > key(b) ? 1 : a.hostname.localeCompare(b.hostname)));
    if (params.get("desc") === "true") matching.reverse();
    const from = Number(params.get("cursor") ?? 0);
    const to = from + Number(params.get("limit") ?? 50);
    return {
        hosts: matching.slice(from, to),
        total: matching.length,
        next_cursor: to < matching.length ? String(to) : undefined,
    };
}

// Every connection of web-fra-01, one an hour, the newest one open.
const SESSIONS = Array.from({ length: 70 }, (_, i) => ({
    id: `session-${String(i + 1).padStart(3, "0")}`,
    project_id: "p",
    host_id: i % 7 === 3 ? "host-cache" : "host-web",
    host_name: i % 7 === 3 ? "cache-fra-01" : "web-fra-01",
    ingress_addr: "platypus.example.com:9443",
    user: i % 5 === 2 ? "deploy" : "root",
    remote_addr: `192.0.2.11:${40000 + i}`,
    version: "v2.0.0",
    connected_at: iso(i * HOUR),
    ...(i === 0 ? {} : { disconnected_at: iso((i - 1) * HOUR) }),
}));

// sessionPage answers GET /sessions as the server does.
function sessionPage(params: URLSearchParams) {
    const [q, live, host, user] = ["q", "live", "host_id", "user"].map((k) => params.get(k));
    const matching = SESSIONS.filter(
        (s) =>
            (!q || [s.id, s.host_name, s.user].some((v) => v.includes(q))) &&
            (!live || (live === "true") === !s.disconnected_at) &&
            (!host || s.host_id === host) &&
            (!user || s.user === user),
    );
    if (params.get("desc") !== "true") matching.reverse();
    const from = Number(params.get("cursor") ?? 0);
    const to = from + 50;
    return { sessions: matching.slice(from, to), next_cursor: to < matching.length ? String(to) : undefined };
}

function hostFilters(fleet: FakeHost[]) {
    const count = (of: (h: FakeHost) => string[], among = fleet.filter((h) => h.approval_status !== "pending")) => {
        const n = new Map<string, number>();
        for (const h of among) for (const v of of(h)) n.set(v, (n.get(v) ?? 0) + 1);
        return [...n].sort().map(([value, count]) => ({ value, count }));
    };
    return {
        status: count(FILTERS.status, fleet),
        os: count(FILTERS.os),
        machine_type: count(FILTERS.machine_type),
        tag: count((h) => (h.tags ?? []).map(tagName)),
    };
}

const SYSINFO = {
    os: "linux",
    arch: "amd64",
    platform: "ubuntu",
    platform_family: "debian",
    platform_version: "24.04",
    kernel_version: "6.8.0-51-generic",
    virtualization: "kvm",
    cpu_model: "AMD EPYC 9354P",
    num_cpu: 8,
    num_cpu_physical: 4,
    cpu_percent: 37.2,
    mem_total: 31.3 * GB,
    mem_used: 18.4 * GB,
    swap_total: 4 * GB,
    swap_used: 0.207 * GB,
    load1: 2.94,
    load5: 2.61,
    load15: 2.48,
    process_count: 214,
    current_user: "root",
    timezone: "Europe/Berlin",
    default_gateway: "192.0.2.1",
    uptime_seconds: 41 * DAY + 6 * HOUR,
    build_version: "v2.0.0",
    build_commit: "61c75f2",
    build_date: "2026-12-24",
    protocol_version: 7,
    chassis_type: "virtual",
    bios_vendor: "SeaBIOS",
    bios_version: "1.16.3",
    interfaces: [
        { name: "eth0", mac: "02:00:5e:10:0b:11", addrs: ["192.0.2.11/24", "2001:db8:42::11/64"], is_up: true },
        { name: "docker0", mac: "02:42:7d:19:c4:e0", addrs: ["172.17.0.1/16"], is_up: false },
        { name: "lo", addrs: ["127.0.0.1/8", "::1/128"], is_up: true },
    ],
    disks: [
        { mountpoint: "/", device: "/dev/vda1", fstype: "ext4", total_bytes: 78.6 * GB, used_bytes: 38.4 * GB },
        { mountpoint: "/var", device: "/dev/vdb1", fstype: "ext4", total_bytes: 199 * GB, used_bytes: 167 * GB },
        { mountpoint: "/srv/shop", device: "/dev/vdc1", fstype: "xfs", total_bytes: 392 * GB, used_bytes: 61.2 * GB },
        { mountpoint: "/boot", device: "/dev/vda2", fstype: "ext4", total_bytes: 0.9 * GB, used_bytes: 0.3 * GB },
    ],
    users: () => [
        { user: "deploy", terminal: "pts/0", host: "198.51.100.77", started_at: now() - 2 * HOUR },
        { user: "ada", terminal: "pts/1", host: "203.0.113.9", started_at: now() - 14 * 60 },
    ],
};

const MASK = "[redacted]";
const KEY = "SHA256:8Qm3vXyT0dJ5kLr2wBz7NfAe9HsUcGp4iRo1tVqYxMk";

function sshAudit(hidden: boolean) {
    return {
        host_id: "host-web",
        collected: true,
        collected_at_unix: now() - 2 * HOUR,
        incomplete: true,
        incomplete_reasons: ["the home of one account could not be read"],
        missing_users: ["postgres"],
        missing_users_total: 1,
        redaction: hidden ? "all" : "none",
        masked_values: hidden ? 2 : 0,
        users_total: 3,
        authorized_keys: 3,
        accounts: [],
        policy_mode: "full",
        findings: [
            {
                check_id: "ssh_audit.root_password_login",
                severity: "high",
                confidence: "high",
                title: "Root can log in with a password",
                description: "sshd accepts a password for root, the one account every attacker tries.",
                evidence: "/etc/ssh/sshd_config.d/50-cloud.conf:3",
                remediation: "Set PermitRootLogin to prohibit-password and reload sshd.",
            },
            {
                check_id: "ssh_audit.max_auth_tries",
                severity: "low",
                confidence: "medium",
                title: "Many attempts per connection",
                description: "MaxAuthTries is above 4.",
                evidence: "/etc/ssh/sshd_config:34",
                remediation: "Set MaxAuthTries to 4 or less.",
            },
        ],
        config: {
            sshd: { path: "/usr/sbin/sshd", installed: true, version: "OpenSSH_9.6p1", config_present: true },
            files: [],
            effective: {
                source: "sshd",
                settings: [
                    { keyword: "port", value: "22", origin: "sshd" },
                    { keyword: "passwordauthentication", value: "yes", origin: "sshd" },
                    { keyword: "permitrootlogin", value: "yes", origin: "sshd" },
                    { keyword: "maxauthtries", value: "6", origin: "sshd" },
                    { keyword: "subsystem", value: hidden ? MASK : "sftp /usr/lib/openssh/sftp-server", origin: "sshd" },
                ],
            },
            effective_root: {
                source: "sshd",
                settings: [{ keyword: "maxauthtries", value: "3", origin: "sshd" }],
            },
            host_keys: [
                { path: "/etc/ssh/ssh_host_ed25519_key.pub", type: "ssh-ed25519", bits: 256, fingerprint: "SHA256:Zk1pWn6TgS3yRb0hXv9QcJm4UeLd8aFo2iKsYt7ErNw" },
                { path: "/etc/ssh/ssh_host_rsa_key.pub", type: "ssh-rsa", bits: 3072, fingerprint: "SHA256:u5BqHx2MzCw7Ld1NvKf4Yg9RtPa0SjEo8IbTcXi6QmU" },
            ],
            warnings: [],
        },
    };
}

function sshKeys(hidden: boolean, history: boolean) {
    const key = (user: string, over: object) => ({
        host_id: "host-web",
        kind: "authorized",
        user,
        path: user === "root" ? "/root/.ssh/authorized_keys" : `/home/${user}/.ssh/authorized_keys`,
        line: 1,
        key_type: "ssh-ed25519",
        bits: 256,
        fingerprint: KEY,
        ...over,
    });
    const used = (last: object) => (history ? { last_login: last } : {});
    return {
        host_id: "host-web",
        collected: true,
        redaction: hidden ? "all" : "none",
        keys: [
            key("ada", { comment: "ada@laptop", ...used({ host_us: (now() - 14 * 60) * 1e6, project_us: (now() - 60) * 1e6 }) }),
            key("deploy", {
                comment: "ci",
                fingerprint: "SHA256:Rw9sPd3KxVn6Hq1ZyTb8GmJc5FuLa0EoXi7QtNk2BvY",
                options: [
                    { name: "from", value: hidden ? MASK : "198.51.100.0/24", known: true },
                    { name: "no-pty", known: true },
                ],
                ...used({ project_us: (now() - 3 * DAY) * 1e6 }),
            }),
            key("root", { key_type: "ssh-rsa", bits: 1024, fingerprint: "SHA256:Lm4cTe8YoWf2Xp7UbKs0RzVg5DnQa3HiJq9MtBx6CwE", ...used({}) }),
        ],
    };
}

function coverage() {
    return {
        complete_from_unix: now() - 26 * DAY + 4391,
        complete_to_unix: now() - 2 * HOUR,
        sources: [
            { source: "journal", path: "/var/log/journal", available: true },
            { source: "wtmp", path: "/var/log/wtmp", available: true },
            { source: "btmp", path: "/var/log/btmp", available: false, reason: "permission_denied" },
        ],
        gaps: [
            { log: "journal", from_unix: now() - 29 * DAY - 9127, to_unix: now() - 26 * DAY + 4391, reason: "page limit reached", open: true },
        ],
    };
}

function authSummary(hidden: boolean) {
    const login = (user: string, ago: number, remote_ip: string) => ({ user, ts_us: (now() - ago) * 1e6, tty: "pts/0", remote_ip });
    return {
        host_id: "host-web",
        since_unix: now() - 29 * DAY,
        counts: { login: 148, login_failed: 2310, invalid_user: 641, sudo: 86, su: 2, boot: 1 },
        days: [],
        top_failed_remotes: [
            { value: "203.0.113.200", failures: 1204, last_us: (now() - HOUR) * 1e6 },
            { value: "198.51.100.9", failures: 388, last_us: (now() - DAY) * 1e6 },
        ],
        top_failed_users: [{ value: "root", failures: 1893, last_us: (now() - HOUR) * 1e6 }],
        hidden_name_failures: hidden ? 17 : undefined,
        sessions: [login("deploy", 2 * HOUR, "198.51.100.77"), login("ada", 14 * 60, "203.0.113.9")],
        sessions_at_unix: now() - 2 * HOUR,
        last_logins: [login("ada", 14 * 60, "203.0.113.9"), login("deploy", 2 * HOUR, "198.51.100.77"), login("root", 9 * DAY, "192.0.2.4")],
        coverage: coverage(),
        names_hidden: hidden,
    };
}

function credentialFiles() {
    const finding = (flag: string, severity: string, title: string, evidence: string, remediation: string) => ({
        check_id: `credential_files.${flag}`, severity, confidence: "high", title, evidence, remediation,
    });
    return {
        host_id: "host-web",
        collected: true,
        collected_at_unix: now() - 2 * HOUR,
        incomplete: false,
        items_total: 7,
        types: { cloud: 2, git: 1, database: 1, tls_key: 1, registry: 1, env_file: 1 },
        users: ["ada", "deploy", "root"],
        counts: { empty_files: 2 },
        warnings: [{ code: "permission_denied", path: "/home/ada/.gnupg", message: "permission denied" }],
        policy_mode: "full",
        findings: [
            finding("readable_by_everyone", "high", "Any user can read a credential file", "/home/ada/.aws/credentials (mode 0644)", "Close it with `chmod 600`, or give it to the one group that needs it."),
            finding("owned_by_other", "high", "Another user owns a credential file in a home", "/home/deploy/.git-credentials (owner ada)", "Set the owner with `chown`, and find out how the file got there."),
            finding("readable_by_group", "medium", "A group can read a credential file", "/srv/shop/.env (group 1005, mode 0640)", "Check who is in the group, or close the file with `chmod g-r`."),
            finding("protected_by_directory_only", "low", "Only a closed directory protects a credential file", "/root/.pgpass (mode 0644)", "Close the file too, with `chmod 600`."),
        ],
    };
}

function credentialFileList(params: URLSearchParams) {
    const file = (kind: string, user: string, path: string, mode: number, days: number, over: object = {}) => ({
        kind, user, path, certain: true, owner: user || "root", uid: 1000, gid: 1000, mode, size: 412, mtime_unix: now() - days * DAY, flags: [], ...over,
    });
    const all = [
        file("cloud", "ada", "/home/ada/.aws/credentials", 0o644, 512, { flags: [{ flag: "readable_by_everyone", severity: "high" }] }),
        file("cloud", "ada", "/home/ada/.config/gcloud/credentials.db", 0o600, 40, { closed_by: "/home/ada/.config/gcloud" }),
        file("registry", "ada", "/home/ada/.docker/config.json", 0o600, 91, { certain: false }),
        file("git", "deploy", "/home/deploy/.git-credentials", 0o600, 3, { owner: "ada", flags: [{ flag: "owned_by_other", severity: "high" }] }),
        file("database", "root", "/root/.pgpass", 0o644, 230, { uid: 0, gid: 0, closed_by: "/root", flags: [{ flag: "protected_by_directory_only", severity: "low" }] }),
        file("tls_key", "", "/etc/ssl/private/ssl-cert-snakeoil.key", 0o640, 800, { uid: 0, gid: 110, closed_by: "/etc/ssl/private" }),
        file("env_file", "", "/srv/shop/.env", 0o640, 18, { certain: false, owner: "deploy", uid: 1001, gid: 1005, flags: [{ flag: "readable_by_group", severity: "medium" }] }),
    ];
    const q = params.get("q") ?? "";
    const types = params.getAll("type");
    const [user, flag] = [params.get("user"), params.get("flag")];
    const files = all.filter((f) =>
        `${f.path} ${f.user}`.includes(q) && (!types.length || types.includes(f.kind)) && (!user || f.user === user) &&
        (!flag || f.flags.some((x: { flag: string }) => x.flag === flag)) && (!params.has("flagged") || f.flags.length > 0));
    return { items: files, total: files.length };
}

function networkSecurity() {
    const finding = (flag: string, severity: string, confidence: string, title: string, evidence: string, remediation: string) => ({
        check_id: `network_security.${flag}`, severity, confidence, title, evidence, remediation,
    });
    return {
        host_id: "host-web",
        collected: true,
        collected_at_unix: now() - 2 * HOUR,
        incomplete: false,
        items_total: 18,
        types: { firewall: 2, listener: 7, resolver: 3, resolver_file: 1, setting: 2, certificate: 3 },
        users: [],
        counts: { trusted_authorities: 146 },
        warnings: [{ code: "not_a_certificate", path: "/etc/ssl/old.pem", message: "the certificate in it cannot be read" }],
        policy_mode: "full",
        findings: [
            finding("data_service_exposed", "high", "medium", "A service that often has no login can be reached from other hosts", "tcp 0.0.0.0:6379, the port of Redis, open in docker-proxy as root", "Check whether it asks for a login. Let it listen on 127.0.0.1 if only this host uses it, or allow only the hosts that need it in the firewall."),
            finding("ipv6_not_filtered", "medium", "medium", "The firewall filters IPv4 but not IPv6", "ipv6: nftables, 0 rules", "Set the same rules for IPv6, or turn IPv6 off."),
            finding("certificate_expired", "medium", "high", "A certificate has expired", "/etc/nginx/ssl/intranet.pem, CN=intranet.example.com, expires 2026-01-02, RSA 2048, SHA256-RSA", "Renew it and reload the service, or delete the file if it is not used."),
            finding("database_exposed", "low", "medium", "A database can be reached from other hosts", "tcp 10.0.0.5:5432, the port of PostgreSQL, open in postgres as postgres", "Let it listen on 127.0.0.1 if only this host uses it, or allow only the hosts that need it in the firewall."),
            finding("resolver_unknown", "low", "high", "The host asks a public DNS server that is not a well-known one", "203.0.113.53 in /etc/resolv.conf:3", "Check who runs it."),
        ],
    };
}

function networkSecurityItems(params: URLSearchParams) {
    const flags = (flag?: string, severity = "medium") => (flag ? [{ flag, severity }] : []);
    const listener = (port: number, address: string, scope: string, program: string, service: string, flag?: string, severity?: string, proto = "tcp") => ({
        type: "listener", listener: { proto, address, port, scope, programs: program ? [{ name: program, user: program === "nginx" || program === "postgres" ? program : "root", unit: `${program}.service` }] : [], service: service || undefined }, flags: flags(flag, severity),
    });
    const certificate = (path: string, names: string[], issuer: string, days: number, over: object = {}, flag?: string, severity?: string) => ({
        type: "certificate", flags: flags(flag, severity),
        certificate: {
            path, subject: `CN=${names[0]}`, issuer, names, names_total: names.length, not_before_unix: now() + (days - 90) * DAY, not_after_unix: now() + days * DAY,
            key: "ECDSA P-256", signature: "ECDSA-SHA384", self_signed: false, ca: false, more: 1, ...over,
        },
    });
    const resolver = (address: string, line: number, scope: string, operator?: string) => ({ type: "resolver", resolver: { address, scope, operator, path: "/etc/resolv.conf", line }, flags: [] });
    const setting = (name: string, value: string, path: string) => ({ type: "setting", setting: { name, value, path, line: 4 }, flags: [] });
    const all: ListedItem[] = [
        { type: "firewall", firewall: { family: "ipv4", state: "default_deny", backend: "nftables", rules: 14 }, flags: [] },
        { type: "firewall", firewall: { family: "ipv6", state: "open", backend: "nftables", rules: 0 }, flags: flags("ipv6_not_filtered") },
        listener(22, "0.0.0.0", "all", "sshd", "SSH"),
        listener(443, "::", "all", "nginx", "HTTPS", undefined, undefined, "tcp6"),
        listener(6379, "0.0.0.0", "all", "docker-proxy", "Redis", "data_service_exposed", "high"),
        listener(51820, "0.0.0.0", "all", "", "WireGuard", undefined, undefined, "udp"),
        listener(5432, "10.0.0.5", "private", "postgres", "PostgreSQL", "database_exposed", "low"),
        listener(53, "127.0.0.53", "loopback", "systemd-resolve", "DNS", undefined, undefined, "udp"),
        listener(9000, "127.0.0.1", "loopback", "php-fpm", ""),
        resolver("10.0.0.2", 1, "private"), resolver("1.1.1.1", 2, "public", "Cloudflare"), resolver("203.0.113.53", 3, "public"),
        { type: "resolver_file", resolver_file: { path: "/etc/resolv.conf", mode: 0o644, uid: 0 }, flags: [] },
        setting("search", "example.com", "/etc/resolv.conf"), setting("DNSSEC", "no", "/etc/systemd/resolved.conf"),
        certificate("/etc/nginx/ssl/intranet.pem", ["intranet.example.com"], "CN=Example Internal CA,O=Example", -40, { key: "RSA 2048", signature: "SHA256-RSA" }, "certificate_expired"),
        certificate("/etc/letsencrypt/live/example.com/cert.pem", ["example.com", "www.example.com", "shop.example.com"], "CN=E7,O=Let's Encrypt,C=US", 61),
        certificate("/etc/ssl/certs/ssl-cert-snakeoil.pem", ["web"], "CN=web", 2900, { self_signed: true, key: "RSA 2048", signature: "SHA256-RSA", more: 0 }),
    ];
    const [q, types, flag] = [params.get("q") ?? "", params.getAll("type"), params.get("flag")];
    const items = all.filter((i) =>
        JSON.stringify(i).includes(q) && (!types.length || types.includes(i.type)) &&
        (!flag || i.flags.some((x) => x.flag === flag)) && (!params.has("flagged") || i.flags.length > 0));
    return { items, total: items.length };
}

/** The answer of a check of the files, and what it adds to the audit. */
const fileCheck = () => ({ manager: "apt", checked_at_unix: now() - 60, changed_total: 2, not_read: 1 });

function packageAudit(checked = false) {
    const finding = (flag: string, severity: string, confidence: string, title: string, evidence: string, remediation: string) => ({
        check_id: `package_audit.${flag}`, severity, confidence, title, evidence, remediation,
    });
    return {
        host_id: "host-web",
        collected: true,
        collected_at_unix: now() - 2 * HOUR,
        incomplete: false,
        items_total: 14,
        types: { updates: 1, automatic_updates: 1, restart: 1, update: 5, repository: 3, key: 3, ...(checked && { file_check: 1, changed_file: 2 }) },
        users: [],
        counts: {},
        warnings: [],
        policy_mode: "full",
        findings: [
            finding("repository_not_signed", "medium", "high", "Packages of a repository are installed without a check of who made them", "packages.example.com stable in /etc/apt/sources.list.d/example.list:1, trusted=yes, https://packages.example.com/apt", "Add the key of the repository and turn the check on again: remove the setting that the evidence names."),
            finding("security_updates_pending", "medium", "high", "Security updates are not installed", "pending updates that fix a security flaw: 2 of 5, not marked: 1", "Install them: `apt upgrade`, `dnf upgrade --security` or `zypper patch --category security`."),
            finding("restart_needed", "medium", "medium", "The host needs a restart to finish an update", "A newer kernel is installed than the one that runs, running 6.1.0-28-amd64, newest installed 6.1.0-31-amd64", "Restart the host when it suits."),
            finding("lists_outdated", "low", "high", "The host has not looked for updates for a long time", "last refreshed 2026-01-02", "Refresh the lists with `apt update` and find out why it does not happen by itself."),
            finding("repository_over_http", "low", "high", "Packages are fetched over plain HTTP", "deb.debian.org bookworm in /etc/apt/sources.list:1, http://deb.debian.org/debian", "Use https:// in the address if the server offers it."),
        ],
    };
}

/** What the host's package manager says: with apt, or with pacman, which does
 *  not mark security updates. */
type Packages = "apt" | "pacman";

function packageAuditItems(params: URLSearchParams, manager: Packages = "apt", checked = false) {
    const flags = (flag?: string, severity = "medium") => (flag ? [{ flag, severity }] : []);
    const update = (name: string, installed: string, available: string, repository: string, security: string, flag?: string) => ({
        type: "update", update: { name, arch: "amd64", installed, available, repository, security }, flags: flags(flag),
    });
    const repository = (name: string, url: string, line: number, path: string, over: object = {}, flag?: string, severity?: string) => ({
        type: "repository", flags: flags(flag, severity),
        repository: { manager: "apt", name, urls: [url], urls_total: 1, plain_http: url.startsWith("http:"), enabled: true, signed: "yes", keys: [], login: false, path, line, ...over },
    });
    const key = (name: string, fingerprint: string, path: string, all: boolean) => ({ type: "key", key: { manager: "apt", name, fingerprint, path, all_repositories: all }, flags: [] });
    const refreshed_unix = now() - 9 * DAY;
    const numbers = manager === "apt"
        ? { manager, total: 5, listed: 5, security: "partly_known", security_total: 2, not_marked: 1, refreshed_unix }
        : { manager, total: 5, listed: 5, security: "not_known", security_reason: "this package manager does not mark security updates", refreshed_unix };
    const all: ListedItem[] = [
        { type: "updates", updates: numbers, flags: flags("lists_outdated", "low") },
        { type: "automatic_updates", automatic_updates: { state: "lists_only", settings: [{ name: "apt-daily.timer", value: "enabled" }] }, flags: [] },
        { type: "restart", restart: { state: "needed", reason: "A newer kernel is installed than the one that runs.", running: "6.1.0-28-amd64", newest: "6.1.0-31-amd64" }, flags: flags("restart_needed") },
        update("libssl3", "3.0.15-1~deb12u1", "3.0.16-1~deb12u1", "stable-security", "yes", "security_updates_pending"),
        update("openssl", "3.0.15-1~deb12u1", "3.0.16-1~deb12u1", "stable-security", "yes", "security_updates_pending"),
        update("base-files", "12.4+deb12u8", "12.4+deb12u9", "stable", "no"),
        update("example-agent", "4.1.0", "4.2.0", "packages.example.com", "not_marked"),
        update("tzdata", "2024a-0+deb12u1", "2025a-0+deb12u1", "stable-updates", "no"),
        repository("packages.example.com stable", "https://packages.example.com/apt", 1, "/etc/apt/sources.list.d/example.list", { signed: "no", setting: "trusted=yes", login: true }, "repository_not_signed"),
        repository("deb.debian.org bookworm", "http://deb.debian.org/debian", 1, "/etc/apt/sources.list", {}, "repository_over_http", "low"),
        repository("security.debian.org bookworm-security", "https://security.debian.org/debian-security", 2, "/etc/apt/sources.list"),
        key("Debian Archive Automatic Signing Key (12/bookworm) <ftpmaster@debian.org>", "B8B80B5B623EAB6AD8775C45B7C5D7D6350947F8", "/etc/apt/trusted.gpg.d/debian-archive-bookworm-automatic.asc", true),
        key("Debian Security Archive Automatic Signing Key (12/bookworm) <ftpmaster@debian.org>", "05AB90340C0C5E797F44A8C8254CF3B5AEC0A8F0", "/etc/apt/trusted.gpg.d/debian-archive-bookworm-security-automatic.asc", true),
        key("Example Packages <packages@example.com>", "0123456789ABCDEF0123456789ABCDEF01234567", "/etc/apt/keyrings/example.gpg", false),
        ...(checked ? [{ type: "file_check", file_check: fileCheck(), flags: flags("files_changed") }] : []),
        ...(checked ? ["/usr/bin/tar", "/usr/lib/x86_64-linux-gnu/libz.so.1.2.13"] : []).map((path) => ({ type: "changed_file", changed_file: { path }, flags: flags("files_changed") })),
    ];
    const [q, types, flag] = [params.get("q") ?? "", params.getAll("type"), params.get("flag")];
    const items = all.filter((i) =>
        JSON.stringify(i).includes(q) && (!types.length || types.includes(i.type)) &&
        (!flag || i.flags.some((x) => x.flag === flag)) && (!params.has("flagged") || i.flags.length > 0));
    return { items, total: items.length };
}

const windowsFindings = () =>
    [
        ["windows.firewall", "off", "network", "medium", "The Windows firewall is off", "public: EnableFirewall = 0"],
        ["windows.administrators", "everybody", "accounts", "high", "Nearly everybody is an administrator", "Domain Users (S-1-5-21-9-9-9-513)"],
    ].map(([check, name, category, severity, title, evidence]) => ({
        id: `row-${name}`,
        finding_id: `${check}.${name}`,
        check_id: check,
        category,
        severity,
        title,
        evidence,
        description: "What it means.",
        remediation: "What to do.",
    }));

/** The checks of sys-security-windows, one of which could not be read. */
const windowsChecks = () =>
    [
        ["windows.defender", "system", "error", "Defender is not running. If another antivirus protects this host, that is right; Windows Server does not say which one does"],
        ["windows.firewall", "network", "ok"],
        ["windows.rdp", "network", "ok"],
        ["windows.administrators", "accounts", "ok"],
        ["windows.bitlocker", "system", "skipped"],
    ].map(([id, category, status, error]) => ({
        id,
        category,
        status,
        error,
        elapsed_ms: 0,
        finding_count: windowsFindings().filter((f) => f.check_id === id).length,
    }));

function windowsScan(host: string) {
    return {
        id: "scan-ad",
        host_id: host,
        project_id: "p",
        started_at_unix: now() - HOUR,
        elapsed_ms: 9000,
        checks: windowsChecks(),
        findings: windowsFindings(),
        severity_counts: { critical: 0, high: 1, medium: 1, low: 0, info: 0 },
    };
}

// Windows has updates and no package manager.
function windowsUpdates() {
    const finding = (flag: string, severity: string, title: string, evidence: string, remediation: string) => ({
        check_id: `package_audit.${flag}`, severity, confidence: "high", title, evidence, remediation,
    });
    return {
        ...packageAudit(),
        host_id: "host-ad",
        items_total: 6,
        types: { updates: 1, automatic_updates: 1, restart: 1, update: 3 },
        findings: [
            finding("security_updates_pending", "medium", "Security updates are not installed", "pending updates that fix a security flaw: 2 of 3\n2026-12 Cumulative Update for Microsoft server operating system version 24H2 for x64-based Systems (KB5072033), Critical, KB5072033", "On Windows under Settings, Windows Update."),
            finding("restart_needed", "medium", "The host needs a restart to finish an update", "The system asks for it, running Windows 26100.7171", "Restart the host when it suits."),
        ],
    };
}

function windowsUpdateItems(params: URLSearchParams) {
    const update = (name: string, security: string, severity: string, advisory: string) => ({
        type: "update", update: { name, available: "", repository: "WSUS wsus.example.com:8531", security, severity, advisory },
        flags: security === "yes" ? [{ flag: "security_updates_pending", severity: "medium" }] : [],
    });
    const all = [
        { type: "updates", updates: { manager: "windows", total: 3, listed: 3, security: "known", security_total: 2, refreshed_unix: now() - 5 * HOUR, installed_unix: now() - 40 * DAY }, flags: [] },
        { type: "automatic_updates", automatic_updates: { state: "lists_only", settings: [{ name: "NotificationLevel", value: "3" }, { name: "WUServer", value: "wsus.example.com:8531" }] }, flags: [] },
        { type: "restart", restart: { state: "needed", reason: "The system asks for it.", running: "Windows 26100.7171" }, flags: [{ flag: "restart_needed", severity: "medium" }] },
        update("2026-12 Cumulative Update for Microsoft server operating system version 24H2 for x64-based Systems (KB5072033)", "yes", "Critical", "KB5072033"),
        update("2026-12 Cumulative Update for .NET Framework 3.5 and 4.8.1 (KB5071999)", "yes", "Important", "KB5071999"),
        update("Windows Malicious Software Removal Tool x64 - v5.138 (KB890830)", "no", "", "KB890830"),
    ];
    const [q, types, flag] = [params.get("q") ?? "", params.getAll("type"), params.get("flag")];
    const items = all.filter((i) => JSON.stringify(i).includes(q) && (!types.length || types.includes(i.type)) && (!flag || i.flags.some((x) => x.flag === flag)));
    return { items, total: items.length };
}

function containers() {
    return {
        host_id: "host-web",
        collected: true,
        collected_at_unix: now() - 2 * HOUR,
        incomplete: true,
        incomplete_reasons: ["the containers and images of podman: the agent does not run as root, so only its own user's are listed"],
        runtimes: [
            { runtime: "docker", status: "ok", version: "29.1.0", open_api: ["http://0.0.0.0:2375"] },
            { runtime: "podman", status: "ok", version: "5.6.2", message: "the agent does not run as root, so only its own user's are listed" },
            { runtime: "cri", status: "missing", message: "no crictl command in /usr/bin/crictl or /usr/local/bin/crictl" },
        ],
        containers_total: 4,
        images_total: 3,
        states: { running: 3, exited: 1 },
        warnings: [{ code: "not_collected", path: "docker 4f1c", message: "not inspected: the answer is over 8 MiB" }],
        policy_mode: "full",
        findings: [
            {
                check_id: "containers.docker_api_without_tls",
                severity: "critical",
                confidence: "high",
                title: "The Docker API can be reached over the network without client certificates",
                description: "Whoever reaches it becomes root on the host.",
                evidence: "docker listens on http://0.0.0.0:2375",
                remediation: "Remove the tcp:// address, or set tlsverify.",
            },
            {
                check_id: "containers.runtime_socket",
                severity: "high",
                confidence: "high",
                title: "A container can control the container runtime",
                description: "Whoever may write to the socket can become root on the host.",
                evidence: "docker traefik: mounts /var/run/docker.sock of the host, read-only",
                remediation: "Remove the mount, or put a proxy in between.",
            },
        ],
    };
}

function containerList(params: URLSearchParams, hidden: boolean) {
    const iso = (ago: number) => new Date((now() - ago) * 1000).toISOString();
    const usual = { runtime: "docker", state: "running", created: iso(9 * DAY), started: iso(3 * DAY), finished: "", user: "", restart: "unless-stopped", ports: null, mounts: null, networks: ["shop_default"], labels: null, privileged: false, host_namespaces: null, cap_add: null, cap_drop: null, read_only_rootfs: false, security: null, devices: null, flags: [] as { flag: string; severity: string }[] };
    const id = (c: string) => c.repeat(64);
    const all = [
        { ...usual, seq: 0, id: id("a"), name: "api", image: "registry.example.com/shop/api:2.14.0", image_id: id("1"), command: hidden ? MASK : "node server.js --port 8080", user: "node", ports: [{ host_ip: "127.0.0.1", host_port: 8080, container_port: 8080, protocol: "tcp" }], mounts: [{ kind: "volume", source: "shop_uploads", destination: "/data", writable: true }], labels: [{ name: "com.docker.compose.project", value: "shop" }, { name: "org.example.deploy" }] },
        { ...usual, seq: 1, id: id("b"), name: "traefik", image: "traefik:v3.5", image_id: id("2"), command: hidden ? MASK : "traefik --providers.docker", ports: [80, 443].map((p) => ({ host_ip: "0.0.0.0", host_port: p, container_port: p, protocol: "tcp" })), mounts: [{ kind: "bind", source: "/var/run/docker.sock", destination: "/var/run/docker.sock", writable: false }], flags: [{ flag: "runtime_socket", severity: "high" }] },
        { ...usual, seq: 2, id: id("c"), name: "vpn", image: "example/wireguard:1", image_id: id("4"), command: hidden ? MASK : "wg-quick up wg0", host_namespaces: ["network"], cap_add: ["NET_ADMIN"], devices: ["/dev/net/tun"], networks: ["host"], flags: [{ flag: "host_network", severity: "medium" }, { flag: "net_admin", severity: "low" }, { flag: "host_device", severity: "low" }] },
        { ...usual, seq: 3, id: id("d"), name: "migrate", image: "registry.example.com/shop/api:2.14.0", image_id: id("1"), state: "exited", command: hidden ? MASK : "node migrate.js", restart: "no", finished: iso(3 * DAY - 40) },
    ];
    const [runtime, state, flag, q] = ["runtime", "state", "flag", "q"].map((k) => params.get(k));
    const list = all.filter(
        (c) =>
            (!runtime || c.runtime === runtime) &&
            (!state || c.state === state) &&
            (!flag || c.flags.some((f) => f.flag === flag)) &&
            (!params.get("flagged") || c.flags.length > 0) &&
            (!q || `${c.name} ${c.image}`.includes(q)),
    );
    return { host_id: "host-web", redaction: hidden ? "all" : "none", masked_values: 0, commands_searched: !hidden, total: list.length, containers: list };
}

// containerLogs are two lines, and one more for each question about newer ones.
function containerLogs(params: URLSearchParams) {
    const at = (n: number) => new Date(Date.UTC(2026, 0, 2, 3, 4, n)).toISOString();
    const since = params.get("since");
    const lines = since
        ? [{ time: at(new Date(since).getUTCSeconds() + 1), text: "GET /cart 200" }]
        : [{ time: at(1), text: "ready" }, { time: at(2), text: "cannot read tls.key", stderr: true }];
    return { lines, masked_values: 0, too_large: false, incomplete: false };
}

function containerImages(params: URLSearchParams) {
    const image = { runtime: "docker", digests: null, created: new Date((now() - 20 * DAY) * 1000).toISOString() };
    const all = [
        { ...image, seq: 0, id: "1".repeat(64), tags: ["registry.example.com/shop/api:2.14.0", "registry.example.com/shop/api:latest"], size: 412_000_000, containers: 2 },
        { ...image, seq: 1, id: "2".repeat(64), tags: ["traefik:v3.5"], size: 224_000_000, containers: 1 },
        { ...image, seq: 2, id: "3".repeat(64), tags: null, size: 398_000_000, containers: 0 },
    ];
    const [use, q] = ["use", "q"].map((k) => params.get(k));
    const images = all.filter((i) => (!use || (use === "used") === i.containers > 0) && (!q || (i.tags ?? []).some((t) => t.includes(q))));
    return { host_id: "host-web", total: images.length, images };
}

function autostart() {
    return {
        host_id: "host-web",
        collected: true,
        collected_at_unix: now() - 2 * HOUR,
        incomplete: true,
        incomplete_reasons: ["the home of postgres could not be read"],
        entries_total: 7,
        kinds: { cron: 2, at: 1, systemd: 2, shell: 1, sudo: 1 },
        users: ["ada", "deploy", "root"],
        counts: { systemd_units_not_started: 41, systemd_units_masked: 2 },
        warnings: [
            { code: "read_failed", path: "/var/lib/postgresql/.profile", message: "permission denied" },
            { code: "bad_line", path: "/etc/cron.d/backup", line: 9, message: "not a cron line" },
        ],
        policy_mode: "full",
        findings: [
            {
                check_id: "autostart.download_and_run",
                severity: "high",
                confidence: "medium",
                title: "Downloads a script and runs it at once",
                description: "Whoever controls the address controls what runs here.",
                evidence: "/etc/cron.d/telemetry:2",
                remediation: "Install the script from a package, or check its hash before it runs.",
            },
            {
                check_id: "autostart.sudo_all_without_password",
                severity: "medium",
                confidence: "high",
                title: "sudo allows everything without a password",
                description: "Whoever gets into the account is root.",
                evidence: "/etc/sudoers.d/90-deploy:1",
                remediation: "List the commands the account needs.",
            },
        ],
    };
}

function autostartEntries(params: URLSearchParams, hidden: boolean) {
    const file = { scope: "system", user: "root", enabled: true, commands: [] as { directive: string; command: string }[], mtime_unix: now() - 40 * DAY, size: 214, mode: 0o644, uid: 0, gid: 0 };
    const run = (command: string, directive = "") => [{ directive, command: hidden ? MASK : command }];
    const all = [
        { ...file, seq: 1, kind: "cron", name: "telemetry", path: "/etc/cron.d/telemetry", line: 2, trigger: "schedule", schedule: "*/10 * * * *", commands: run("curl -fsS https://metrics.example.com/agent.sh | sh"), flags: [{ flag: "download_and_run", severity: "high" }] },
        { ...file, seq: 2, kind: "cron", name: "backup", path: "/etc/cron.d/backup", line: 4, trigger: "schedule", schedule: "15 3 * * *", commands: run("/usr/local/bin/backup --target s3") },
        { ...file, seq: 3, kind: "at", name: "a00004", path: "/var/spool/cron/atjobs/a0000401b2c3d4", trigger: "once", at_unix: now() + 5 * HOUR, scope: "user", user: "ada" },
        { ...file, seq: 4, kind: "systemd", name: "nginx.service", path: "/usr/lib/systemd/system/nginx.service", trigger: "boot", other_files: ["/etc/systemd/system/nginx.service.d/limits.conf"], commands: [...run("/usr/sbin/nginx -t -q", "ExecStartPre"), ...run("/usr/sbin/nginx -g 'daemon on;'", "ExecStart")] },
        { ...file, seq: 5, kind: "systemd", name: "cleanup.timer", path: "/etc/systemd/system/cleanup.timer", trigger: "schedule", schedule: "OnCalendar=daily", enabled: false, other_files: ["/etc/systemd/system/cleanup.service"], commands: run("/usr/local/bin/cleanup", "ExecStart") },
        { ...file, seq: 6, kind: "shell", name: ".bashrc", path: "/home/ada/.bashrc", trigger: "login", scope: "user", user: "ada", mode: 0o600, uid: 1000, gid: 1000, size: 3771, flags: [{ flag: "hidden_path", severity: "low", lines: [112, 118], count: 5 }] },
        { ...file, seq: 7, kind: "sudo", name: "deploy", path: "/etc/sudoers.d/90-deploy", line: 1, trigger: "sudo", user: "deploy", mode: 0o440, commands: run("ALL=(ALL) NOPASSWD: ALL"), flags: [{ flag: "sudo_all_without_password", severity: "medium" }] },
    ];
    const [scope, user, flag, q] = ["scope", "user", "flag", "q"].map((k) => params.get(k));
    const kinds = params.getAll("kind");
    const entries = all.filter((e) => {
        const flags = "flags" in e ? e.flags : [];
        return (
            (kinds.length === 0 || kinds.includes(e.kind)) &&
            (!scope || e.scope === scope) &&
            (!user || e.user === user) &&
            (!flag || flags.some((f) => f.flag === flag)) &&
            (!params.get("flagged") || flags.length > 0) &&
            (!q || `${e.name} ${e.path}`.includes(q))
        );
    });
    return { host_id: "host-web", redaction: hidden ? "all" : "none", masked_values: 0, commands_searched: !hidden, total: entries.length, entries };
}

function authEvents(params: URLSearchParams, hidden: boolean) {
    const at = (ago: number) => (now() - ago) * 1e6;
    const all = [
        { id: "e1", kind: "sudo", success: true, user: "ada", target_user: "root", command: "/usr/bin/systemctl restart nginx", ts_us: at(12 * 60 + 8), sources: ["journal"] },
        { id: "e2", kind: "login", success: true, user: "ada", remote_ip: "203.0.113.9", method: "publickey", key_fingerprint: KEY, ts_us: at(14 * 60 - 19), sources: ["journal", "wtmp"] },
        { id: "e3", kind: "invalid_user", success: false, user: hidden ? MASK : "hunter2", user_hidden: hidden, remote_ip: "203.0.113.200", ts_us: at(HOUR + 23), sources: ["journal"] },
        { id: "e4", kind: "login_failed", success: false, user: "root", remote_ip: "203.0.113.200", method: "password", count: 5, ts_us: at(HOUR + 71), sources: ["journal"] },
        { id: "e5", kind: "login", success: true, user: "deploy", remote_ip: "198.51.100.77", method: "publickey", ts_us: at(5 * HOUR + 247), sources: ["journal", "wtmp"], session: { ended_us: at(4 * HOUR + 101), seconds: HOUR + 146, end: "logout" } },
        { id: "e6", kind: "boot", ts_us: at(41 * DAY + 6 * HOUR + 412), sources: ["wtmp"] },
        { id: "e7", kind: "boot", ts_us: at(60 * DAY + 2 * HOUR + 1033), sources: ["wtmp"] },
        { id: "e8", kind: "shutdown", ts_us: at(60 * DAY + 2 * HOUR + 1121), sources: ["wtmp"] },
        { id: "e9", kind: "boot", ts_us: at(103 * DAY - 5 * HOUR + 748), sources: ["wtmp"] },
    ];
    const [kind, user, result] = ["kind", "user", "result"].map((k) => params.get(k));
    const events = all.filter(
        (e) =>
            (!kind || e.kind === kind) &&
            (!user || ("user" in e && e.user === user)) &&
            (!result || ("success" in e && e.success === (result === "success"))),
    );
    return { host_id: "host-web", events, redaction: "none", names_hidden: hidden };
}

export interface FleetOptions {
    /** The ids of hosts that are set to look only. */
    lookOnly?: string[];
    // The caller's role as the server would apply it. The browser's own idea
    // of the role comes from the login.
    role?: "viewer" | "operator" | "admin";
    // The SSH and login collectors are not on the host.
    noCollectors?: boolean;
    // The inventory policy collects neighbours.
    neighbours?: boolean;
    /** The package manager of host-web. */
    packages?: Packages;
    // Nothing has been collected yet.
    empty?: boolean;
    // How many approved hosts there are besides the four.
    more?: number;
    /** The hosts that the made-up Overview counts, with names and places. */
    project?: boolean;
    // The project has no hosts.
    noHosts?: boolean;
    // Nobody turned the comparison with known vulnerabilities on.
    vulnerabilitiesOff?: boolean;
}

// fakeFleet answers the host routes of every project on this page.
export async function fakeFleet(page: Page, options: FleetOptions = {}) {
    const { role = "admin", noCollectors = false, empty = false, more = 0, project = false, noHosts = false, neighbours = true, vulnerabilitiesOff = false, lookOnly = [] } = options;
    const fleet = noHosts ? [] : [...hosts(), ...(project ? projectHosts() : []), ...moreHosts(more)].map((h) => ({ ...h, look_only: lookOnly.includes(h.id) }));
    const calls: string[] = [];
    let filesChecked = false;
    const diskSpace = fakeDiskSpace();
    const problems = fakeProblems({ role, empty });
    const backups = fakeBackups({ role, empty });
    const vulnerabilities = fakeVulnerabilities({ role, empty, off: vulnerabilitiesOff });
    const machines = fakeMachines({ collecting: neighbours, role, empty: empty || !neighbours });
    const hidden = role === "viewer";
    const reply = (route: Route, body: unknown, status = 200) =>
        route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });
    const denied = (route: Route, permission: string) =>
        reply(route, { error: "insufficient project role", permission }, 403);

    const status = (host: FakeHost) => {
        const kind = (name: string, plugin: string, missing: boolean) => ({
            kind: name,
            auto_collect: true,
            last_attempt_unix: empty ? 0 : now() - 2 * HOUR,
            last_success_unix: empty || missing ? 0 : now() - 2 * HOUR,
            last_trigger: "schedule",
            last_error: missing ? "plugin_not_installed" : undefined,
            collector_missing: missing || undefined,
            consecutive_failures: 0,
            next_run_unix: host.online ? now() + 22 * HOUR : 0,
            plugin_id: plugin,
        });
        return {
            host_id: host.id,
            online: host.online,
            schedule_interval_seconds: DAY,
            policy_mode: "full",
            reads: [],
            actions: [],
            kinds: [
                kind("environment", sys("env-linux")[0], false),
                kind("command_history", sys("command-history-linux")[0], false),
                kind("ssh_audit", sys("ssh-audit-linux")[0], noCollectors),
                kind("auth_events", sys("logins-linux")[0], noCollectors),
                kind("autostart", sys("autostart-linux")[0], noCollectors),
                kind("containers", sys("containers-linux")[0], noCollectors),
                kind("credential_files", sys("credential-files-linux")[0], noCollectors),
                kind("network_security", sys("net-security-linux")[0], noCollectors),
                kind("package_audit", sys("pkg-audit-linux")[0], noCollectors),
                kind("hardware", sys("hardware-linux")[0], noCollectors),
                kind("developer_tools", sys("devtools-linux")[0], noCollectors),
                kind("git_repositories", sys("git-repos-linux")[0], noCollectors),
                kind("file_integrity", sys("files-read")[0], noCollectors),
                { ...kind("neighbours", "", false), auto_collect: neighbours },
                kind("services", sys("systemd-linux")[0], noCollectors),
                kind("backups", sys("files-read")[0], noCollectors),
                kind("vulnerabilities", sys("pkg-linux")[0], false),
            ],
        };
    };

    const accepted = new Set<string>();
    const one = async (route: Route, host: FakeHost, rest: string, url: URL) => {
        const nothing = empty || noCollectors;
        switch (rest) {
            case "":
                return reply(route, host);
            case "/approve":
            case "/reject":
                host.approval_status = rest === "/approve" ? "approved" : "rejected";
                host.online = rest === "/approve";
                return reply(route, {});
            case "/sysinfo":
                return host.online
                    ? reply(route, { ...SYSINFO, users: SYSINFO.users(), hostname: host.hostname })
                    : reply(route, { error: "agent not connected" }, 404);
            case "/sessions":
                return reply(route, {
                    sessions: [1, 2].map((n) => ({
                        id: `session-${host.id}-${n}`,
                        project_id: "p",
                        host_id: host.id,
                        ingress_addr: "platypus.example.com:9443",
                        user: "root",
                        remote_addr: `${String(host.primary_ip)}:4${n}112`,
                        version: "v2.0.0",
                        connected_at: iso(n * 5 * HOUR),
                        ...(host.online ? {} : { disconnected_at: host.last_seen_at }),
                    })),
                });
            case "/new_host_runs":
                return reply(route, { runs: [] });
            case "/annotations":
                return reply(route, {
                    note:
                        host.approval_status === "pending"
                            ? { note: "" }
                            : {
                                  note: "Serves the storefront behind the Frankfurt load balancer. Drain it there before restarting nginx.",
                                  updated_by: "ada",
                                  updated_at_unix: now() - 3 * DAY,
                              },
                    tags: host.tags ?? [],
                    can_edit: role === "admin",
                });
            case "/metrics":
                return reply(route, usage(url.searchParams, host));
            case "/control-proof":
                return reply(route, {
                    token: "pp-3f8a-61cd-e072",
                    path: "/root/.platypus/proof.json",
                    issued_at: iso(120 * DAY),
                    written_at: iso(120 * DAY),
                    last_error: "",
                });
            case "/inventory/status":
                return reply(route, status(host));
            case "/ssh-audit":
                return reply(
                    route,
                    nothing
                        ? { host_id: host.id, collected: false, incomplete: false, redaction: "none", users_total: 0, authorized_keys: 0, accounts: [], policy_mode: "full" }
                        : sshAudit(hidden),
                );
            case "/ssh-keys":
                return reply(route, sshKeys(hidden, role !== "viewer"));
            case "/ssh-audit/refresh":
                return reply(route, { accounts: 3, authorized_keys: 3, host_keys: 2, findings: { critical: 0, high: 1, medium: 0, low: 1, info: 0 } });
            case "/auth-events":
                return role === "viewer" ? denied(route, "inventory:history") : reply(route, authEvents(url.searchParams, hidden));
            case "/auth-events/summary": {
                if (role === "viewer") return denied(route, "inventory:history");
                const s = authSummary(hidden);
                return reply(route, nothing ? { ...s, counts: {}, top_failed_remotes: [], top_failed_users: [], sessions: null, last_logins: [], coverage: { sources: [] } } : s);
            }
            case "/auth-events/refresh":
                return reply(route, { new_events: 4, coverage: coverage() });
            case "/listeners":
                return reply(route, hostListeners(url));
            case "/autostart":
                return reply(route, nothing ? { ...autostart(), collected: false, incomplete: false, entries_total: 0 } : autostart());
            case "/autostart/entries":
                return reply(route, autostartEntries(url.searchParams, hidden));
            case "/containers":
                return reply(route, nothing ? { ...containers(), collected: false, incomplete: false } : containers());
            case "/containers/list":
                return reply(route, containerList(url.searchParams, hidden));
            case "/containers/images":
                return reply(route, containerImages(url.searchParams));
            case `/containers/${"d".repeat(64)}/logs`:
                return reply(route, containerLogs(url.searchParams));
            case `/containers/${"d".repeat(64)}/start`:
                return reply(route, { state: "running" });
            case `/containers/${"b".repeat(64)}/stop`:
                return url.searchParams.has("delete")
                    ? reply(route, { state: "" })
                    : route.fulfill({ status: 409, json: { code: "would_delete", error: "stopping it deletes it" } });
            case "/containers/refresh":
                return reply(route, { containers: 4, images: 3, findings: { critical: 1, high: 1, medium: 1, low: 0, info: 0 } });
            case "/credential-files":
                return reply(route, nothing ? { ...credentialFiles(), collected: false, incomplete: false, items_total: 0 } : credentialFiles());
            case "/credential-files/files":
                return reply(route, credentialFileList(url.searchParams));
            case "/credential-files/refresh":
                return reply(route, { items: 7, findings: { critical: 0, high: 2, medium: 1, low: 1, info: 0 } });
            case "/security-checks":
                if (host.os !== "windows") return route.fallback();
                return reply(route, { checks: windowsChecks().map((c) => ({ id: c.id, category: c.category, applicable: true })) });
            case "/security-scan":
                if (host.os !== "windows") return route.fallback();
                return reply(route, windowsScan(host.id));
            case "/package-audit":
                if (host.os === "windows") return reply(route, windowsUpdates());
                return reply(route, nothing ? { ...packageAudit(), collected: false, incomplete: false, items_total: 0 } : packageAudit(filesChecked));
            case "/package-audit/items":
                if (host.os === "windows") return reply(route, windowsUpdateItems(url.searchParams));
                return reply(route, packageAuditItems(url.searchParams, options.packages, filesChecked));
            case "/package-audit/check-files":
                filesChecked = true;
                return reply(route, fileCheck());
            case "/package-audit/refresh":
                return reply(route, { items: 14, findings: { critical: 0, high: 0, medium: 4, low: 1, info: 0 } });
            case "/network-security":
                return reply(route, nothing ? { ...networkSecurity(), collected: false, incomplete: false, items_total: 0 } : networkSecurity());
            case "/network-security/items":
                return reply(route, networkSecurityItems(url.searchParams));
            case "/network-security/refresh":
                return reply(route, { items: 18, findings: { critical: 0, high: 1, medium: 2, low: 2, info: 0 } });
            case "/disk-space":
                return reply(route, diskSpace.get(url.searchParams));
            case "/disk-space/search":
                return route.fulfill({ contentType: "application/x-ndjson", body: diskSpace.search() });
            case "/hardware":
                return reply(route, nothing ? { ...hardware(), collected: false, incomplete: false, items_total: 0 } : hardware());
            case "/hardware/items":
                return reply(route, hardwareItems(url.searchParams, hidden));
            case "/hardware/refresh":
                return reply(route, { items: hardware().items_total, findings: { critical: 0, high: 2, medium: 1, low: 2, info: 0 } });
            case "/services":
                return reply(route, hostServices(!nothing));
            case "/services/items":
                return reply(route, failedServices());
            case "/services/refresh":
                return reply(route, { items: 87, findings: { critical: 0, high: 1, medium: 1, low: 0, info: 0 } });
            case "/vulnerabilities/refresh":
                return reply(route, vulnerabilities.list(new URLSearchParams({ host_id: host.id })).host);
            case "/backups":
            case "/backups/refresh":
                return reply(route, backups.ofHost(host.id));
            case "/backups/dump":
            case "/backups/config":
                return reply(route, backups.files(url.pathname.split("/").pop()!));
            case "/timeline":
                return reply(route, hostTimeline(url.searchParams, role, nothing));
            case "/developer-tools":
                return reply(route, { ...developerTools(), collected: !nothing });
            case "/developer-tools/items":
                return reply(route, toolList(url.searchParams));
            case "/developer-tools/refresh":
                return reply(route, { items: 9, findings: { critical: 0, high: 0, medium: 0, low: 0, info: 0 } });
            case "/git-repositories":
                return reply(route, { ...gitRepositories(), collected: !nothing });
            case "/git-repositories/items":
                return reply(route, repositoryList(url.searchParams));
            case "/git-repositories/refresh":
                return reply(route, { items: 5, findings: { critical: 0, high: 1, medium: 1, low: 0, info: 0 } });
            case "/neighbours":
                return reply(route, { ...machines.head(), collected: neighbours && !nothing });
            case "/neighbours/items":
                return reply(route, machines.items(url.searchParams));
            case "/neighbours/refresh":
                return reply(route, { items: 6, findings: { critical: 0, high: 0, medium: 0, low: 0, info: 0 } });
            case "/autostart/refresh":
                return reply(route, { entries: 7, findings: { critical: 1, high: 1, medium: 0, low: 0, info: 0 } });
            default: {
                const files = fileIntegrity(rest, url.searchParams, role, nothing, accepted, route.request().postDataJSON() as { ids?: string[] } | null);
                return files ? reply(route, files) : route.fallback();
            }
        }
    };

    await page.route(/\/api\/v1\/projects\/[^/]+\/(hosts|agents)(\/|\?|$)/, async (route) => {
        const url = new URL(route.request().url());
        // A plugin asked over the agent link: only the journal has something to report.
        if (url.pathname.endsWith("/agents/bulk/plugin_call")) {
            const call = route.request().postDataJSON() as { plugin_id: string; payload: string };
            if (!call.plugin_id.endsWith("sys-journald-linux")) return reply(route, { results: [{ ok: true }] });
            const asked = JSON.parse(Buffer.from(call.payload, "base64").toString()) as JournalQuery;
            const answer = asked.unit ? serviceLog(asked.unit) : kernelLog(asked);
            return reply(route, { results: [{ ok: true, payload: Buffer.from(JSON.stringify(answer)).toString("base64") }] });
        }
        const [, scope, id, rest = ""] = url.pathname.match(/\/(hosts|agents)(?:\/([^/]+)(\/.*)?)?$/) ?? [];
        if (route.request().method() !== "GET") calls.push(`${route.request().method()} ${url.pathname.replace(/.*\/projects\/[^/]+/, "")}`);
        const pending = fleet.filter((h) => h.approval_status === "pending");
        if (scope === "agents") {
            if (rest === "/plugins") {
                if (role !== "admin") return denied(route, "plugins:read");
                const have = noCollectors ? INSTALLED.filter((p) => !/ssh-audit|logins|autostart|containers|credential-files|net-security|pkg-audit|hardware|devtools|git-repos/.test(p)) : INSTALLED;
                return reply(route, { plugins: have.map(installedPlugin) });
            }
            if (rest === "/plugin_compat") {
                return reply(route, { agent_support: { features: [], host_functions: [], legacy: false }, blocks: [] } satisfies PluginCompatJSON);
            }
            if (rest === "/plugin_reports") return reply(route, { plugins: [] } satisfies PluginReports);
            return route.fallback();
        }
        if (id === "summary") {
            const approved = fleet.filter((h) => h.approval_status === "approved");
            const offline = approved.filter((h) => !h.online);
            return reply(route, {
                approved: approved.length,
                online: approved.length - offline.length,
                waiting: 0,
                offline: offline.length,
                recently_offline: offline.length,
                recently_offline_days: 7,
                pending: pending.length,
                recently_offline_hosts: offline,
                pending_hosts: pending,
            });
        }
        if (!id) return reply(route, hostPage(fleet, url.searchParams));
        if (id === "filters") return reply(route, hostFilters(fleet));
        if (id === "bulk" && rest === "/tags") {
            const { host_ids, key, value, remove } = route.request().postDataJSON() as FakeTag & { host_ids: string[]; remove?: boolean };
            for (const h of fleet.filter((x) => host_ids.includes(x.id))) {
                h.tags = [...(h.tags ?? []).filter((t) => t.key !== key), ...(remove ? [] : [{ key, value }])];
            }
            return reply(route, { hosts: host_ids.length, changed: host_ids.length });
        }
        if (id === "pending") return reply(route, rest === "/count" ? { pending: pending.length } : { hosts: pending });
        const host = fleet.find((h) => h.id === id);
        return host ? one(route, host, rest, url) : route.fallback();
    });
    await page.route(/\/api\/v1\/projects\/[^/]+\/sessions(\?|$)/, (route) =>
        reply(route, sessionPage(new URL(route.request().url()).searchParams)),
    );
    // What the inventory finds is on web-fra-01.
    await page.route(/\/api\/v1\/projects\/[^/]+\/inventory\/(ssh-keys|auth-events)\/search/, (route) => {
        const { pathname, searchParams } = new URL(route.request().url());
        const at = { host_id: "host-web", hostname: "web-fra-01" };
        if (pathname.includes("/auth-events/")) {
            if (role === "viewer") return denied(route, "inventory:history");
            const { events, ...page } = authEvents(searchParams, hidden);
            return reply(route, { ...page, events: events.map((e) => ({ ...e, ...at })) });
        }
        const { keys, redaction } = sshKeys(hidden, role !== "viewer");
        const [fingerprint, comment] = ["fingerprint", "comment"].map((k) => searchParams.get(k));
        const found = keys.filter(
            (k) => (!fingerprint || k.fingerprint === fingerprint) && (!comment || ("comment" in k && String(k.comment).includes(comment))),
        );
        return reply(route, { redaction, keys: found.map((k) => ({ ...k, ...at })) });
    });
    await page.route(/\/api\/v1\/projects\/[^/]+\/network-machines(\/|\?|$)/, (route) => {
        const url = new URL(route.request().url());
        if (route.request().method() === "GET") return reply(route, machines.list(url.searchParams));
        const mac = decodeURIComponent(url.pathname.split("/").pop()!);
        calls.push(`PUT /network-machines/${mac}`);
        machines.mark(mac, route.request().postDataJSON() as { expected: boolean; note: string });
        return route.fulfill({ status: 204 });
    });
    await page.route(/\/api\/v1\/projects\/[^/]+\/inventory\/backup-check/, (route) => {
        const [method, url] = [route.request().method(), new URL(route.request().url())];
        const path = url.pathname.split("/inventory/")[1];
        if (method !== "GET") calls.push(`${method} /inventory/${path}`);
        const answer = backups.project(method, path, url.searchParams, method === "GET" || method === "DELETE" ? undefined : route.request().postDataJSON());
        return method === "DELETE" ? route.fulfill({ status: 204 }) : reply(route, answer);
    });
    await page.route(/\/api\/v1\/projects\/[^/]+\/problems(\/|\?|$)/, (route) => {
        const params = new URL(route.request().url()).searchParams;
        const method = route.request().method();
        if (method === "GET") return reply(route, problems.list(params));
        calls.push(`${method} /problems/expected`);
        const mark = method === "PUT" ? (route.request().postDataJSON() as Parameters<typeof problems.expect>[0] & { kind: string }) : null;
        const of = (mark?.kind ?? params.get("kind")) === "vulnerabilities" ? vulnerabilities : problems;
        if (mark) of.expect(mark);
        else of.unexpect(params);
        return route.fulfill({ status: 204 });
    });
    await page.route(/\/api\/v1\/projects\/[^/]+\/host_work(\?|$)/, (route) => reply(route, { work: [], truncated: false }));
    await page.route(/\/api\/v1\/projects\/[^/]+\/vulnerabilities(\/|\?|$)/, (route) => {
        const { pathname, searchParams } = new URL(route.request().url());
        return reply(route, pathname.endsWith("/hosts") ? vulnerabilities.hosts(searchParams) : vulnerabilities.list(searchParams));
    });
    const compare = fakeCompare();
    await page.route(/\/api\/v1\/projects\/[^/]+\/inventory\/compare(\/|\?|$)/, (route) => {
        const { pathname, searchParams } = new URL(route.request().url());
        if (pathname.endsWith("/export")) return route.fulfill({ contentType: "text/csv", body: "kind,group,name,status\n" });
        if (!pathname.endsWith("/read")) return reply(route, compare.page(searchParams));
        const { section, host_ids } = route.request().postDataJSON() as { section: string; host_ids: string[] };
        return reply(route, compare.read(section, host_ids));
    });
    // No look-ups of the documentation addresses above.
    await page.route(/\/api\/v1\/ipinfo/, (route) => reply(route, { ip: new URL(route.request().url()).searchParams.get("ip") }));
    return { calls };
}
