import { authFetch, authJSON } from "../auth";

// Port forwarding (#491): tunnels through a host, and what a project
// allows them.

/** Fixed targets, or a SOCKS proxy whose client names them. */
export type TunnelMode = "ports" | "socks";

export interface Tunnel {
    id: string;
    host_id: string;
    hostname: string;
    user_id: string;
    username: string;
    mode: TunnelMode;
    started_at: string;
}

/** A tunnel that waits for the CLI, which connects it with the code. */
export interface NewTunnel {
    id: string;
    code: string;
    expires_at: string;
}

export interface TunnelTarget {
    target: string;
    /** It includes a cloud metadata service. */
    metadata: boolean;
}

export interface TunnelPolicy {
    /** The server's own switch; both must be on. */
    server_enabled: boolean;
    enabled: boolean;
    targets: TunnelTarget[];
}

const base = (projectID: string) => `/api/v1/projects/${encodeURIComponent(projectID)}`;

const json = (method: string, body: object) => ({
    method,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
});

/** The caller's open tunnels; with projects:settings those of everyone. */
export async function listTunnels(projectID: string): Promise<Tunnel[]> {
    return (await authJSON<{ tunnels: Tunnel[] }>(`${base(projectID)}/tunnels`)).tunnels;
}

export async function openTunnel(projectID: string, host: string, mode: TunnelMode): Promise<NewTunnel> {
    return authJSON<NewTunnel>(`${base(projectID)}/tunnels`, json("POST", { host, mode }));
}

export async function endTunnel(projectID: string, id: string): Promise<void> {
    await authFetch(`${base(projectID)}/tunnels/${encodeURIComponent(id)}`, { method: "DELETE" });
}

export async function getTunnelPolicy(projectID: string): Promise<TunnelPolicy> {
    return authJSON<TunnelPolicy>(`${base(projectID)}/tunnel_policy`);
}

export async function setTunnelPolicy(projectID: string, enabled: boolean, targets: string[]): Promise<TunnelPolicy> {
    return authJSON<TunnelPolicy>(`${base(projectID)}/tunnel_policy`, json("PUT", { enabled, targets }));
}
