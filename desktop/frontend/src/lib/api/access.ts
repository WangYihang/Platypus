import { authFetch, authJSON } from "../auth";
import { withProof } from "../proof";
import type * as api from "./schema.gen";

// Roles and tokens as JSON documents (docs/design/access-policies.md). The
// text is sent as it was written, so that the server can name the line of a
// mistake.

export type AccessCheck = Omit<api.AccessCheckJSON, "document">;
/** Where the user is, as the server sees it, and what to allow for that. */
export type AccessSeen = Pick<AccessCheck, "seen_address" | "seen_range">;
export type AccessProblem = api.DocProblem;
/** When a token used which permission, and which it lacked. */
export type PermissionUse = api.PermissionUseJSON;
export type AccessLevel = api.AccessLevel;
export type AccessLevels = api.AccessLevelsJSON;

/** What a document would change, or the kind of something new. */
export type AccessTargetQuery = { role: string } | { token: string } | { kind: "role" | "token" };

export function getAccessLevels(): Promise<AccessLevels> {
    return authJSON<AccessLevels>("/api/v1/access/levels");
}

/** checkAccess says what is wrong with a document and what it would change. */
export function checkAccess(text: string, target: AccessTargetQuery): Promise<AccessCheck> {
    return authJSON<AccessCheck>(`/api/v1/access/check?${new URLSearchParams(target).toString()}`, documentRequest("POST", text));
}

export const getRoleDocument = (slug: string) => read<api.RoleDetail>(rolePath(slug));
export const getTokenDocument = (id: string) => read<api.AccountPATDetail>(tokenPath(id));

export const createRole = (text: string) => authJSON<api.RoleDetail>("/api/v1/admin/roles", documentRequest("POST", text));
export const createToken = (text: string) =>
    authJSON<api.IssueAccountPATResponse>("/api/v1/account/pat", documentRequest("POST", text));

/** The change is refused if somebody saved another since etag. */
export const changeRole = (slug: string, text: string, etag: string) =>
    withProof((proof) => {
        // Not parsed and written again: the server is to see the text as it is.
        const body = proof ? `{"document":${text},${JSON.stringify(proof).slice(1)}` : text;
        return authFetch(rolePath(slug), documentRequest("PUT", body, etag));
    });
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
