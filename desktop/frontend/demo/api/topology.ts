import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import { unrest } from "../world/rhythm";
import { DAY, iso, now } from "../world/time";
import { hostsIn } from "../world/world";
import { joined } from "./hosts";
import { linksOf } from "./links";
import { type Call, P, type Routes } from "./server";
import { sessions } from "./sessions";

const online = (hosts: Host[]) => hosts.filter((h) => h.online);

function topology({ at: { project: project_id = "" } }: Call): api.TopologySnapshot {
    const hosts = hostsIn(project_id);
    const at = iso(now());
    const next = (h: Host) => hosts.find((o) => o.online && o.facts.name === linksOf(h)[0]?.through)?.agentID ?? "server";
    return {
        project_id, generated_at: at,
        mesh_nodes: [{ node_id: "server", kind: "self" }, ...online(hosts).map((h): api.TopologyNode => ({ node_id: h.agentID, kind: "agent", host_id: h.id, project_id }))],
        links: online(hosts).map((h) => ({ a: next(h), b: h.agentID, up: true, rtt_ns: Math.round(h.latency() * 1e6) })),
        machines: hosts.map((h) => ({
            project_id, host_id: h.id, hostname: h.facts.name, fingerprint: "", approval_status: "approved" as const, os: h.os, online: h.online,
            first_seen_at: iso(joined(h)), last_seen_at: iso(h.lastSeen()),
            sessions: sessions.filter((s) => s.host_id === h.id && !s.disconnected_at).map((s) => ({ id: s.id, active: true, connected_at: s.connected_at, remote_addr: s.remote_addr, user: s.user, version: s.version })),
        })),
    };
}

function history({ at, query }: Call): api.TopologyHistory {
    const hosts = hostsIn(at.project);
    const to = Date.parse(query.get("to") ?? "") / 1000 || now();
    const from = Date.parse(query.get("from") ?? "") / 1000 || to - DAY;
    const idOf = (name: string) => hosts.find((h) => h.facts.name === name)!.id;
    const other = hosts[0]?.project.relayed?.instead;
    return {
        from: iso(from), to: iso(to),
        networks: Object.fromEntries(hosts.map((h) => [h.id, h.facts.ip.replace(/\d+$/, "0/24")])),
        links: hosts.flatMap((h) => {
            const before = linksOf(h).filter((l) => l.start < to).reverse();
            // The last one from before, and all since then.
            const first = Math.max(0, before.findLastIndex((l) => l.start < from));
            return before.slice(first).map(({ start, end, through, why }): api.PastLink => ({
                host_id: h.id, ...(through ? { way: "host", via: idOf(through) } : { way: "direct" }), why, start: iso(start),
                ...(end !== undefined && { end: iso(end), ended_by: "agent" }), rtt_ms: Math.round(h.latency()) + (through && through === other ? 24 : 0),
            }));
        }),
    };
}

export const topologyRoutes: Routes = {
    [`GET ${P}/topology`]: topology,
    [`GET ${P}/topology/history`]: history,
    [`GET ${P}/topology/traffic`]: ({ at }): api.TopologyTraffic => ({ known: true, links: online(hostsIn(at.project)).map((h) => ({ node_id: h.agentID, from_host: Math.round(3800 * unrest(h.seed, now())), to_host: Math.round(620 * unrest(h.seed + 500, now())) })) }),
};
