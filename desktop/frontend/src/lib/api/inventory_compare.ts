// Hosts side by side, from what the server has stored about them (#473).
import { authJSON } from "../auth";

import type { InventoryRedaction } from "./hosts";
import type { Page } from "./paging";

export const MIN_COMPARE_HOSTS = 2;
export const MAX_COMPARE_HOSTS = 10;

// different; missing: a host is known not to have it; hidden: a value is
// masked, so it was not compared; unknown: the data does not say.
export type CompareStatus = "different" | "missing" | "hidden" | "unknown" | "same";

export interface ComparedHost {
    host_id: string;
    hostname: string;
    os?: string;
    /** False: nothing is stored, and the host does not count in the rows. */
    collected: boolean;
    collected_at_unix?: number;
    /** Such as the package manager. */
    source?: string;
    incomplete: boolean;
    notes?: string[];
}

export interface ComparedCell {
    state: "present" | "absent" | "unknown";
    values?: string[];
    /** How many more values there are; they were compared too. */
    values_omitted?: number;
    value_truncated?: boolean;
    /** The processes of one name that the values are from, if several. */
    count?: number;
    masked?: boolean;
    incomplete?: boolean;
}

export interface ComparedRow {
    kind?: string;
    group?: string;
    name: string;
    status: CompareStatus;
    /** Where values are cut: what to ask for the whole row with. */
    key?: string;
    /** In the order of the hosts. */
    cells: ComparedCell[];
}

/** Rows come by status, in the order above, so differences are first. */
export interface Comparison extends Page<ComparedRow> {
    section: string;
    hosts: ComparedHost[];
    /** Rows that match the search, on every page and of every status. */
    counts: Record<CompareStatus, number>;
    redaction: InventoryRedaction;
}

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

/** Reads packages, services or listeners from the agents and stores them.
 *  A host with an error keeps what was stored. */
export function readHostLists(
    pid: string,
    section: string,
    hosts: readonly string[],
): Promise<{ hosts: { host_id: string; error?: string }[] }> {
    return authJSON(`${base(pid)}/read`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ section, host_ids: hosts }),
    });
}
