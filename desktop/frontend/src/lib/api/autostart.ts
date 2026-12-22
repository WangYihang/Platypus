import { authJSON } from "../auth";
import type { InventoryPolicyMode, Severity, SeverityCounts } from "./hosts";
import type { InventoryFinding, InventoryHead, ValueRedaction } from "./inventory_views";
import { type Page, pagePath } from "./paging";

// What starts by itself on a host, and its sudoers rules (#443). Collected
// by an agent plugin and stored.

export type AutostartKind = "cron" | "at" | "systemd" | "init" | "shell" | "ssh" | "desktop" | "sudo";

export interface HostAutostart extends InventoryHead {
    entries_total: number;
    kinds: Partial<Record<AutostartKind, number>>;
    users: string[];
    findings: InventoryFinding[];
    // Left out on purpose, by reason.
    counts: Record<string, number>;
    // Files and lines that could not be read or understood.
    warnings: { code: string; path: string; line?: number; message: string }[];
    // The agent is too old to report who owns a file.
    owners_missing?: boolean;
    policy_mode: InventoryPolicyMode;
}

export interface AutostartEntry {
    seq: number;
    kind: AutostartKind;
    // user: from the user's own files.
    scope: "system" | "user";
    // Who it runs as, empty for each user; for sudo, who may use it.
    user: string;
    name: string;
    path: string;
    line?: number;
    trigger: string;
    schedule?: string;
    // When an at job runs.
    at_unix?: number;
    enabled: boolean;
    // None for startup files and scripts: their text stays on the host.
    commands: { directive: string; command: string }[];
    mtime_unix: number;
    size: number;
    mode: number;
    uid?: number;
    gid?: number;
    // Drop-ins, and the service of a timer.
    other_files?: string[];
    // count is of all lines, lines has the first ones.
    flags?: { flag: string; severity: Severity; lines?: number[]; count?: number }[];
    truncated?: boolean;
}

export interface AutostartPage extends Page<AutostartEntry>, ValueRedaction {
    // Matching rows over all pages.
    total: number;
    // False: commands are masked, so the search does not look into them.
    commands_searched: boolean;
}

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
    const { entries, ...page } = await authJSON<Omit<AutostartPage, "items"> & { entries: AutostartEntry[] }>(
        pagePath(`${hostPath(pid, hid)}/entries?${params}`, { cursor }),
    );
    return { items: entries, ...page };
}

export interface AutostartRefreshed {
    entries: number;
    findings: SeverityCounts;
    warnings?: string[];
}

export function refreshHostAutostart(pid: string, hid: string): Promise<AutostartRefreshed> {
    return authJSON<AutostartRefreshed>(`${hostPath(pid, hid)}/refresh`, { method: "POST" });
}
