import { authFetch, authJSON } from "../auth";
import { type Page, pagePath } from "./paging";
import type * as api from "./schema.gen";

// Join keys: a new host that has one joins the project by itself (#680). Only the answer to
// POST has the key itself.

export type JoinKey = api.JoinKey;
export type JoinPolicy = api.JoinPolicy;
export type CreatedJoinKey = api.CreatedJoinKey;
export type CreateJoinKeyRequest = api.CreateJoinKeyRequest;

const base = (projectID: string) => `/api/v1/projects/${encodeURIComponent(projectID)}`;
const send = (method: string, body: object) => ({ method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });

export async function getJoinPolicy(projectID: string): Promise<JoinPolicy> {
    return authJSON<JoinPolicy>(`${base(projectID)}/join_policy`);
}

export async function setJoinPolicy(projectID: string, enabled: boolean): Promise<JoinPolicy> {
    return authJSON<JoinPolicy>(`${base(projectID)}/join_policy`, send("PUT", { enabled }));
}

export async function listJoinKeys(projectID: string, all: boolean, cursor?: string): Promise<Page<JoinKey>> {
    const j = await authJSON<{ keys: JoinKey[]; next_cursor?: string }>(
        pagePath(`${base(projectID)}/join-keys${all ? "?include_inactive=true" : ""}`, { cursor }),
    );
    return { items: j.keys, next_cursor: j.next_cursor };
}

/** The keys that a host joined with and that can still be used. */
export async function joinKeysOfHost(projectID: string, hostID: string): Promise<JoinKey[]> {
    return (await authJSON<{ keys: JoinKey[] }>(`${base(projectID)}/join-keys?host=${encodeURIComponent(hostID)}`)).keys;
}

/** The keys that a user made and that can still be used. */
export async function joinKeysMadeBy(projectID: string, userID: string): Promise<JoinKey[]> {
    return (await authJSON<{ keys: JoinKey[] }>(`${base(projectID)}/join-keys?made_by=${encodeURIComponent(userID)}`)).keys;
}

export async function createJoinKey(projectID: string, req: CreateJoinKeyRequest): Promise<CreatedJoinKey> {
    return authJSON<CreatedJoinKey>(`${base(projectID)}/join-keys`, send("POST", req));
}

export async function revokeJoinKey(projectID: string, keyID: string): Promise<void> {
    await authFetch(`${base(projectID)}/join-keys/${encodeURIComponent(keyID)}`, { method: "DELETE" });
}
