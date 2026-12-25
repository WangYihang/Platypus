import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import { DAY, HOUR, OPENED, iso, now } from "../world/time";
import type { ProjectData } from "../world/contract";
import { world } from "../world/current";
import { drift, unrest } from "../world/rhythm";
import { fleet, hostsIn } from "../world/world";
import { USER, VERSION } from "./about";
import { current } from "./alerts";
import { joined } from "./hosts";
import { HELD, PERMISSIONS } from "./permissions";
import { places } from "./places";
import { type Call, P, type Routes } from "./server";
import { sessions } from "./sessions";

/** When the project was made, and when its server was last started. */
export const STARTED = OPENED - 207 * DAY - 4 * HOUR - 1187;
const SERVER_STARTED = OPENED - 16 * DAY - 7 * HOUR - 2291;

const project = ({ id, name }: ProjectData): api.ProjectResponse => ({
    id, slug: id, name, created_at: iso(STARTED), created_by: USER.id, ai_summaries_enabled: false,
    log_forward_level: "warn", signs_server_certificate: true, host_count: hostsIn(id).length, online_count: online(hostsIn(id)).length,
});

const online = (hosts = fleet) => hosts.filter((h) => h.online);
const ref = (h: Host): api.StorageHostRef => ({ id: h.id, hostname: h.facts.name, alias: "", last_seen_at: iso(h.lastSeen()) });

function serverInfo(): api.ServerInfoResponse {
    return {
        version: VERSION, commit: "", date: "", git_repo: "", public_addr: "platypus.example.com:443", goroutines: 214 + Math.round(9 * drift(1, now(), 5)), cpu_percent: 1.4 * unrest(2, now()), mem_alloc_bytes: 61e6 * (1 + 0.3 * drift(3, now(), 40)),
        host_count: fleet.length, live_host_count: online().length, live_session_count: online().length, session_count: online().length,
        total_session_count: sessions.length, started_at: iso(SERVER_STARTED), started_at_unix: SERVER_STARTED,
    };
}

function summary(hosts: Host[]): api.HostSummary {
    const away = hosts.filter((h) => !h.online).map(ref);
    return {
        approved: hosts.length, online: online(hosts).length, offline: away.length, recently_offline: away.length, recently_offline_days: 7,
        recently_offline_hosts: away, pending: 0, pending_hosts: [],
    };
}

function topology({ at: { project: project_id = "" } }: Call): api.TopologySnapshot {
    const hosts = hostsIn(project_id);
    const at = iso(now());
    return {
        project_id, generated_at: at,
        mesh_nodes: [{ node_id: "server", kind: "self" }, ...online(hosts).map((h): api.TopologyNode => ({ node_id: h.agentID, kind: "agent", host_id: h.id, project_id }))],
        links: online(hosts).map((h) => ({ a: "server", b: h.agentID, up: true, rtt_ns: Math.round(h.latency() * 1e6) })),
        machines: hosts.map((h) => ({
            project_id, host_id: h.id, hostname: h.facts.name, fingerprint: "", approval_status: "approved" as const, os: h.os, online: h.online,
            first_seen_at: iso(joined(h)), last_seen_at: iso(h.lastSeen()),
            sessions: sessions.filter((s) => s.host_id === h.id && !s.disconnected_at).map((s) => ({ id: s.id, active: true, connected_at: s.connected_at, remote_addr: s.remote_addr, user: s.user, version: s.version })),
        })),
    };
}

const access = (): { permissions: api.PermissionAccess[] } => ({ permissions: PERMISSIONS.map(({ slug, description }) => ({ slug, description, held: HELD.includes(slug) })) });

export const projectRoutes: Routes = {
    "GET /api/v1/auth/info": (): api.AuthInfo => ({ product: "platypus", admin_bootstrapped: true, can_restore: false }),
    "POST /api/v1/ws/ticket": (): api.WsTicketResponse => ({ ticket: "demo" }),
    "GET /api/v1/info": serverInfo,
    "GET /api/v1/account/access": access,
    "GET /api/v1/projects": () => ({ projects: world.projects.map(project) }),
    "GET /api/v1/install/platforms": (): api.InstallPlatformsResponse => ({ channel: "stable", version: VERSION, platforms: ["amd64", "arm64"].map((arch) => ({ os: "linux", arch })) }),
    "GET /api/v1/ipinfo": ({ query }): api.Info => ({ ip: query.get("ip") ?? "" }),
    "GET /api/v1/transfers": (): api.TransferListResponse => ({ items: [] }),
    [`GET ${P}/transfers`]: (): api.TransferListResponse => ({ items: [] }),
    [`GET ${P}/hosts/summary`]: ({ at }) => summary(hostsIn(at.project)),
    [`GET ${P}/hosts/places`]: ({ at }) => places(hostsIn(at.project), current(at.project).filter((a) => a.state === "open")),
    [`GET ${P}/hosts/pending/count`]: () => ({ pending: 0 }),
    [`GET ${P}/hosts/pending`]: () => ({ hosts: [] }),
    [`GET ${P}/topology`]: topology,
    [`GET ${P}/topology/traffic`]: ({ at }): api.TopologyTraffic => ({ known: true, links: online(hostsIn(at.project)).map((h) => ({ node_id: h.agentID, from_host: Math.round(3800 * unrest(h.seed, now())), to_host: Math.round(620 * unrest(h.seed + 500, now())) })) }),
    [`GET ${P}/agent_upgrades/summary`]: (): api.UpgradeSummary => ({
        latest_agent_version: VERSION, affected_hosts: 0, online_affected_hosts: 0, held_back_hosts: 0, outdated_hosts: 0, held_back_plugin_count: 0, held_back_plugins: [], hosts: [],
    }),
};
