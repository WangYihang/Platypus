// Fleet-wide inventory search and export (#464).
import { WAIT } from "../answer";
import { authFetch, authJSON } from "../auth";

import type { PageOf } from "./paging";
import type * as api from "./schema.gen";

export interface EnvSearchOpts {
    name?: string;
    value?: string;
    exact?: boolean;
    source?: "" | "process" | "file";
    hosts?: readonly string[];
    limit?: number;
    cursor?: string;
}

export type EnvMatch = api.EnvMatch;

export type EnvSearchPage = PageOf<api.EnvSearchResult, "matches">;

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

export type HistoryMatch = api.HistoryMatch;

export type HistorySearchPage = PageOf<Omit<api.HistorySearchResult, "limit">, "entries">;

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
    const { matches, ...page } = await authJSON<api.EnvSearchResult>(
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
    const { entries, limit, ...page } = await authJSON<api.HistorySearchResult>(`${base(pid)}/command-history/search?${historySearchParams({ ...opts, offset })}`);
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
    const r = await authFetch(`${base(pid)}/${kind}/export?${p}`, { waitMs: WAIT.none });
    return { blob: await r.blob(), truncated: r.headers.get("X-Inventory-Truncated") === "true" };
}
