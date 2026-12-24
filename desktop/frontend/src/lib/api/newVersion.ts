import { authFetch, authJSON } from "../auth";
import type * as api from "./schema.gen";

// The newer version of the server that is out; "" when there is nothing to tell.
export type NewVersion = api.NewVersionJSON;

export async function getNewVersion(): Promise<NewVersion> {
    return authJSON<NewVersion>("/api/v1/admin/new-version");
}

// Hides the notice of this version, for all administrators.
export async function hideNewVersion(version: string): Promise<void> {
    await authFetch(`/api/v1/admin/new-version/${encodeURIComponent(version)}/hide`, { method: "POST" });
}
