// What the plugins Databases and Web servers say of a host: read from its processes and files, with
// the names and limits of plugins/system/sys-databases-linux and sys-web-servers-linux.

import { bytesOf } from "../world/files";
import type { Host } from "../world/host";
import { type Directive, absolute, nginxOf } from "../world/nginx";
import { packageOf } from "../world/packages";
import { PGDG } from "../world/parts/postgres";
import { DAY, now } from "../world/time";
import { fleet } from "../world/world";
import { certificateEnds } from "./network_security";

const percent = (part: number, of: number) => (of === 0 ? 0 : Math.round((part * 10_000) / of) / 100);
const level = (value: number, warning: number, critical: number) => (value >= critical ? "critical" : value >= warning ? "warning" : "ok");
const upstream = (h: Host, name: string) => packageOf(h, name)?.version.replace(/^\d+:|-.*$/g, "") ?? "";

const LIMIT = 100;
const SOCKET = "/run/postgresql:5432";
const isUp = (ip: string) => fleet.some((h) => h.facts.ip === ip && h.online && h.service("postgresql")?.state === "active");

export function databases(h: Host) {
    if (h.service("postgresql")?.state !== "active") return { servers: [], replication: [], sizes: [], notes: [{ about: "PostgreSQL, MySQL, MariaDB, Redis", note: "none_running" }] };
    const said = h.processes().map((p) => p.command);
    const connections = said.filter((c) => /^postgres: .* idle$/.test(c)).length;
    const of = { server: "postgresql", address: SOCKET };
    const peer = (pattern: RegExp) => said.flatMap((c) => pattern.exec(c)?.[1] ?? [])[0];
    const [primary, replica] = [peer(/walreceiver streaming from (\S+)/), peer(/walsender \S+ ([\d.]+)/)];
    const base = h.files.dir(`${PGDG.home}/${PGDG.data}/base`);
    return {
        servers: [{ level: level(percent(connections, LIMIT), 80, 95), server: of.server, version: upstream(h, "postgresql-17"), address: SOCKET, role: primary ? "replica" : "primary", connections, max_connections: LIMIT, connections_percent: percent(connections, LIMIT) }],
        replication: [
            ...(primary ? [{ level: isUp(primary) ? "ok" : "warning", ...of, replica: "this_server", state: isUp(primary) ? "streaming" : "not_receiving", delay_seconds: 0, delay_bytes: null }] : []),
            ...(replica && isUp(replica) ? [{ level: "ok", ...of, replica: `${replica} 17/main`, state: "streaming", delay_seconds: 0, delay_bytes: 0 }] : []),
        ],
        sizes: [...base.entries].flatMap(([name, node]) => (node.kind === "file" ? [{ ...of, name, size_bytes: node.size }] : [])).sort((a, b) => b.size_bytes - a.size_bytes),
        notes: [],
    };
}

const argsOf = (block: Directive[], name: string) => block.filter((d) => d.name === name).map((d) => d.args);
/** A configuration may have a password in quotes, so the plugin leaves out what is in them. */
const unquoted = (text: string) => text.replace(/".*"/s, "…");

function requests(h: Host, log: string) {
    const file = h.files.find(log);
    if (file?.kind !== "file") return [];
    const lines = [...new TextDecoder().decode(bytesOf(file, 0, file.size)).matchAll(/\[([^\]]+)\] "[^"]*" (\d{3}) /g)].map(([, at, status]) => ({ at: Date.parse(at!) / 1000, status: Number(status) })).filter((l) => l.at >= now() - DAY);
    const errors = lines.filter((l) => l.status >= 500).length;
    const share = percent(errors, lines.length);
    return [{ level: share >= 5 && errors >= 10 ? "critical" : share >= 1 ? "warning" : "ok", server: "nginx", log, since_unix: Math.floor(lines[0]?.at ?? now() - DAY), requests: lines.length, errors_5xx: errors, errors_percent: share }];
}

export function webServers(h: Host) {
    const running = h.service("nginx")?.state === "active";
    const { http, problem } = nginxOf(h);
    const servers = http.filter((d) => d.name === "server").map((d) => d.block);
    const sites = servers.map((block) => ({ server: "nginx", names: argsOf(block, "server_name").flat(), addresses: argsOf(block, "listen").map(([at, ...more]) => `${at}${more.includes("ssl") ? " (TLS)" : ""}`) }));
    const files = new Map(servers.flatMap((block) => argsOf(block, "ssl_certificate").map(([file = ""]) => [absolute(file), argsOf(block, "server_name").flat()] as const)));
    const known = h.role.certificate;
    const certificates = [...files].flatMap(([file, names]) => {
        const ends = known?.path === file && h.files.find(file) ? certificateEnds(known.daysLeft) : undefined;
        return ends ? [{ level: level(-(ends - now()) / DAY, -14, 0), names, ends_unix: ends, file }] : [];
    });
    const wrong = running ? problem : undefined;
    return {
        servers: [{
            level: wrong ? "critical" : running ? "ok" : "warning", server: "nginx", version: upstream(h, "nginx"), running, configuration: running ? (wrong ? "invalid" : "valid") : "not_tested",
            problem: wrong ? unquoted(wrong.text) : "", where: wrong?.place ?? "",
        }],
        sites, certificates, requests: argsOf(http, "access_log").flatMap(([log = ""]) => requests(h, log)),
        notes: [...(running ? [] : [{ about: "nginx -t", note: "test_needs_nginx_running" }]), ...[...files.keys()].filter((f) => !h.files.find(f)).map((about) => ({ about, note: "missing" }))],
    };
}
