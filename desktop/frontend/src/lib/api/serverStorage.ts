import { authJSON } from "../auth";
import type * as api from "./schema.gen";

// The disks of the server and what takes the space on them.
export type ServerStorage = api.ServerStorage;
export type StoragePart = api.StoragePart["name"];

export async function getServerStorage(): Promise<ServerStorage> {
    return authJSON<ServerStorage>("/api/v1/admin/storage");
}
