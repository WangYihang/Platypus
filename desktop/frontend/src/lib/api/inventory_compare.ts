// Hosts side by side, from what the server has stored about them (#473).
import { authJSON } from "../auth";

import type { PageOf } from "./paging";
import { readEnded } from "./reads";
import type * as api from "./schema.gen";
import type { Refine } from "./refine";

export const MIN_COMPARE_HOSTS = 2;
export const MAX_COMPARE_HOSTS = 10;

// different; missing: a host is known not to have it; hidden: a value is
// masked, so it was not compared; unknown: the data does not say.
export type CompareStatus = api.CompareStatus;

export type ComparedHost = api.ComparedHost;

export type ComparedCell = api.ComparedCell;

export type ComparedRow = api.ComparedRow;

/** Rows come by status, in the order above, so differences are first. */
export type Comparison = Refine<PageOf<api.Comparison, "rows">, { counts: Record<CompareStatus, number> }>;

export interface CompareOpts {
    hosts: readonly string[];
    section: string;
    status?: readonly string[];
    q?: string;
}

const base = (pid: string) => `/api/v1/projects/${pid}/inventory/compare`;

export function compareParams({ hosts, section, status = [], q }: CompareOpts): URLSearchParams {
    const p = new URLSearchParams({ section });
    for (const h of hosts) p.append("host", h);
    for (const s of status) p.append("status", s);
    if (q) p.set("q", q);
    return p;
}

export async function compareHosts(pid: string, opts: CompareOpts, cursor?: string): Promise<Comparison> {
    const p = compareParams(opts);
    if (cursor) p.set("cursor", cursor);
    const { rows, ...page } = await authJSON<Omit<Comparison, "items"> & { rows: ComparedRow[] }>(`${base(pid)}?${p}`);
    return { items: rows, ...page };
}

/** One row that is cut, with whole values. */
export async function getComparedRow(pid: string, opts: Pick<CompareOpts, "hosts" | "section">, key: string): Promise<ComparedRow | undefined> {
    const p = compareParams(opts);
    p.set("row", key);
    return (await authJSON<{ rows: ComparedRow[] }>(`${base(pid)}?${p}`)).rows.at(0);
}

/** Reads packages, services or listeners from the agents and stores them, and
 *  waits for each. A host with an error keeps what was stored. */
export async function readHostLists(
    pid: string,
    section: string,
    hosts: readonly string[],
): Promise<{ hosts: { host_id: string; error?: string }[] }> {
    const answer = await authJSON<api.HostListsRead>(`${base(pid)}/read`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ section, host_ids: hosts }),
    });
    const ended = answer.hosts.map(async ({ host_id, error, reading }) => {
        if (reading) await readEnded(pid, host_id, reading).catch((e: Error) => (error = e.message));
        return { host_id, error };
    });
    return { hosts: await Promise.all(ended) };
}
