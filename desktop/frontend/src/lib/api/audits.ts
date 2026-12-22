import { authJSON } from "../auth";
import type { InventoryPolicyMode, Severity, SeverityCounts } from "./hosts";
import type { InventoryFinding, InventoryHead, InventoryWarning } from "./inventory_views";
import { type Page, pagePath } from "./paging";

// The audits of a host that share their shape: credential files (#478).
// Collected by an agent plugin and stored.

export interface HostAudit extends InventoryHead {
    items_total: number;
    types: Record<string, number>;
    users: string[];
    findings: InventoryFinding[];
    // Left out on purpose, by what it is.
    counts: Record<string, number>;
    warnings: InventoryWarning[];
    // The agent is too old to say who owns a file.
    owners_missing?: boolean;
    policy_mode: InventoryPolicyMode;
}

export interface AuditPage<T> extends Page<T> {
    // Matching rows over all pages.
    total: number;
}

export interface AuditFilter {
    type?: readonly string[];
    user?: string;
    flag?: string;
    flagged?: boolean;
    q?: string;
}

export interface AuditRefreshed {
    items: number;
    findings: SeverityCounts;
    warnings?: string[];
}

// auditAPI has the calls of one audit; list is the last part of the path of
// its items.
function auditAPI<T>(audit: string, list: string) {
    const path = (pid: string, hid: string) => `/api/v1/projects/${pid}/hosts/${hid}/${audit}`;
    return {
        get: (pid: string, hid: string) => authJSON<HostAudit>(path(pid, hid)),
        list: (pid: string, hid: string, { type, ...filter }: AuditFilter, cursor?: string) => {
            const params = new URLSearchParams((type ?? []).map((t) => ["type", t]));
            for (const [k, v] of Object.entries(filter)) if (v) params.set(k, String(v));
            return authJSON<AuditPage<T>>(pagePath(`${path(pid, hid)}/${list}?${params}`, { cursor }));
        },
        refresh: (pid: string, hid: string) => authJSON<AuditRefreshed>(`${path(pid, hid)}/refresh`, { method: "POST" }),
    };
}

/** A file that tools keep a credential in. Nobody opened it. */
export interface CredentialFile {
    kind: string;
    // Whose home it is in, empty for the files of the system.
    user: string;
    path: string;
    // The name says it holds a credential; else it only may.
    certain: boolean;
    // Empty when no account has the uid.
    owner: string;
    uid?: number;
    gid?: number;
    mode: number;
    size: number;
    mtime_unix: number;
    // The directory that lets no other user in.
    closed_by?: string;
    // The mode of a directory above is not known.
    dirs_unknown?: boolean;
    flags: { flag: string; severity: Severity }[];
}

export const credentialFiles = auditAPI<CredentialFile>("credential-files", "files");
