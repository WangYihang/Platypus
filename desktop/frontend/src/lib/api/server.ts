import { WAIT } from "../answer";
import { authJSON } from "../auth";
import type * as api from "./schema.gen";

// Build metadata + live counts. Backed by /api/v1/info, intended for
// low-frequency status-bar polling.
export type ServerInfo = api.ServerInfoResponse;

export async function getServerInfo(): Promise<ServerInfo> {
    return authJSON<ServerInfo>("/api/v1/info", { waitMs: WAIT.ping });
}
