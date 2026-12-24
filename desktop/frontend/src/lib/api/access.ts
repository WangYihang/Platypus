import { authFetch, authJSON } from "../auth";
import type * as api from "./schema.gen";

// Roles and tokens as JSON documents (docs/design/access-policies.md). The
// text is sent as it was written, so that the server can name the line of a
// mistake.

export type AccessCheck = Omit<api.AccessCheckJSON, "document">;
export type AccessProblem = api.DocProblem;
export type AccessLevel = api.AccessLevel;
export type AccessLevels = api.AccessLevelsJSON;

/** What a document would change; without it, a new role or token. */
export type AccessTargetQuery = { role: string } | { token: string } | undefined;

export function getAccessLevels(): Promise<AccessLevels> {
    return authJSON<AccessLevels>("/api/v1/access/levels");
}

/** checkAccess says what is wrong with a document and what it would change. */
export function checkAccess(text: string, target: AccessTargetQuery): Promise<AccessCheck> {
    const query = target ? `?${new URLSearchParams(target).toString()}` : "";
    return authJSON<AccessCheck>(`/api/v1/access/check${query}`, documentRequest("POST", text));
}

export const getRoleDocument = (slug: string) => read<api.RoleDetail>(rolePath(slug));
export const getTokenDocument = (id: string) => read<api.AccountPATDetail>(tokenPath(id));

export const createRole = (text: string) => authJSON<api.RoleDetail>("/api/v1/admin/roles", documentRequest("POST", text));
export const createToken = (text: string) =>
    authJSON<api.IssueAccountPATResponse>("/api/v1/account/pat", documentRequest("POST", text));

/** The change is refused if somebody saved another since etag. */
export const changeRole = (slug: string, text: string, etag: string) =>
    authFetch(rolePath(slug), documentRequest("PUT", text, etag));
export const changeToken = (id: string, text: string, etag: string) =>
    authFetch(tokenPath(id), documentRequest("PUT", text, etag));

const rolePath = (slug: string) => `/api/v1/admin/roles/${encodeURIComponent(slug)}`;
const tokenPath = (id: string) => `/api/v1/account/pat/${encodeURIComponent(id)}`;

/** What is there, and the ETag of its state, for a change. */
async function read<T>(path: string) {
    const r = await authFetch(path);
    return { value: (await r.json()) as T, etag: r.headers.get("ETag") ?? "" };
}

function documentRequest(method: "POST" | "PUT", body: string, etag?: string): RequestInit {
    return { method, body, headers: { "Content-Type": "application/json", ...(etag && { "If-Match": etag }) } };
}
