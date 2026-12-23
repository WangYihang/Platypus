import { authFetch, authJSON } from "../auth";
import type * as api from "./schema.gen";

// Hosts that carry the connections of others to the server (#595).

export type RelayPolicy = api.RelayPolicy;

/** A command that installs an agent through a host that carries others. */
export type InstallThroughHost = api.InstallThroughHost;

const base = (projectID: string) => `/api/v1/projects/${encodeURIComponent(projectID)}`;
const put = (body: object) => ({ method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });

export async function getRelayPolicy(projectID: string): Promise<RelayPolicy> {
    return authJSON<RelayPolicy>(`${base(projectID)}/relay_policy`);
}

export async function setRelayPolicy(projectID: string, enabled: boolean): Promise<RelayPolicy> {
    return authJSON<RelayPolicy>(`${base(projectID)}/relay_policy`, put({ enabled }));
}

/** Never: the host carries nobody. */
export async function setHostRelay(projectID: string, hostID: string, never: boolean): Promise<void> {
    await authFetch(`${base(projectID)}/hosts/${encodeURIComponent(hostID)}/relay`, put({ never }));
}
