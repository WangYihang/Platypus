// The sessions of all saved servers, so that several stay signed in. Each has one token
// (pst_…), in localStorage. The server ends it after 24 h without use, after 30 days, at
// sign-out and when the password changes.

import { errorOf, signInRefusal, statusOf } from "./apiError";
import {
    ServerProfile,
    addServer,
    getActiveServerId,
    getServer,
    listServers,
    normaliseURL,
    onServersChange,
    removeServer,
    setActiveServerId,
} from "./servers";
import { type RequestOptions, fetchWithin } from "./answer";
import { codeRefused } from "./codeRefused";
import { signInProof } from "./proof";
import { t } from "@/i18n";

export interface SessionUser {
    id: string;
    username: string;
    role: string;
}

export interface Session {
    serverId: string;
    serverURL: string;
    sessionToken: string;
    tokenId: string;
    user: SessionUser;
    // Server-supplied deadlines so UI can show "expires in N days"
    // without polling. expiresAt is the hard cap; idleExpiresAt slides
    // forward on every authenticated request and is the practical
    // bound on inactivity.
    expiresAt: number;
    idleExpiresAt: number;
    /** The server requires a second factor and the user has none: until they
     *  set one up it refuses everything else. */
    mustSetUp?: boolean;
    /** The password just typed, so that the setup does not ask again. Only in
     *  memory. */
    typedPassword?: string;
    /** See receiptOf. */
    receipt?: string;
}

// Persisted shape — only the long-lived session token plus enough
// metadata to render a warm "logged in" state on boot. We avoid
// caching the full Session here so a stale role (e.g. demoted user)
// doesn't survive a page reload — the next authFetch hydrates from
// the server's view.
interface PersistedEntry {
    sessionToken: string;
    tokenId?: string;
    user?: SessionUser;
}
type PersistedSessions = Record<string, PersistedEntry>;

const LS_SESSIONS = "platypus.sessions";

const sessions = new Map<string, Session>();
const listeners = new Set<() => void>();
const activeListeners = new Set<() => void>();
let lastActiveId: string | null = null;

function emit() {
    for (const fn of listeners) {
        try {
            fn();
        } catch (err) {
            // eslint-disable-next-line no-console
            console.error("session listener threw:", err);
        }
    }
}

function emitActive() {
    for (const fn of activeListeners) {
        try {
            fn();
        } catch (err) {
            // eslint-disable-next-line no-console
            console.error("active listener threw:", err);
        }
    }
}

// Watch servers.ts so `setActiveServerId` → our `onActiveChange`.
onServersChange(() => {
    const current = getActiveServerId();
    if (current !== lastActiveId) {
        lastActiveId = current;
        emitActive();
    }
});

export function onSessionChange(fn: () => void): () => void {
    listeners.add(fn);
    return () => {
        listeners.delete(fn);
    };
}

export function onActiveChange(fn: () => void): () => void {
    activeListeners.add(fn);
    return () => {
        activeListeners.delete(fn);
    };
}

// --- Persistence helpers --------------------------------------------

function readPersisted(): PersistedSessions {
    try {
        const raw = localStorage.getItem(LS_SESSIONS);
        if (!raw) return {};
        const parsed = JSON.parse(raw) as unknown;
        if (!parsed || typeof parsed !== "object") return {};
        const out: PersistedSessions = {};
        for (const [k, v] of Object.entries(parsed as Record<string, unknown>)) {
            if (!v || typeof v !== "object") continue;
            const entry = v as Partial<PersistedEntry>;
            if (typeof entry.sessionToken !== "string") continue;
            out[k] = {
                sessionToken: entry.sessionToken,
                tokenId: entry.tokenId,
                user: entry.user,
            };
        }
        return out;
    } catch {
        return {};
    }
}

function writePersisted(map: PersistedSessions): void {
    try {
        if (Object.keys(map).length === 0) {
            localStorage.removeItem(LS_SESSIONS);
        } else {
            localStorage.setItem(LS_SESSIONS, JSON.stringify(map));
        }
    } catch {
        // ignore storage errors
    }
}

function persistSession(s: Session): void {
    const map = readPersisted();
    map[s.serverId] = {
        sessionToken: s.sessionToken,
        tokenId: s.tokenId,
        user: s.user,
    };
    writePersisted(map);
}

function dropPersisted(serverId: string): void {
    const map = readPersisted();
    if (!(serverId in map)) return;
    delete map[serverId];
    writePersisted(map);
}

// --- HTTP primitives ------------------------------------------------

async function postJSON<T>(url: string, body: unknown): Promise<T> {
    const init = { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) };
    return fetchWithin(url, init, async (r) => {
        if (!r.ok) throw await errorOf(r);
        return (await r.json()) as T;
    });
}

/** What the server answers to a sign-in. */
export interface NewSession {
    session_token: string;
    token_id: string;
    expires_at: string;
    idle_expires_at: string;
    user?: SessionUser;
    must_set_up_second_factor?: boolean;
    wrong_codes?: number;
    recovery_codes_left?: number;
    confirmation?: string;
}

function storeSession(
    profile: ServerProfile,
    resp: NewSession,
    password: string,
): Session {
    const user = resp.user;
    if (!user) throw new Error("auth response missing user");
    const session: Session = {
        serverId: profile.id,
        serverURL: normaliseURL(profile.url),
        sessionToken: resp.session_token,
        tokenId: resp.token_id,
        user,
        expiresAt: Date.parse(resp.expires_at),
        idleExpiresAt: Date.parse(resp.idle_expires_at),
        ...(resp.must_set_up_second_factor && { mustSetUp: true, typedPassword: password }),
        receipt: resp.confirmation,
    };
    sessions.set(profile.id, session);
    persistSession(session);
    emit();
    return session;
}

// hydrateFromPersisted rebuilds an in-memory Session from a persisted
// entry without contacting the server. The token's per-row expiries
// aren't persisted so we leave them at 0; the very next authFetch
// will either succeed (user still logged in) or 401 (session
// revoked / idle-expired) and the caller routes to /login.
function hydrateFromPersisted(profile: ServerProfile, entry: PersistedEntry): Session | null {
    if (!entry.user) return null;
    const session: Session = {
        serverId: profile.id,
        serverURL: normaliseURL(profile.url),
        sessionToken: entry.sessionToken,
        tokenId: entry.tokenId ?? "",
        user: entry.user,
        expiresAt: 0,
        idleExpiresAt: 0,
    };
    sessions.set(profile.id, session);
    return session;
}

// --- Public reads ---------------------------------------------------

export function getSession(serverId?: string): Session | null {
    const id = serverId ?? getActiveServerId();
    if (!id) return null;
    if (sessions.has(id)) {
        return sessions.get(id) ?? null;
    }
    // Cold-boot path: rebuild from localStorage if we have a token.
    const profile = getServer(id);
    const persisted = readPersisted()[id];
    if (!profile || !persisted) return null;
    return hydrateFromPersisted(profile, persisted);
}

/** The receipt of who has just confirmed who they are, for lib/confirmed.ts. It
 *  is kept in this page only: the session in the storage has none. */
export const receiptOf = () => getSession()?.receipt;

export function justConfirmed(receipt: string): void {
    const s = getSession();
    if (s) sessions.set(s.serverId, { ...s, receipt });
}

export function getSessionUser(): SessionUser | null {
    return getSession()?.user ?? null;
}

export function hasPersistedSession(serverId: string): boolean {
    return serverId in readPersisted();
}

export function listLiveSessionIds(): string[] {
    return Array.from(sessions.keys());
}

// --- Login / bootstrap ---------------------------------------------

function findOrCreateProfile(url: string): ServerProfile {
    const norm = normaliseURL(url);
    const existing = listServers().find((s) => s.url === norm);
    if (existing) return existing;
    return addServer({ url: norm });
}

// InvalidCredentialsError is a login, first-admin setup or password
// change refused for a credential typed into its form. Everywhere else
// a 401 means the session is gone.
export class InvalidCredentialsError extends Error {
    constructor(message: string) {
        super(message);
        this.name = "InvalidCredentialsError";
    }
}

// refusedCredential handles a rejected request: an HTTP `status` answer
// becomes an InvalidCredentialsError, any other error is passed on.
export function refusedCredential(status: number, message: string) {
    return (err: unknown): never => {
        if (statusOf(err) === status) throw new InvalidCredentialsError(message);
        throw err;
    };
}

/** What to tell the user after signing in with a code. */
export interface SignInNotice {
    /** Since the last sign-in: somebody else may know the password. */
    wrongCodes: number;
    /** Set after a recovery code. */
    recoveryCodesLeft?: number;
}
const notices = new Map<string, SignInNotice>();

/** The notice of the active server, once. */
export function takeSignInNotice(): SignInNotice | undefined {
    const id = getActiveServerId() ?? "";
    const notice = notices.get(id);
    notices.delete(id);
    return notice;
}

/** code is of the second factor. Without the one it needs, the server
 *  refuses with the code second_factor_required (see lib/codeRefused). */
export async function login(
    urlOrProfile: string | ServerProfile,
    username: string,
    password: string,
    code?: string,
): Promise<ServerProfile> {
    const profile =
        typeof urlOrProfile === "string"
            ? findOrCreateProfile(urlOrProfile)
            : urlOrProfile;
    const resp = await postJSON<NewSession>(
        profile.url + "/api/v1/auth/login",
        { username, password, code },
    ).catch((err: unknown) => {
        if (codeRefused(err)) throw err;
        return refusedCredential(401, t("common:errors.wrongCredentials"))(signInRefusal(err));
    });
    return adoptSession(profile, resp, password);
}

/** Signs in with what the server answered. */
export function adoptSession(urlOrProfile: string | ServerProfile, resp: NewSession, password = ""): ServerProfile {
    const profile = typeof urlOrProfile === "string" ? findOrCreateProfile(urlOrProfile) : urlOrProfile;
    if (resp.wrong_codes || resp.recovery_codes_left !== undefined) {
        notices.set(profile.id, { wrongCodes: resp.wrong_codes ?? 0, recoveryCodesLeft: resp.recovery_codes_left });
    }
    storeSession(profile, resp, password);
    setActiveServerId(profile.id);
    return profile;
}

export async function bootstrap(
    urlOrProfile: string | ServerProfile,
    secret: string,
    username: string,
    password: string,
): Promise<ServerProfile> {
    const profile =
        typeof urlOrProfile === "string"
            ? findOrCreateProfile(urlOrProfile)
            : urlOrProfile;
    const resp = await postJSON<NewSession>(
        profile.url + "/api/v1/auth/bootstrap",
        { secret, username, password },
        // i18n-ignore: the forms go by the class of the error
    ).catch(refusedCredential(401, "Wrong bootstrap secret"));
    // The step after this one sets up a second factor, which takes the password.
    sessions.set(profile.id, { ...storeSession(profile, resp, password), typedPassword: password });
    setActiveServerId(profile.id);
    return profile;
}

// switchServer flips the active pointer and reports whether the
// target has a live session. Cold-boots one from localStorage if
// possible; otherwise the caller routes to /login.
export async function switchServer(id: string): Promise<{ loggedIn: boolean }> {
    setActiveServerId(id);
    if (sessions.has(id)) {
        return { loggedIn: true };
    }
    const profile = getServer(id);
    const persisted = readPersisted()[id];
    if (!profile || !persisted) return { loggedIn: false };
    const session = hydrateFromPersisted(profile, persisted);
    return { loggedIn: session !== null };
}

// forgetServer drops the in-memory session and the persisted token
// for one server. The ServerProfile itself stays — "Sign out" in
// Manage Servers uses this; "Remove server" also calls through to
// servers.removeServer() afterwards.
export function forgetServer(id: string): void {
    sessions.delete(id);
    dropPersisted(id);
    emit();
}

export function forgetAndRemoveServer(id: string): void {
    removeServer(id);
    forgetServer(id);
}

// --- Change password / logout --------------------------------------

export async function changePassword(
    oldPassword: string,
    newPassword: string,
    revokeTokens = false,
): Promise<void> {
    // Server preserves the caller's session through the cascade, so
    // we don't drop local state on success — only on a failure that
    // bounced us out anyway.
    await authFetch("/api/v1/auth/password", {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        // revoke_tokens also revokes every personal access token of
        // the caller; off by default so scripts keep working.
        body: JSON.stringify({
            old_password: oldPassword,
            new_password: newPassword,
            revoke_tokens: revokeTokens,
        }),
        // 403, not 401: the session is fine, only the typed password is not.
    }).catch(refusedCredential(403, t("common:errors.wrongCurrentPassword")));
    // No local rotation needed — the caller's pst_ token is still
    // valid (the cascade kills only "other" sessions). Re-emit so
    // any UI subscribed to session changes refreshes.
    emit();
}

export async function logout(): Promise<void> {
    const s = getSession();
    if (!s) return;
    const url = s.serverURL + "/api/v1/auth/logout";
    const token = s.sessionToken;
    sessions.delete(s.serverId);
    dropPersisted(s.serverId);
    emit();
    try {
        // /logout sits behind RequireAuth — bearer carries the
        // session id. No body needed.
        await fetchWithin(url, { method: "POST", headers: { Authorization: "Bearer " + token } }, () => {});
    } catch {
        // ignore — local state is already cleared
    }
}

// --- authFetch ------------------------------------------------------

export class StaleServerResponseError extends Error {
    constructor(public serverIdAtCall: string, public activeServerIdNow: string | null) {
        // i18n-ignore: humanizeError goes by the name
        super(`response for server ${serverIdAtCall} arrived after switch to ${activeServerIdNow ?? "none"}`);
    }
}

export class SessionExpiredError extends Error {
    constructor(public serverId: string) {
        // i18n-ignore: humanizeError goes by the name
        super(`session expired for server ${serverId}`);
        this.name = "SessionExpiredError";
    }
}

const asItIs = (r: Response) => r;

/** The limit is for the answer to begin: whoever streams its body has none. */
export async function authFetch(path: string, init: RequestOptions = {}): Promise<Response> {
    return request(path, init, asItIs);
}

async function request<T>(path: string, init: RequestOptions, read: (r: Response) => T | Promise<T>): Promise<T> {
    const id = getActiveServerId();
    if (!id) throw new Error(t("common:error.notLoggedIn"));
    return send(id, path, init, async (r) => {
        // Cross-server race guard: if the user switched while the fetch
        // was in flight, reject so the caller doesn't merge a stale
        // response into the new server's state.
        const active = getActiveServerId();
        if (active !== id) throw new StaleServerResponseError(id, active);
        await refuseErrors(id, r);
        return read(r);
    });
}

/** authFetch on this server, whichever is active: for work that goes on
 *  after the user switched to another. */
export async function authFetchOn(serverId: string, path: string, init: RequestOptions = {}): Promise<Response> {
    return send(serverId, path, init, async (r) => {
        await refuseErrors(serverId, r);
        return r;
    });
}

/** The setup is done, or needed: the pages follow (layout/RequireAuth). */
/** The setup is over, with a second factor or without. */
export function forgetTypedPassword(): void {
    const s = getSession();
    if (s?.typedPassword && !s.mustSetUp) sessions.set(s.serverId, { ...s, typedPassword: undefined });
}

export function setMustSetUp(serverId: string, mustSetUp: boolean): void {
    const s = sessions.get(serverId);
    if (!s || !!s.mustSetUp === mustSetUp) return;
    sessions.set(serverId, { ...s, mustSetUp, typedPassword: undefined });
    emit();
}

async function refuseErrors(id: string, r: Response): Promise<void> {
    // 304 only answers a request that sent If-None-Match; the caller
    // that sent it handles it (see authJSONRevalidated).
    if (!r.ok && r.status !== 304) {
        const err = await errorOf(r);
        if (err.code === "second_factor_setup_required") setMustSetUp(id, true);
        throw err;
    }
}

async function send<T>(id: string, path: string, init: RequestOptions, read: (r: Response) => T | Promise<T>): Promise<T> {
    let session = sessions.get(id);
    if (!session) {
        // Cold path: try the persisted token before failing.
        const profile = getServer(id);
        const persisted = readPersisted()[id];
        if (!profile || !persisted) throw new Error(t("common:error.notLoggedIn"));
        const hydrated = hydrateFromPersisted(profile, persisted);
        if (!hydrated) throw new Error(t("common:error.notLoggedIn"));
        session = hydrated;
    }

    const headers = new Headers(init.headers);
    headers.set("Authorization", "Bearer " + session.sessionToken);
    const proof = signInProof();
    if (proof && id === getActiveServerId()) headers.set("X-Platypus-Sign-In-Proof", proof);
    return fetchWithin(session.serverURL + path, { ...init, headers }, async (r) => {
        if (r.status === 401) {
            // Session revoked / idle-expired — there is no refresh dance
            // anymore. Drop local state so the caller can route to
            // /login cleanly.
            forgetServer(id);
            throw new SessionExpiredError(id);
        }
        return read(r);
    });
}

export async function authJSON<T>(path: string, init: RequestOptions = {}): Promise<T> {
    return request(path, init, (r) => r.json() as Promise<T>);
}

// Bodies kept per server and path for authJSONRevalidated, with the
// ETag the server sent them under.
const revalidated = new Map<string, { etag: string; body: unknown }>();
// Every search and filter of a list is a path of its own: keep the last ones.
const REVALIDATED_MAX = 100;

// authJSONRevalidated is authJSON for endpoints that send an ETag: it
// sends If-None-Match with the last ETag for this path and, on 304,
// returns the body it kept (the same object, so React Query sees no
// change). An unchanged poll then costs the server two small queries
// and the network no body.
export async function authJSONRevalidated<T>(path: string): Promise<T> {
    const key = `${getActiveServerId() ?? ""} ${path}`;
    const prev = revalidated.get(key);
    const { body, etag } = await request(path, prev ? { headers: { "If-None-Match": prev.etag } } : {}, async (r) =>
        r.status === 304 && prev ? { body: prev.body as T, etag: prev.etag } : { body: (await r.json()) as T, etag: r.headers.get("ETag") },
    );
    revalidated.delete(key);
    if (etag) revalidated.set(key, { etag, body });
    if (revalidated.size > REVALIDATED_MAX) revalidated.delete(revalidated.keys().next().value!);
    return body;
}

// --- Public (unauthenticated) probe --------------------------------

export interface PublicServerInfo {
    product: string;
    admin_bootstrapped: boolean;
    /** A new server that can take a backup; missing on an older one. */
    can_restore?: boolean;
    /** Of a new password; missing on an older one. */
    min_password_length?: number;
}

export class ProbeError extends Error {
    constructor(
        message: string,
        public override readonly cause?: unknown,
    ) {
        super(message);
        this.name = "ProbeError";
    }
}

function friendlyFetchError(err: unknown): string {
    const raw = err instanceof Error ? err.message : String(err);
    if (/Failed to fetch|NetworkError|ECONNREFUSED|ENOTFOUND/i.test(raw)) {
        return t("common:probe.unreachable");
    }
    return raw;
}

export async function probeServer(url: string): Promise<PublicServerInfo> {
    const base = normaliseURL(url);
    let r: Response;
    try {
        r = await fetchWithin(base + "/api/v1/auth/info", {}, asItIs);
    } catch (err) {
        throw new ProbeError(friendlyFetchError(err), err);
    }
    if (r.status === 404) {
        throw new ProbeError(
            t("common:probe.notPlatypus"),
        );
    }
    if (!r.ok) {
        throw new ProbeError(
            t("common:probe.status", { status: r.status }),
        );
    }
    try {
        const body = (await r.json()) as PublicServerInfo;
        if (body.product !== "platypus") {
            throw new ProbeError(
                t("common:probe.notPlatypus"),
            );
        }
        return body;
    } catch (err) {
        if (err instanceof ProbeError) throw err;
        throw new ProbeError(
            t("common:probe.unexpected"),
            err,
        );
    }
}

// --- Compat shim ---------------------------------------------------

// refresh() existed in the old JWT pair model. The session model has
// no refresh — the export is kept as a deprecation no-op so any
// imports still in flight don't fail at module load. New code should
// not call this.
export async function refresh(_serverId?: string): Promise<boolean> {
    return false;
}
