import { ApiError } from "../apiError";
import { authFetch, authJSON, getSession } from "../auth";
import { withProof } from "../proof";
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

const post = <T>(path: string, body: object) =>
    withProof((proof) =>
        authJSON<T>(path, {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ ...body, ...proof }),
        }),
    );

export const startServerBackup = (body: { password: string; recordings: boolean }) => post<ServerBackupFile>(FILE, body);

/** Stops it while it runs. */
export async function deleteServerBackup(): Promise<void> {
    await authFetch(FILE, { method: "DELETE" });
}

/** The address of the file. It works for a few minutes, or as long as it is used. */
export async function linkServerBackup(): Promise<string> {
    const { path } = await post<api.BackupLinkJSON>(`${FILE}/link`, {});
    return (getSession()?.serverURL ?? "") + path;
}
