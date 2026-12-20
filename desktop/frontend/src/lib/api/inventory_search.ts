// Fleet-wide inventory search and export (#464).
import { authFetch, authJSON } from "../auth";

import type { HostCommandHistoryEntry, InventoryRedaction } from "./hosts";

export interface EnvSearchOpts {
    name?: string;
    value?: string;
    exact?: boolean;
    source?: "" | "process" | "file";
    hosts?: string[];
    limit?: number;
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

export interface EnvSearchResult {
    matches: EnvMatch[];
    hosts_scanned: number;
    truncated: boolean;
    limit: number;
    redaction: InventoryRedaction;
}

export interface HistorySearchOpts {
    q?: string;
    user?: string;
    shell?: string;
    since?: number;
    until?: number;
    hosts?: string[];
    limit?: number;
    offset?: number;
}

export interface HistoryMatch extends HostCommandHistoryEntry {
    hostname: string;
}

export interface HistorySearchResult {
    entries: HistoryMatch[];
    total: number;
    offset: number;
    limit: number;
    withheld?: number;
    redaction: InventoryRedaction;
}

export type ExportFormat = "csv" | "json";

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

export async function searchProjectEnvironment(pid: string, opts: EnvSearchOpts): Promise<EnvSearchResult> {
    return authJSON<EnvSearchResult>(`${base(pid)}/env/search?${envSearchParams(opts)}`);
}

export async function searchProjectCommandHistory(
    pid: string,
    opts: HistorySearchOpts,
): Promise<HistorySearchResult> {
    return authJSON<HistorySearchResult>(`${base(pid)}/command-history/search?${historySearchParams(opts)}`);
}

/** Downloads an export of the current filters (bounded server-side). */
export async function exportInventoryBlob(
    pid: string,
    kind: "env" | "command-history",
    params: URLSearchParams,
    format: ExportFormat,
): Promise<Blob> {
    const p = new URLSearchParams(params);
    p.delete("limit");
    p.delete("offset");
    p.set("format", format);
    const r = await authFetch(`${base(pid)}/${kind}/export?${p}`);
    if (!r.ok) throw new Error(`${r.status}: ${await r.text()}`);
    return r.blob();
}
