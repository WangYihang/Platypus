import { WAIT } from "../answer";
import { authFetch, authJSON } from "../auth";
import { type Page, pagePath } from "./paging";
import type { Refine } from "./refine";
import type * as api from "./schema.gen";

// The backups that a project expects, and how the checks went (#585).

/** What a check looks for. Path or unit is set; without a tag: all hosts. */
export type BackupCheckFields = api.SaveBackupCheckRequest;

export type BackupCheck = api.BackupCheck;

/** Of a host, or none before the first look. */
export type BackupState = NonNullable<api.HostBackup["state"]> | "none";

/** What was found. Names and messages are read from the host. */
export type BackupResult = api.Backup;

/** Without a state before the first look. */
export type BackupOnHost = Pick<api.HostBackup, "state" | "result">;

export type HostBackups = api.HostBackups;

export type BackupCheckView = Refine<api.BackupCheckView, { states: Partial<Record<BackupState, number>> }>;

export type BackupChecks = Refine<api.BackupChecks, { checks: BackupCheckView[] }>;

export type BackupCheckHost = api.BackupCheckHost;

export type BackupFile = api.BackupFile;

const ofHost = (pid: string, hid: string) => `/api/v1/projects/${pid}/hosts/${hid}/backups`;
const ofProject = (pid: string) => `/api/v1/projects/${pid}/inventory`;

export const getHostBackups = (pid: string, hid: string) => authJSON<HostBackups>(ofHost(pid, hid));

export const refreshHostBackups = (pid: string, hid: string) => authJSON<HostBackups>(`${ofHost(pid, hid)}/refresh`, { method: "POST", waitMs: WAIT.host });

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
    authJSON<api.BackupCheckPreview>(
        `${ofProject(pid)}/backup-check-preview?${new URLSearchParams(tag ? { tag } : {})}`,
    );

/** Adds a check, or replaces the one with the id. */
export const saveBackupCheck = (pid: string, check: BackupCheckFields, id?: string) =>
    authJSON<BackupCheck>(`${ofProject(pid)}/backup-checks${id ? `/${id}` : ""}`, { method: id ? "PUT" : "POST", body: JSON.stringify(check) });

export async function deleteBackupCheck(pid: string, id: string): Promise<void> {
    await authFetch(`${ofProject(pid)}/backup-checks/${id}`, { method: "DELETE" });
}
