import type * as api from "@/lib/api/schema.gen";
import type { Permission } from "@/lib/permissions";

import type { Host } from "../world/host";
import { DAY, HOUR, OPENED, iso, now } from "../world/time";
import { PROJECT, fleet } from "../world/world";
import { USER, VERSION } from "./about";
import { joined } from "./hosts";
import { places } from "./places";
import { P, type Routes } from "./server";
import { sessions } from "./sessions";

// The visitor is an administrator, so that every page can be seen.
const HELD: Permission[] = [
    "activity:read", "admin:roles", "admin:settings", "admin:users", "alerts:ack", "alerts:manage", "files:delete", "files:read", "files:write", "hosts:annotate", "hosts:enroll",
    "hosts:exec", "hosts:manage", "hosts:read", "hosts:scan", "hosts:upgrade", "inventory:accept", "inventory:history", "inventory:policy", "inventory:read", "inventory:refresh",
    "plugins:manage", "plugins:read", "projects:create", "projects:delete", "projects:settings", "rpc:invoke", "tunnels:open",
];

/** When the project was made, and when its server was last started. */
export const STARTED = OPENED - 207 * DAY - 4 * HOUR - 1187;
const SERVER_STARTED = OPENED - 16 * DAY - 7 * HOUR - 2291;

const project = (): api.ProjectResponse => ({
    id: PROJECT, slug: PROJECT, name: "Office", created_at: iso(STARTED), created_by: USER.id, ai_summaries_enabled: false,
    log_forward_level: "off", signs_server_certificate: true, host_count: fleet.length, online_count: online().length,
});

const online = () => fleet.filter((h) => h.online);
const ref = (h: Host): api.StorageHostRef => ({ id: h.id, hostname: h.facts.name, alias: "", last_seen_at: iso(h.lastSeen()) });

function serverInfo(): api.ServerInfoResponse {
    return {
        version: VERSION, commit: "", date: "", git_repo: "", public_addr: "platypus.example.com:443", goroutines: 214, cpu_percent: 1.4, mem_alloc_bytes: 61e6,
        host_count: fleet.length, live_host_count: online().length, live_session_count: online().length, session_count: online().length,
        total_session_count: sessions.length, started_at: iso(SERVER_STARTED), started_at_unix: SERVER_STARTED,
    };
}

function summary(): api.HostSummary {
    const away = fleet.filter((h) => !h.online).map(ref);
    return {
        approved: fleet.length, online: online().length, offline: away.length, recently_offline: away.length, recently_offline_days: 7,
        recently_offline_hosts: away, pending: 0, pending_hosts: [],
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
            first_seen_at: iso(joined(h)), last_seen_at: iso(h.lastSeen()),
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
    "GET /api/v1/transfers": (): api.TransferListResponse => ({ items: [] }),
    [`GET ${P}/transfers`]: (): api.TransferListResponse => ({ items: [] }),
    [`GET ${P}/hosts/summary`]: summary,
    [`GET ${P}/hosts/places`]: places,
    [`GET ${P}/hosts/pending/count`]: () => ({ pending: 0 }),
    [`GET ${P}/hosts/pending`]: () => ({ hosts: [] }),
    [`GET ${P}/topology`]: topology,
    [`GET ${P}/topology/traffic`]: (): api.TopologyTraffic => ({ known: false, links: [] }),
    [`GET ${P}/agent_upgrades/summary`]: (): api.UpgradeSummary => ({
        latest_agent_version: VERSION, affected_hosts: 0, online_affected_hosts: 0, held_back_hosts: 0, outdated_hosts: 0, held_back_plugin_count: 0, held_back_plugins: [], hosts: [],
    }),
    [`GET ${P}/bulk_tasks`]: (): api.BulkTasksResponse => ({ tasks: [] }),
};
