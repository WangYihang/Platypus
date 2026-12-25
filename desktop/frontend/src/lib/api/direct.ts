import { authJSON } from "../auth";
import type * as api from "./schema.gen";

// Files that go directly between a host and the computer of a user (#646).

export type DirectPolicy = api.DirectPolicy;

const path = (projectID: string) => `/api/v1/projects/${encodeURIComponent(projectID)}/direct_policy`;

export async function getDirectPolicy(projectID: string): Promise<DirectPolicy> {
    return authJSON<DirectPolicy>(path(projectID));
}

export async function setDirectPolicy(projectID: string, enabled: boolean): Promise<DirectPolicy> {
    return authJSON<DirectPolicy>(path(projectID), {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ enabled }),
    });
}
