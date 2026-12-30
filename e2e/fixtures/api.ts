import { Buffer } from "node:buffer";
// Tiny REST helpers used by globalSetup to seed the database. Avoid
// pulling in axios/got — these run before tests so a fetch wrapper
// keeps the dep surface small.

export interface BootstrapBody {
    secret: string;
    username: string;
    password: string;
}

export interface LoginBody {
    username: string;
    password: string;
}

// LoginResponse mirrors the Phase-2 /auth/login + /auth/bootstrap shape:
// a single opaque session_token plus server-supplied expiry markers.
// access_token is kept as a JS-side alias of session_token so older
// fixture call-sites that still read .access_token compile until their
// follow-up cleanup; new code should prefer session_token.
export interface LoginResponse {
    session_token: string;
    token_id: string;
    expires_at: string;
    idle_expires_at: string;
    user: { id: string; username: string; role: "admin" | "operator" | "viewer" };
    /** @deprecated alias of session_token for legacy call-sites. */
    access_token: string;
}

// TokenPair is the legacy name kept for any spec still importing it.
export type TokenPair = LoginResponse;

interface RawLoginBody {
    session_token: string;
    token_id: string;
    expires_at: string;
    idle_expires_at: string;
    user: LoginResponse["user"];
}

function aliasAccess(r: RawLoginBody): LoginResponse {
    return { ...r, access_token: r.session_token };
}

export interface ProjectResp {
    id: string;
    slug: string;
    name: string;
}

export async function postJSON<T>(url: string, body: unknown, token?: string, more?: Record<string, string>): Promise<T> {
    const headers: Record<string, string> = { "Content-Type": "application/json", ...more };
    if (token) headers["Authorization"] = `Bearer ${token}`;
    const r = await fetch(url, {
        method: "POST",
        headers,
        body: JSON.stringify(body),
    });
    if (!r.ok) {
        throw new Error(
            `${url} → ${r.status}: ${await r.text()}`,
        );
    }
    return (r.status === 204 ? undefined : await r.json()) as T;
}

export async function bootstrapAdmin(
    backendURL: string,
    body: BootstrapBody,
): Promise<LoginResponse> {
    const r = await postJSON<RawLoginBody>(`${backendURL}/api/v1/auth/bootstrap`, body);
    return aliasAccess(r);
}

export async function loginAPI(
    backendURL: string,
    body: LoginBody,
): Promise<LoginResponse> {
    const r = await postJSON<RawLoginBody>(`${backendURL}/api/v1/auth/login`, body);
    return aliasAccess(r);
}

/** postJSON for what a session only does after the password again: an access
 *  token, a user, a member. */
export async function postConfirmed<T>(backendURL: string, path: string, body: object, session: string, password: string): Promise<T> {
    const { confirmation } = await postJSON<{ confirmation: string }>(`${backendURL}/api/v1/account/confirm`, { account_password: password }, session);
    return postJSON<T>(`${backendURL}${path}`, body, session, { "X-Platypus-Confirmation": confirmation });
}

/** An access token of the user with this session. */
export async function issueAccessToken(backendURL: string, session: string, password: string, body: object): Promise<string> {
    return (await postConfirmed<{ token: string }>(backendURL, "/api/v1/account/pat", body, session, password)).token;
}

export async function createProject(
    backendURL: string,
    token: string,
    name: string,
    slug: string,
): Promise<ProjectResp> {
    return postJSON<ProjectResp>(
        `${backendURL}/api/v1/projects`,
        { name, slug },
        token,
    );
}

export interface PATResponse {
    token_id: string;
    token: string; // plaintext "plt_<id>.<secret>" — only ever returned here
    expires_at: string;
    issued_at: string;
    max_uses: number;
    description?: string;
}

// issuePAT mints a fresh PAT for the given project. The plaintext
// token lives only in this response; callers should stash it.
export async function issuePAT(
    backendURL: string,
    adminToken: string,
    projectID: string,
    opts: { description?: string; ttl_seconds?: number; max_uses?: number } = {},
): Promise<PATResponse> {
    return postJSON<PATResponse>(
        `${backendURL}/api/v1/projects/${projectID}/pat-tokens`,
        {
            description: opts.description ?? "e2e",
            ttl_seconds: opts.ttl_seconds ?? 3600,
            max_uses: opts.max_uses ?? 0,
        },
        adminToken,
    );
}

export interface InstallTrustResp {
    server_key: string;
    tls_ca_pem?: string;
}

// getInstallTrust fetches what a hand-installed agent needs besides
// an enrollment token: the server link key it pins (--server-key /
// PLATYPUS_SERVER_KEY) and, when the server serves its own TLS
// certificate, the extra CA for the HTTPS hop (PLATYPUS_TLS_CA,
// base64 PEM).
export async function getInstallTrust(
    backendURL: string,
    adminToken: string,
): Promise<InstallTrustResp> {
    const r = await fetch(`${backendURL}/api/v1/install/trust`, {
        headers: { Authorization: `Bearer ${adminToken}` },
    });
    if (!r.ok) throw new Error(`get install trust → ${r.status}: ${await r.text()}`);
    return (await r.json()) as InstallTrustResp;
}

// agentTrustEnv turns install trust into the agent's environment.
export function agentTrustEnv(trust: InstallTrustResp): Record<string, string> {
    const env: Record<string, string> = { PLATYPUS_SERVER_KEY: trust.server_key };
    if (trust.tls_ca_pem) {
        env.PLATYPUS_TLS_CA = Buffer.from(trust.tls_ca_pem, "utf8").toString("base64");
    }
    return env;
}

export async function listProjects(
    backendURL: string,
    token: string,
): Promise<ProjectResp[]> {
    const r = await fetch(`${backendURL}/api/v1/projects`, {
        headers: { Authorization: `Bearer ${token}` },
    });
    if (!r.ok) throw new Error(`list projects → ${r.status}: ${await r.text()}`);
    const j = (await r.json()) as { projects?: ProjectResp[] } | ProjectResp[];
    return Array.isArray(j) ? j : j.projects || [];
}

export interface SessionResp {
    id: string;
    project_id: string;
    listener_id: string;
    host_id: string;
    user?: string;
    remote_addr?: string;
    group_dispatch: boolean;
    connected_at: string;
    disconnected_at?: string;
}

export async function listProjectSessions(
    backendURL: string,
    token: string,
    projectID: string,
    opts: { live?: boolean } = {},
): Promise<SessionResp[]> {
    const q = new URLSearchParams();
    if (opts.live !== undefined) q.set("live", String(opts.live));
    const url = `${backendURL}/api/v1/projects/${projectID}/sessions${q.toString() ? `?${q}` : ""}`;
    const r = await fetch(url, { headers: { Authorization: `Bearer ${token}` } });
    if (!r.ok) throw new Error(`list project sessions → ${r.status}: ${await r.text()}`);
    const j = (await r.json()) as { sessions?: SessionResp[] };
    return j.sessions || [];
}

// waitForSessions polls the per-project sessions endpoint. In the
// v2 server only host rows are persisted on agent connect — logical
// sessions aren't created automatically — so new specs should prefer
// waitForHosts. Kept for any legacy caller that asserts directly on
// sessions.
export async function waitForSessions(
    backendURL: string,
    token: string,
    projectID: string,
    min: number,
    timeoutMs = 15_000,
): Promise<SessionResp[]> {
    const deadline = Date.now() + timeoutMs;
    let last: SessionResp[] = [];
    while (Date.now() < deadline) {
        try {
            last = await listProjectSessions(backendURL, token, projectID, { live: true });
            if (last.length >= min) return last;
        } catch {
            /* swallow until deadline */
        }
        await new Promise((r) => setTimeout(r, 250));
    }
    throw new Error(
        `expected ≥${min} live session(s) in project ${projectID} within ${timeoutMs}ms (saw ${last.length})`,
    );
}

export interface HostResp {
    id: string;
    project_id: string;
    agent_id?: string;
    machine_id?: string;
    hostname?: string;
    online: boolean;
}

export async function listProjectHosts(
    backendURL: string,
    token: string,
    projectID: string,
): Promise<HostResp[]> {
    // The list is paged (#518): follow next_cursor to the end.
    const out: HostResp[] = [];
    let cursor = "";
    do {
        const q = new URLSearchParams({ limit: "200" });
        if (cursor) q.set("cursor", cursor);
        const r = await fetch(`${backendURL}/api/v1/projects/${projectID}/hosts?${q}`, {
            headers: { Authorization: `Bearer ${token}` },
        });
        if (!r.ok) throw new Error(`list project hosts → ${r.status}: ${await r.text()}`);
        const j = (await r.json()) as { hosts?: HostResp[]; next_cursor?: string };
        out.push(...(j.hosts || []));
        cursor = j.next_cursor || "";
    } while (cursor);
    return out;
}

// waitForHosts polls the per-project hosts endpoint until at least
// `min` rows appear. The v2 enroll flow upserts a host row on every
// agent enrollment (and on subsequent link connects), so this is the
// reliable "an agent is online" signal for specs that need to wait
// for their fixture agent to show up in the API.
export async function waitForHosts(
    backendURL: string,
    token: string,
    projectID: string,
    min: number,
    timeoutMs = 15_000,
): Promise<HostResp[]> {
    const deadline = Date.now() + timeoutMs;
    let last: HostResp[] = [];
    while (Date.now() < deadline) {
        try {
            last = await listProjectHosts(backendURL, token, projectID);
            if (last.length >= min) return last;
        } catch {
            /* swallow until deadline */
        }
        await new Promise((r) => setTimeout(r, 250));
    }
    throw new Error(
        `expected ≥${min} host(s) in project ${projectID} within ${timeoutMs}ms (saw ${last.length})`,
    );
}

// waitForCommands waits until a new host can run commands and shells. It is
// online first; the server installs the plugin for them seconds later.
export async function waitForCommands(backendURL: string, token: string, projectID: string, hostID: string, plugin = "sys-process"): Promise<void> {
    let last = "";
    for (const deadline = Date.now() + 30_000; Date.now() < deadline; ) {
        const agent = (await listProjectHosts(backendURL, token, projectID)).find((h) => h.id === hostID)?.agent_id;
        const r = await fetch(`${backendURL}/api/v1/projects/${projectID}/agents/${agent}/plugins`, {
            headers: { Authorization: `Bearer ${token}` },
        });
        last = await r.text();
        if (r.ok && last.includes(`"com.platypus.${plugin}"`)) return;
        await new Promise((res) => setTimeout(res, 250));
    }
    throw new Error(`host ${hostID} has no ${plugin}: ${last}`);
}

// waitForBackend polls the login endpoint until it returns 401 (rather
// than connection-refused). 401 is the success signal — the server is
// up and reachable, just declining our empty body.
export async function waitForBackend(backendURL: string, timeoutMs = 30_000): Promise<void> {
    const deadline = Date.now() + timeoutMs;
    let lastErr: unknown;
    while (Date.now() < deadline) {
        try {
            const r = await fetch(`${backendURL}/api/v1/auth/login`, {
                method: "POST",
                headers: { "Content-Type": "application/json" },
                body: "{}",
            });
            // 4xx is fine — the server answered. 5xx still means alive,
            // but we treat it as ready too rather than block.
            if (r.status >= 400) return;
        } catch (e) {
            lastErr = e;
        }
        await new Promise((res) => setTimeout(res, 200));
    }
    throw new Error(
        `backend did not become reachable at ${backendURL} within ${timeoutMs}ms: ${String(lastErr)}`,
    );
}
