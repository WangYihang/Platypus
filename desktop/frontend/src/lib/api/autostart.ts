import { WAIT } from "../answer";
import { authJSON } from "../auth";
import { type PageOf, pagePath } from "./paging";
import type * as api from "./schema.gen";
import type { Refine } from "./refine";

// What starts by itself on a host, and its sudoers rules (#443). Collected
// by an agent plugin and stored.

export type AutostartKind = api.AutostartEntry["kind"];

export type HostAutostart = Refine<api.HostAutostart, { kinds: Partial<Record<AutostartKind, number>> }>;

export type AutostartEntry = api.AutostartEntry;

export type AutostartPage = PageOf<api.HostAutostartEntries, "entries">;

export interface AutostartFilter {
    kind?: readonly string[];
    scope?: string;
    user?: string;
    flag?: string;
    flagged?: boolean;
    q?: string;
}

const hostPath = (pid: string, hid: string) => `/api/v1/projects/${pid}/hosts/${hid}/autostart`;

export function getHostAutostart(pid: string, hid: string): Promise<HostAutostart> {
    return authJSON<HostAutostart>(hostPath(pid, hid));
}

export async function listHostAutostart(
    pid: string,
    hid: string,
    { kind, ...filter }: AutostartFilter,
    cursor?: string,
): Promise<AutostartPage> {
    const params = new URLSearchParams((kind ?? []).map((k) => ["kind", k]));
    for (const [k, v] of Object.entries(filter)) if (v) params.set(k, String(v));
    const { entries, ...page } = await authJSON<api.HostAutostartEntries>(
        pagePath(`${hostPath(pid, hid)}/entries?${params}`, { cursor }),
    );
    return { items: entries, ...page };
}

export type AutostartRefreshed = api.AutostartRefreshed;

export function refreshHostAutostart(pid: string, hid: string): Promise<AutostartRefreshed> {
    return authJSON<AutostartRefreshed>(`${hostPath(pid, hid)}/refresh`, { method: "POST", waitMs: WAIT.host });
}
