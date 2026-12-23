import { authJSON } from "../auth";
import type * as api from "./schema.gen";

// Mirrors topologySnapshot of internal/api. `machines` are the hosts;
// `mesh_nodes` says which host a node is, and which is the server;
// `links` are the connections between nodes, in no direction, with
// their traffic.

export type TopologySysInfo = api.TopologySysInfo;

export type TopologySession = api.TopologySession;

export type TopologyMachine = api.TopologyMachine;

export type TopologyMeshNodeRef = api.TopologyMeshNodeRef;

export type TopologyLink = api.TopologyLink;

export type TopologySnapshot = api.TopologySnapshot;

export async function fetchTopologySnapshot(pid: string): Promise<TopologySnapshot> {
    return authJSON<TopologySnapshot>(`/api/v1/projects/${pid}/topology`);
}

export type TopologyLinkTraffic = api.TopologyLinkTraffic;
export type TopologyTraffic = api.TopologyTraffic;

export async function fetchTopologyTraffic(pid: string): Promise<TopologyTraffic> {
    return authJSON<TopologyTraffic>(`/api/v1/projects/${pid}/topology/traffic`);
}

export type LinkHistoryPoint = api.LinkHistoryPoint;

export interface HistoryOpts {
    since?: Date;
    until?: Date;
    max?: number;
}

function buildHistoryParams(opts: HistoryOpts): string {
    const p = new URLSearchParams();
    if (opts.since) p.set("since", opts.since.toISOString());
    if (opts.until) p.set("until", opts.until.toISOString());
    if (opts.max && opts.max > 0) p.set("max", String(opts.max));
    const s = p.toString();
    return s ? "?" + s : "";
}

export async function fetchLinkHistory(
    pid: string,
    a: string,
    b: string,
    opts: HistoryOpts = {},
): Promise<LinkHistoryPoint[]> {
    const j = await authJSON<{ points: LinkHistoryPoint[] }>(
        `/api/v1/projects/${pid}/topology/links/${encodeURIComponent(a)}/${encodeURIComponent(b)}/stats${buildHistoryParams(opts)}`,
    );
    return j.points;
}
