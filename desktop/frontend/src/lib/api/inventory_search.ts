// Fleet-wide inventory search and export (#464).
import { authFetch, authJSON } from "../auth";

import type { HostCommandHistoryEntry, InventoryRedaction } from "./hosts";
import type { Page } from "./paging";

export interface EnvSearchOpts {
    name?: string;
    value?: string;
    exact?: boolean;
    source?: "" | "process" | "file";
    hosts?: readonly string[];
    limit?: number;
    cursor?: string;
}

export interface EnvMatch {
    host_id: string;
    hostname: string;
    source: "process" | "file";
    pid?: number;
    process?: string;
    path?: string;
    user?: string;
    name: string;
    value: string;
    collected_at_unix: number;
}

export interface EnvSearchPage extends Page<EnvMatch> {
    hosts_scanned: number;
    redaction: InventoryRedaction;
}

export interface HistorySearchOpts {
    q?: string;
    user?: string;
    shell?: string;
    since?: number;
    until?: number;
    hosts?: readonly string[];
    limit?: number;
    offset?: number;
}

export interface HistoryMatch extends HostCommandHistoryEntry {
    hostname: string;
}

export interface HistorySearchPage extends Page<HistoryMatch> {
    /** Every match, but for those of this page that were withheld. */
    total: number;
    /** Matches of this page that only masked text would have shown. */
    withheld?: number;
    redaction: InventoryRedaction;
}

export type ExportFormat = "csv" | "json";
export type InventoryExport = "env" | "command-history" | "auth-events" | "compare";

function setIf(p: URLSearchParams, key: string, v: string | number | undefined) {
    if (v !== undefined && v !== "" && v !== 0) p.set(key, String(v));
}

export function envSearchParams(opts: EnvSearchOpts): URLSearchParams {
    const p = new URLSearchParams();
    setIf(p, "name", opts.name?.trim());
    setIf(p, "value", opts.value);
    if (opts.exact) p.set("exact", "true");
    setIf(p, "source", opts.source);
    setIf(p, "limit", opts.limit);
    setIf(p, "cursor", opts.cursor);
    for (const h of opts.hosts ?? []) p.append("host", h);
    return p;
}

export function historySearchParams(opts: HistorySearchOpts): URLSearchParams {
    const p = new URLSearchParams();
    setIf(p, "q", opts.q?.trim());
    setIf(p, "user", opts.user);
    setIf(p, "shell", opts.shell);
    setIf(p, "since", opts.since);
    setIf(p, "until", opts.until);
    setIf(p, "limit", opts.limit);
    setIf(p, "offset", opts.offset);
    for (const h of opts.hosts ?? []) p.append("host", h);
    return p;
}

const base = (pid: string) => `/api/v1/projects/${pid}/inventory`;

export async function searchProjectEnvironment(pid: string, opts: EnvSearchOpts): Promise<EnvSearchPage> {
    const { matches, ...page } = await authJSON<Omit<EnvSearchPage, "items"> & { matches: EnvMatch[] }>(
        `${base(pid)}/env/search?${envSearchParams(opts)}`,
    );
    return { items: matches, ...page };
}

/** This route pages by offset, which is the cursor here. */
export async function searchProjectCommandHistory(
    pid: string,
    opts: HistorySearchOpts,
    cursor?: string,
): Promise<HistorySearchPage> {
    const offset = Number(cursor ?? 0);
    const { entries, limit, ...page } = await authJSON<
        Omit<HistorySearchPage, "items"> & { entries: HistoryMatch[]; limit: number }
    >(`${base(pid)}/command-history/search?${historySearchParams({ ...opts, offset })}`);
    const next = offset + limit;
    return {
        items: entries,
        ...page,
        next_cursor: next < page.total + (page.withheld ?? 0) ? String(next) : undefined,
    };
}

/** Downloads an export of the current filters (bounded server-side:
 *  truncated says that there is more). */
export async function exportInventoryBlob(
    pid: string,
    kind: InventoryExport,
    params: URLSearchParams,
    format: ExportFormat,
): Promise<{ blob: Blob; truncated: boolean }> {
    const p = new URLSearchParams(params);
    p.delete("limit");
    p.delete("offset");
    p.set("format", format);
    const r = await authFetch(`${base(pid)}/${kind}/export?${p}`);
    if (!r.ok) throw new Error(`${r.status}: ${await r.text()}`);
    return { blob: await r.blob(), truncated: r.headers.get("X-Inventory-Truncated") === "true" };
}
