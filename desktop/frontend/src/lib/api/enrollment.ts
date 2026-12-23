import { authFetch, authJSON } from "../auth";
import { type Page, pagePath } from "./paging";
import type * as api from "./schema.gen";

// Admin-only surface for provisioning enrollment tokens. Backend tables
// and URL segments still use the historical "PAT" name; the UI calls
// them enrollment tokens. They are NOT account-scoped API tokens —
// they're one-shot agent-bootstrap secrets that burn on first /enroll
// and are replaced by the agent's project certificate.
//
// The plaintext `plt_*` only ever comes back in the response to POST;
// every list / get strips it.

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
