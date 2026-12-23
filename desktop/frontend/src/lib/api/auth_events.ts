import { authJSON } from "../auth";
import type { InventoryRedaction } from "./hosts";
import { type Page, pagePath } from "./paging";
import { t } from "@/i18n";

// The login timeline of a host (#445): logins, failed logins, sudo and su,
// read from its logs by an agent plugin and stored.

const KINDS = [
    "login",
    "login_failed",
    "logout",
    "invalid_user",
    "login_denied",
    "max_attempts",
    "disconnect",
    "session_opened",
    "session_closed",
    "pam_auth_failed",
    "sudo",
    "su",
    "boot",
    "shutdown",
] as const;

export type AuthEventKind = (typeof KINDS)[number];

// What each is called, in the language of the moment it is read.
export const AUTH_EVENT_KINDS = Object.defineProperties(
    {},
    Object.fromEntries(KINDS.map((kind) => [kind, { enumerable: true, get: () => t(`common:loginEvent.${kind}`) }])),
) as Readonly<Record<AuthEventKind, string>>;

export const AUTH_EVENT_SOURCES = ["wtmp", "btmp", "journal", "auth_log"] as const;

export interface AuthEvent {
    id: string;
    // Microseconds, by the host's clock.
    ts_us: number;
    // The log has no year or zone and they were worked out.
    ts_inferred?: boolean;
    kind: AuthEventKind;
    success?: boolean;
    // Untrusted: anyone who reaches sshd can choose it.
    user?: string;
    // user is masked: it is no account on the host and may be a password.
    user_hidden?: boolean;
    target_user?: string;
    remote_ip?: string;
    remote_host?: string;
    service?: string;
    tty?: string;
    method?: string;
    key_fingerprint?: string;
    command?: string;
    cwd?: string;
    reason?: string;
    // How many times, when more than once.
    count?: number;
    sources: string[];
    duplicate_of?: string;
    session?: { ended_us: number; seconds: number; end: string };
}

export interface AuthCoverage {
    // From here to complete_to_unix every event the logs had is stored.
    complete_from_unix?: number;
    complete_to_unix?: number;
    sources: { source: string; path: string; available: boolean; reason?: string; covers_from_unix?: number }[];
    // open: the next collection goes on there. Otherwise it stays.
    gaps?: { log: string; from_unix: number; to_unix: number; reason: string; open: boolean }[];
}

export interface AuthLogin {
    user: string;
    ts_us: number;
    tty?: string;
    remote_ip?: string;
    remote_host?: string;
}

export interface AuthTally {
    value: string;
    failures: number;
    last_us: number;
}

export interface AuthEventsSummary {
    since_unix: number;
    counts: Partial<Record<AuthEventKind, number>>;
    top_failed_remotes: AuthTally[];
    top_failed_users: AuthTally[];
    // Failed logins whose name is hidden from the caller.
    hidden_name_failures?: number;
    // Who was logged in at sessions_at_unix; null when not known.
    sessions: AuthLogin[] | null;
    sessions_at_unix?: number;
    last_logins: AuthLogin[];
    coverage: AuthCoverage;
    names_hidden: boolean;
}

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

interface AuthRedaction {
    redaction: InventoryRedaction;
    masked_values?: number;
    names_hidden: boolean;
}

export interface AuthEventsPage extends Page<AuthEvent>, AuthRedaction {}

export interface AuthEventMatch extends AuthEvent {
    host_id: string;
    hostname: string;
}

export interface AuthEventSearchPage extends Page<AuthEventMatch>, AuthRedaction {}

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
    const { events, ...page } = await authJSON<Omit<AuthEventsPage, "items"> & { events: AuthEvent[] }>(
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
    const { events, ...page } = await authJSON<Omit<AuthEventSearchPage, "items"> & { events: AuthEventMatch[] }>(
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
