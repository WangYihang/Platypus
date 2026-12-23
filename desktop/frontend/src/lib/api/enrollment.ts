import { authFetch, authJSON } from "../auth";
import { type Page, pagePath } from "./paging";
import type * as api from "./schema.gen";

// Enrollment tokens, for admins. The API calls them PAT, but they are not a user's API
// tokens: an agent uses one to enroll and gets a certificate. Only the response to POST has
// the plaintext.

export type EnrollmentTokenListItem = api.EnrollmentTokenListItem;

export type IssueEnrollmentTokenResponse = api.IssueEnrollmentTokenResponse;

export type IssueEnrollmentTokenRequest = api.IssueEnrollmentTokenRequest;

// One page of the project's enrollment tokens, newest first (#518).
export async function listEnrollmentTokens(
    pid: string,
    includeInactive = false,
    cursor?: string,
): Promise<Page<EnrollmentTokenListItem>> {
    const q = includeInactive ? "?include_inactive=true" : "";
    const j = await authJSON<{ tokens: EnrollmentTokenListItem[]; next_cursor?: string }>(
        pagePath(`/api/v1/projects/${pid}/pat-tokens${q}`, { cursor }),
    );
    return { items: j.tokens ?? [], next_cursor: j.next_cursor };
}

export async function issueEnrollmentToken(
    pid: string,
    req: IssueEnrollmentTokenRequest,
): Promise<IssueEnrollmentTokenResponse> {
    return authJSON<IssueEnrollmentTokenResponse>(
        `/api/v1/projects/${pid}/pat-tokens`,
        {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify(req),
        },
    );
}

export async function revokeEnrollmentToken(
    pid: string,
    tokenID: string,
    reason?: string,
): Promise<void> {
    const q = reason ? `?reason=${encodeURIComponent(reason)}` : "";
    await authFetch(
        `/api/v1/projects/${pid}/pat-tokens/${tokenID}${q}`,
        { method: "DELETE" },
    );
}
