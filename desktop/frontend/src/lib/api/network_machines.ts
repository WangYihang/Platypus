import { authFetch, authJSON } from "../auth";
import { auditAPI } from "./audits";
import { type PageOf, pagePath } from "./paging";
import type * as api from "./schema.gen";
import type { Refine } from "./refine";

export type MachineState = NonNullable<api.NetworkMachine["state"]>;

export type MachineAddress = api.Address;

/** What the project knows of a MAC (#490). */
export type KnownMachine = Pick<api.Neighbour, "made_up" | "state" | "host_id" | "host_name" | "note">;

/** A machine as one host sees it through one of its cards. */
export type HostNeighbour = api.Neighbour;

export const hostNeighbours = auditAPI<HostNeighbour>("neighbours", "items");

export type NetworkMachine = api.NetworkMachine;

export type NetworkMachinesPage = Refine<PageOf<api.NetworkMachines, "machines">, { counts: Partial<Record<MachineState, number>> }>;

export interface NetworkMachinesQuery {
    state: readonly string[];
    q: string;
    sort: string;
    desc: boolean;
}

const base = (pid: string) => `/api/v1/projects/${pid}/network-machines`;

export async function listNetworkMachines(
    pid: string,
    { state, q, sort, desc }: NetworkMachinesQuery,
    cursor?: string,
): Promise<NetworkMachinesPage> {
    const params = new URLSearchParams(state.map((s) => ["state", s]));
    if (q) params.set("q", q);
    params.set("sort", sort);
    params.set("desc", String(desc));
    const { machines, ...page } = await authJSON<Omit<NetworkMachinesPage, "items"> & { machines: NetworkMachine[] }>(
        pagePath(`${base(pid)}?${params}`, { cursor }),
    );
    return { ...page, items: machines };
}

/** Says that a machine needs no agent, and what it is; or takes that back. */
export async function markNetworkMachine(pid: string, mac: string, body: { expected: boolean; note: string }): Promise<void> {
    await authFetch(`${base(pid)}/${encodeURIComponent(mac)}`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
    });
}
