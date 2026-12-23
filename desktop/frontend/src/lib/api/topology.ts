import { authJSON } from "../auth";
import type * as api from "./schema.gen";

// Mirrors topologySnapshot of internal/api. `machines` are the hosts;
// `mesh_nodes` says which host a node is, and which is the server;
// `links` are the connections between nodes, in no direction, not
// with their traffic.

export type TopologySysInfo = api.TopologySysInfo;

export type TopologySession = api.TopologySession;

export type TopologyMachine = api.TopologyMachine;

export type TopologyNode = api.TopologyNode;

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
