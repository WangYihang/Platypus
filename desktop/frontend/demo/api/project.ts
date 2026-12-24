import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import { hash } from "../world/random";
import { DAY, HOUR, OPENED, iso, now } from "../world/time";
import { PROJECT, fleet } from "../world/world";
import { HOST, P, type Routes } from "./server";

/** The release whose pages these are. */
export const VERSION = "v2.0.0";
export const USER: api.UserBody = { id: "user-ada", username: "ada", role: "operator" };

// What the pages of the demo can do. What needs more, such as a new host, is not offered.
const HELD = [
    "activity:read", "alerts:ack", "files:delete", "files:read", "files:write", "hosts:annotate", "hosts:exec", "hosts:read",
    "inventory:history", "inventory:read", "plugins:read",
];

const project = (): api.ProjectResponse => ({
    id: PROJECT, slug: PROJECT, name: "Office", created_at: iso(OPENED - 210 * DAY), created_by: USER.id, ai_summaries_enabled: false,
    log_forward_level: "off", signs_server_certificate: true, host_count: fleet.length, online_count: online().length,
});

const online = () => fleet.filter((h) => h.online);
const ref = (h: Host): api.StorageHostRef => ({ id: h.id, hostname: h.facts.name, alias: "", last_seen_at: iso(h.lastSeen()) });

function serverInfo(): api.ServerInfoResponse {
    return {
        version: VERSION, commit: "", date: "", git_repo: "", public_addr: "platypus.example.com:443", goroutines: 214, cpu_percent: 1.4, mem_alloc_bytes: 61e6,
        host_count: fleet.length, live_host_count: online().length, live_session_count: online().length, session_count: online().length,
        total_session_count: sessions.length, started_at: iso(OPENED - 12 * DAY), started_at_unix: OPENED - 12 * DAY,
    };
}

function summary(): api.HostSummary {
    const away = fleet.filter((h) => !h.online).map(ref);
    return {
        approved: fleet.length, online: online().length, offline: away.length, recently_offline: away.length, recently_offline_days: 7,
        recently_offline_hosts: away, pending: 0, pending_hosts: [],
    };
}

function places(): api.HostPlacesResult {
    const groups = Map.groupBy(fleet, placeID);
    return {
        database: true, no_address: { hosts: 0, online: 0 }, unknown: { hosts: 0, online: 0 },
        places: [...groups].map(([id, hosts]) => {
            const { city, province, country, code, lat, lon } = hosts[0]!.facts.place;
            return { id, city, province, country, country_code: code, lat, lon, precision: "city" as const, hosts: hosts.length, online: hosts.filter((h) => h.online).length };
        }),
    };
}

export const placeID = ({ facts: { place } }: Host) => `${place.code}|${place.province}|${place.city}`;

/** The connections of the agents: the open one of each, and earlier ones that ended for a moment. */
const sessions: api.SessionView[] = fleet.flatMap((h, n) => {
    const starts = [0, 1, 2, 3].map((i) => OPENED - Math.floor((i + hash(n, i)) * (5 + n) * HOUR) - (h.online ? 240 : 3 * HOUR + 600));
    return starts.map((at, i): api.SessionView => {
        const end = i === 0 ? h.facts.offlineSince : starts[i - 1]! - 9;
        return {
            id: `session-${h.facts.name}-${i}`, project_id: PROJECT, host_id: h.id, host_name: h.facts.name, group_dispatch: false,
            ingress_addr: "platypus.example.com:443", user: "root", remote_addr: `${h.facts.ip}:${41000 + n * 97 + i}`, version: VERSION, connected_at: iso(at),
            ...(end !== undefined && { disconnected_at: iso(end) }),
        };
    });
}).sort((a, b) => (a.connected_at < b.connected_at ? 1 : -1));

function sessionStats(): api.SessionStats {
    const since = now() - DAY;
    const recent = sessions.filter((s) => Date.parse(s.connected_at) / 1000 > since);
    const hour = Math.floor(now() / HOUR);
    const count = (id: string) => recent.filter((s) => s.host_id === id).length;
    return {
        since: iso(since), total: recent.length, live: online().length,
        hourly: Array.from({ length: 24 }, (_, i) => {
            const start = (hour - 23 + i) * HOUR;
            return { start: iso(start), count: recent.filter((s) => Math.floor(Date.parse(s.connected_at) / 1000 / HOUR) * HOUR === start).length };
        }),
        top_hosts: fleet.map((h) => ({ host_id: h.id, hostname: h.facts.name, alias: "", count: count(h.id) })).filter((h) => h.count > 0).sort((a, b) => b.count - a.count).slice(0, 5),
        recent: recent.slice(0, 5).map((s) => ({ session_id: s.id, host_id: s.host_id, hostname: s.host_name ?? "", alias: "", closed: !!s.disconnected_at, at: s.disconnected_at ?? s.connected_at })),
    };
}

function topology(): api.TopologySnapshot {
    const at = iso(now());
    return {
        project_id: PROJECT, generated_at: at,
        mesh_nodes: [{ node_id: "server", kind: "self" }, ...online().map((h): api.TopologyNode => ({ node_id: h.agentID, kind: "agent", host_id: h.id, project_id: PROJECT }))],
        links: online().map((h) => ({ a: "server", b: h.agentID, up: true, rtt_ns: h.facts.latency * 1e6 })),
        machines: fleet.map((h) => ({
            project_id: PROJECT, host_id: h.id, hostname: h.facts.name, fingerprint: "", approval_status: "approved" as const, os: "linux", online: h.online,
            first_seen_at: iso(h.facts.bootedAt), last_seen_at: iso(h.lastSeen()),
            sessions: sessions.filter((s) => s.host_id === h.id && !s.disconnected_at).map((s) => ({ id: s.id, active: true, connected_at: s.connected_at, remote_addr: s.remote_addr, user: s.user, version: s.version })),
        })),
    };
}

const access = (): { permissions: api.PermissionAccess[] } => ({ permissions: HELD.map((slug) => ({ slug, description: slug, held: true })) });

export const projectRoutes: Routes = {
    "GET /api/v1/auth/info": (): api.AuthInfo => ({ product: "platypus", admin_bootstrapped: true }),
    "POST /api/v1/ws/ticket": (): api.WsTicketResponse => ({ ticket: "demo" }),
    "GET /api/v1/info": serverInfo,
    "GET /api/v1/account/access": access,
    "GET /api/v1/projects": () => ({ projects: [project()] }),
    "GET /api/v1/install/platforms": (): api.InstallPlatformsResponse => ({ channel: "stable", version: VERSION, platforms: ["amd64", "arm64"].map((arch) => ({ os: "linux", arch })) }),
    "GET /api/v1/ipinfo": ({ query }): api.Info => ({ ip: query.get("ip") ?? "" }),
    [`GET ${P}/recordings`]: (): api.RecordingPage => ({ items: [], total: 0, recording_enabled: false, retention_days: 0 }),
    "GET /api/v1/transfers": (): api.TransferListResponse => ({ items: [] }),
    [`GET ${P}/transfers`]: (): api.TransferListResponse => ({ items: [] }),
    [`GET ${P}/hosts/summary`]: summary,
    [`GET ${P}/hosts/places`]: places,
    [`GET ${P}/hosts/pending/count`]: () => ({ pending: 0 }),
    [`GET ${P}/hosts/pending`]: () => ({ hosts: [] }),
    [`GET ${P}/sessions/stats`]: sessionStats,
    [`GET ${HOST}/sessions`]: ({ at }) => ({ sessions: sessions.filter((s) => s.host_id === at.host) }),
    [`GET ${P}/topology`]: topology,
    [`GET ${P}/topology/traffic`]: (): api.TopologyTraffic => ({ known: false, links: [] }),
    [`GET ${P}/security-findings/summary`]: (): api.FindingsSummary => ({ critical: 0, high: 0, hosts: 0, categories: [], scanned_hosts: fleet.length }),
    [`GET ${P}/agent_upgrades/summary`]: (): api.UpgradeSummary => ({
        latest_agent_version: VERSION, affected_hosts: 0, online_affected_hosts: 0, held_back_hosts: 0, outdated_hosts: 0, held_back_plugin_count: 0, held_back_plugins: [], hosts: [],
    }),
    [`GET ${P}/bulk_tasks`]: (): api.BulkTasksResponse => ({ tasks: [] }),
    [`GET ${P}/activities`]: (): api.ListActivitiesResponse => ({ items: [], total: 0 }),
};
