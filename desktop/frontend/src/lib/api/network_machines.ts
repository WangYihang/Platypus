import { authFetch, authJSON } from "../auth";
import { auditAPI } from "./audits";
import { type Page, pagePath } from "./paging";

export type MachineState = "agent" | "expected" | "other_project" | "router" | "host_address" | "no_agent";

export interface MachineAddress {
    address: string;
    last_seen_unix: number;
}

/** What the project knows of a MAC (#490). */
export interface KnownMachine {
    // Software chose the MAC: it may have another one tomorrow.
    made_up?: boolean;
    // Absent when the project no longer keeps the machine.
    state?: MachineState;
    // The host with its MAC, or for host_address with its address.
    host_id?: string;
    host_name?: string;
    note?: string;
}

/** A machine as one host sees it through one of its cards. */
export interface HostNeighbour extends KnownMachine {
    mac: string;
    interface: string;
    addresses: MachineAddress[];
    router?: boolean;
    last_seen_unix: number;
}

export const hostNeighbours = auditAPI<HostNeighbour>("neighbours", "items");

export interface NetworkMachine extends KnownMachine {
    mac: string;
    addresses: MachineAddress[];
    router?: boolean;
    first_seen_unix: number;
    last_seen_unix: number;
    // First the host that saw it last; some of seen_by_total.
    seen_by: { id: string; name?: string }[];
    seen_by_total: number;
    marked_by?: string;
    marked_at_unix?: number;
}

export interface NetworkMachinesPage extends Page<NetworkMachine> {
    // Machines by state, with the search but not the states.
    counts: Partial<Record<MachineState, number>>;
    // All the project keeps, of limit.
    kept: number;
    limit: number;
    // A host of the project collects them.
    collecting: boolean;
    can_mark: boolean;
}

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
