import { authFetch, authJSON } from "../auth";
import type { InventoryPolicyMode } from "./hosts";
import type { InventoryHead } from "./inventory_views";
import { type Page, pagePath } from "./paging";

// The backups that a project expects, and how the checks went (#585).

export interface BackupCheckFields {
    name: string;
    /** This or the unit is set. */
    path?: string;
    unit?: string;
    /** A key, or key=value. Without it: all hosts. */
    tag?: string;
    max_age_sec: number;
    min_size?: number;
    /** The size says nothing. */
    age_only?: boolean;
}

export interface BackupCheck extends BackupCheckFields {
    id: string;
    updated_at_unix: number;
    updated_by?: string;
}

export type BackupState = "good" | "problem" | "unchecked" | "absent" | "stale" | "none";

/** What was found. Names and messages are read from the host. */
export interface BackupResult {
    target: string;
    /** With the state unchecked: what was wrong when it could be checked. */
    problem?: string;
    detail?: string;
    why?: string;
    message?: string;
    newest_unix?: number;
    /** The newest first. */
    files?: { path: string; size: number; mtime_unix: number }[];
    matched?: number;
    is_dir?: boolean;
    links?: number;
    usual_size?: number;
}

export interface BackupOnHost {
    /** Absent before the first look. */
    state?: Exclude<BackupState, "none">;
    result?: BackupResult;
}

export interface HostBackups extends InventoryHead {
    backups: (BackupOnHost & { check: BackupCheck })[];
    policy_mode: InventoryPolicyMode;
}

export interface BackupCheckView extends BackupCheck {
    hosts: number;
    states: Partial<Record<BackupState, number>>;
}

export interface BackupChecks {
    checks: BackupCheckView[];
    max_checks: number;
    can_edit: boolean;
}

export interface BackupCheckHost extends BackupOnHost {
    host_id: string;
    hostname: string;
    checked_at_unix?: number;
}

export interface BackupFile {
    path: string;
    size: number;
    made_at_unix: number;
}

const ofHost = (pid: string, hid: string) => `/api/v1/projects/${pid}/hosts/${hid}/backups`;
const ofProject = (pid: string) => `/api/v1/projects/${pid}/inventory`;

export const getHostBackups = (pid: string, hid: string) => authJSON<HostBackups>(ofHost(pid, hid));

export const refreshHostBackups = (pid: string, hid: string) => authJSON<HostBackups>(`${ofHost(pid, hid)}/refresh`, { method: "POST" });

/** What a check found over time, the last first. */
export async function listBackupFiles(pid: string, hid: string, check: string, cursor?: string): Promise<Page<BackupFile>> {
    const { files, next_cursor } = await authJSON<{ files: BackupFile[]; next_cursor?: string }>(
        pagePath(`${ofHost(pid, hid)}/${check}`, { cursor, limit: 20 }),
    );
    return { items: files, next_cursor };
}

export const listBackupChecks = (pid: string) => authJSON<BackupChecks>(`${ofProject(pid)}/backup-checks`);

/** The hosts of a check, those with a problem first. */
export async function listBackupCheckHosts(pid: string, id: string, cursor?: string): Promise<Page<BackupCheckHost>> {
    const { hosts, next_cursor } = await authJSON<{ hosts: BackupCheckHost[]; next_cursor?: string }>(
        pagePath(`${ofProject(pid)}/backup-checks/${id}/hosts`, { cursor }),
    );
    return { items: hosts, next_cursor };
}

/** The hosts that a check would apply to; only the first are named. */
export const previewBackupCheck = (pid: string, tag: string) =>
    authJSON<{ hosts_total: number; hosts: { host_id: string; hostname: string }[] }>(
        `${ofProject(pid)}/backup-check-preview?${new URLSearchParams(tag ? { tag } : {})}`,
    );

/** Adds a check, or replaces the one with the id. */
export const saveBackupCheck = (pid: string, check: BackupCheckFields, id?: string) =>
    authJSON<BackupCheck>(`${ofProject(pid)}/backup-checks${id ? `/${id}` : ""}`, { method: id ? "PUT" : "POST", body: JSON.stringify(check) });

export async function deleteBackupCheck(pid: string, id: string): Promise<void> {
    await authFetch(`${ofProject(pid)}/backup-checks/${id}`, { method: "DELETE" });
}
