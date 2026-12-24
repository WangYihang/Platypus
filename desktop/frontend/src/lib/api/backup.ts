import { t } from "@/i18n";

import { ApiError } from "../apiError";
import { authFetch, authJSON, getSession, refusedCredential } from "../auth";
import type * as api from "./schema.gen";

// When the server was last backed up, and whether that is too long ago.
export type ServerBackup = api.ServerBackupJSON;

export async function getServerBackup(): Promise<ServerBackup> {
    return authJSON<ServerBackup>("/api/v1/admin/backup");
}

// The backup that the server makes, or keeps for a day to be downloaded.
export type ServerBackupFile = api.BackupFileJSON;
export type ServerBackupJob = api.BackupJobJSON;

const FILE = "/api/v1/admin/backup/file";

/** null for who may not have it: only a full administrator may. */
export async function getServerBackupFile(): Promise<ServerBackupFile | null> {
    return authJSON<ServerBackupFile>(FILE).catch((e: unknown) => {
        if (e instanceof ApiError && e.status === 403) return null;
        throw e;
    });
}

/** post sends the password of the account along; a wrong one is an InvalidCredentialsError. */
async function post<T>(path: string, body: object): Promise<T> {
    return authJSON<T>(path, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
    }).catch(refusedCredential(403, t("common:errors.wrongCurrentPassword")));
}

export async function startServerBackup(body: api.StartBackupRequest): Promise<ServerBackupFile> {
    return post<ServerBackupFile>(FILE, body);
}

/** Stops it while it runs. */
export async function deleteServerBackup(): Promise<void> {
    await authFetch(FILE, { method: "DELETE" });
}

/** The address of the file. It works for a few minutes, or as long as it is used. */
export async function linkServerBackup(accountPassword: string): Promise<string> {
    const { path } = await post<api.BackupLinkJSON>(`${FILE}/link`, { account_password: accountPassword });
    return (getSession()?.serverURL ?? "") + path;
}
