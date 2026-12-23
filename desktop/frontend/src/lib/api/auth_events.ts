import { authJSON } from "../auth";
import { type PageOf, pagePath } from "./paging";
import type * as api from "./schema.gen";
import type { Refine } from "./refine";

// The login timeline of a host (#445): logins, failed logins, sudo and su,
// read from its logs by an agent plugin and stored.

export const AUTH_EVENT_KINDS = {
    login: "Login",
    login_failed: "Failed login",
    logout: "Logout",
    invalid_user: "Unknown user",
    login_denied: "Login denied",
    max_attempts: "Too many attempts",
    disconnect: "Disconnected",
    session_opened: "Session opened",
    session_closed: "Session closed",
    pam_auth_failed: "PAM refused",
    sudo: "sudo",
    su: "su",
    boot: "Boot",
    shutdown: "Shutdown",
} as const;

export type AuthEventKind = keyof typeof AUTH_EVENT_KINDS;

export const AUTH_EVENT_SOURCES = ["wtmp", "btmp", "journal", "auth_log"] as const;

export type AuthEvent = api.AuthEventView;

export type AuthCoverage = api.AuthCoverageView;

export type AuthLogin = api.AuthLogin;

export type AuthTally = api.AuthTally;

export type AuthEventsSummary = Refine<api.AuthEventsSummary, { counts: Partial<Record<AuthEventKind, number>> }>;

export interface AuthEventFilter {
    kind?: string;
    result?: string;
    user?: string;
    remote?: string;
    source?: string;
    // Unix seconds, inclusive.
    since?: number;
    until?: number;
}

export type AuthEventsPage = PageOf<api.HostAuthEvents, "events">;

export type AuthEventMatch = AuthEvent;

export type AuthEventSearchPage = PageOf<api.AuthEventSearchResult, "events">;

export interface AuthEventSearchOpts extends AuthEventFilter {
    // Of the key someone logged in with.
    fingerprint?: string;
    hosts?: readonly string[];
}

function filterParams(filter: AuthEventFilter): URLSearchParams {
    const params = new URLSearchParams();
    for (const [k, v] of Object.entries(filter)) if (v) params.set(k, String(v));
    return params;
}

const hostPath = (pid: string, hid: string) => `/api/v1/projects/${pid}/hosts/${hid}/auth-events`;

export async function listHostAuthEvents(
    pid: string,
    hid: string,
    filter: AuthEventFilter,
    cursor?: string,
): Promise<AuthEventsPage> {
    const { events, ...page } = await authJSON<api.HostAuthEvents>(
        pagePath(`${hostPath(pid, hid)}?${filterParams(filter)}`, { cursor }),
    );
    return { items: events, ...page };
}

export function authEventSearchParams({ hosts = [], ...filter }: AuthEventSearchOpts): URLSearchParams {
    const params = filterParams(filter);
    for (const h of hosts) params.append("host", h);
    return params;
}

export async function searchProjectAuthEvents(
    pid: string,
    opts: AuthEventSearchOpts,
    cursor?: string,
): Promise<AuthEventSearchPage> {
    const { events, ...page } = await authJSON<api.AuthEventSearchResult>(
        pagePath(`/api/v1/projects/${pid}/inventory/auth-events/search?${authEventSearchParams(opts)}`, { cursor }),
    );
    return { items: events, ...page };
}

export function getAuthEventsSummary(pid: string, hid: string): Promise<AuthEventsSummary> {
    return authJSON<AuthEventsSummary>(`${hostPath(pid, hid)}/summary`);
}

export function refreshHostAuthEvents(
    pid: string,
    hid: string,
): Promise<{ new_events: number; warnings?: string[] }> {
    return authJSON(`${hostPath(pid, hid)}/refresh`, { method: "POST" });
}
