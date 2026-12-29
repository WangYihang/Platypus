import { authFetch, authJSON } from "../auth";
import { confirmed } from "../confirmed";
import type * as api from "./schema.gen";

// User-issued, long-lived API tokens for the /account page Tokens tab.
// Distinct from EnrollmentToken (`plt_*`) — those are admin-issued
// one-shot agent-bootstrap secrets. Account PATs are GitHub-style
// `pat_*` strings a logged-in user creates for API access.
//
// Plaintext only returns from POST; every list / get returns metadata.

export type AccountPAT = api.AccountPATListItem;

export type IssueAccountPATRequest = api.IssueAccountPATRequest;

export type IssueAccountPATResponse = api.IssueAccountPATResponse;

export async function listAccountPATs(includeRevoked = false): Promise<AccountPAT[]> {
    const q = includeRevoked ? "?include_revoked=true" : "";
    const j = await authJSON<{ tokens: AccountPAT[] }>(`/api/v1/account/pat${q}`);
    return j.tokens ?? [];
}

export async function getAccountPAT(tokenID: string): Promise<AccountPAT> {
    return authJSON<AccountPAT>(`/api/v1/account/pat/${tokenID}`);
}

export async function issueAccountPAT(
    req: IssueAccountPATRequest,
): Promise<IssueAccountPATResponse> {
    return confirmed("new_token", (receipt) =>
        authJSON<IssueAccountPATResponse>(`/api/v1/account/pat`, {
            method: "POST",
            headers: { "Content-Type": "application/json", ...receipt },
            body: JSON.stringify(req),
        }),
    );
}

export async function revokeAccountPAT(tokenID: string): Promise<void> {
    await authFetch(`/api/v1/account/pat/${tokenID}`, { method: "DELETE" });
}

export type IssueCLICodeResponse = api.IssueCLICodeResponse;

// issueCLICode gets a code that platypus-cli exchanges for such a token.
export async function issueCLICode(req: api.IssueCLICodeRequest): Promise<IssueCLICodeResponse> {
    return confirmed("cli_code", (receipt) =>
        authJSON<IssueCLICodeResponse>(`/api/v1/account/cli-codes`, {
            method: "POST",
            headers: { "Content-Type": "application/json", ...receipt },
            body: JSON.stringify(req),
        }),
    );
}

/** issueTerminalCode gets a code that platypus-cli exchanges for a sign-in to the
 *  user's open terminals, and to nothing else. */
export function issueTerminalCode(name: string): Promise<IssueCLICodeResponse> {
    return confirmed("terminal_code", (receipt) =>
        authJSON<IssueCLICodeResponse>(`/api/v1/account/terminal-codes`, {
            method: "POST",
            headers: { "Content-Type": "application/json", ...receipt },
            body: JSON.stringify({ name } satisfies api.IssueTerminalCodeRequest),
        }),
    );
}

export type Session = api.AuthSessionItem;

/** listTerminalSignIns are the sign-ins made with such codes. */
export async function listTerminalSignIns(): Promise<Session[]> {
    const j = await authJSON<{ sessions: Session[] }>(`/api/v1/auth/sessions`);
    return (j.sessions ?? []).filter((s) => s.for_terminals);
}

export async function endSession(id: string): Promise<void> {
    await authFetch(`/api/v1/auth/sessions/${id}`, { method: "DELETE" });
}

/** newSecret gives a token another secret. The one of now works for oldSeconds
 *  more; one from before that ends. The token ends in so many days, or as
 *  before with null. */
export function newSecret(tokenID: string, oldSeconds: number, days: number | null): Promise<IssueAccountPATResponse> {
    return confirmed("new_secret", (receipt) =>
        authJSON<IssueAccountPATResponse>(`/api/v1/account/pat/${tokenID}/secret`, {
            method: "POST",
            headers: { "Content-Type": "application/json", ...receipt },
            body: JSON.stringify({ old_secret_seconds: oldSeconds, expires_in_days: days ?? undefined } satisfies api.NewSecretRequest),
        }),
    );
}

export async function endOldSecret(tokenID: string): Promise<void> {
    await authFetch(`/api/v1/account/pat/${tokenID}/old_secret`, { method: "DELETE" });
}

// Effective permission set the calling user holds — drives the PAT
// issue dialog's scope selector so checkboxes match what the server
// will accept.
export async function listMyPermissions(): Promise<string[]> {
    const j = await authJSON<{ permissions: string[] }>(`/api/v1/account/permissions`);
    return j.permissions ?? [];
}

// Every permission, and whether the caller may use it: on the server, and
// in the project when one is given.
export async function getAccess(projectID?: string): Promise<api.AccessResponse> {
    const query = projectID ? `?project=${encodeURIComponent(projectID)}` : "";
    return authJSON(`/api/v1/account/access${query}`);
}
