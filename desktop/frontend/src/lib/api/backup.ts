import { authJSON } from "../auth";
import type * as api from "./schema.gen";

// When the server was last backed up, and whether that is too long ago.
export type ServerBackup = api.ServerBackupJSON;

export async function getServerBackup(): Promise<ServerBackup> {
    return authJSON<ServerBackup>("/api/v1/admin/backup");
}
