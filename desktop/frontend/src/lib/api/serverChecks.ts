import { authJSON } from "../auth";
import type * as api from "./schema.gen";

// Whether the server is well.
export type ServerCheck = api.ServerCheck;
export type ServerCheckState = api.ServerCheckState;
export type ServerChecks = api.ServerChecks;

export async function getServerChecks(): Promise<ServerChecks> {
    return authJSON<ServerChecks>("/api/v1/admin/checks");
}
