// Bulk actions and the stored tasks they create (#533). Mirrors
// internal/api/handler_bulk_exec_v2.go and handler_bulk_tasks_v1.go.
//
// A bulk action goes to exactly the agents named; selector only records
// how they were chosen (e.g. "tag:env=prod"). The web UI always starts one
// with async: the server answers with the task at once and goes on by
// itself.

import { authJSON } from "../auth";
import { type Page, fetchRest, pagePath } from "./paging";
import type * as api from "./schema.gen";
import type { Refine } from "./refine";

export type BulkTaskKind = api.BulkTaskView["kind"];

export type BulkHostState = api.BulkTaskHostResponse["state"];

/** Mirrors operations.BulkTaskView. Times are Unix milliseconds. */
export type BulkTask = Refine<api.BulkTaskView, { counts: Partial<Record<BulkHostState, number>>; request?: BulkTaskRequest }>;

export type BulkTaskRequest = {
    command?: string;
    args?: string[];
    shell?: boolean;
    /** Of a script, whose text is the command. */
    interpreter?: string;
    cwd?: string;
    timeout_ms?: number;
    /** The environment variables; their values are not kept. */
    env_names?: string[];
    target_version?: string;
    channel?: string;
    plugin_id?: string;
    version?: string;
    source?: string;
    publisher_key_id?: string;
    granted_capabilities?: string[];
    address?: string;
    port?: number;
    tls?: boolean;
    /** Of package updates. */
    security_only?: boolean;
    /** Of package updates for a known vulnerability. */
    vulnerability?: string;
    packages?: string[];
    restart?: boolean;
    check_id?: string;
    /** Of SSH keys; a name is a key's comment, or empty. */
    fingerprints?: string[];
    names?: string[];
    user?: string;
    last_way_in?: boolean;
    of?: string;
    /** Of a file: its name where it came from, and where it goes. */
    name?: string;
    path?: string;
    size?: number;
    sha256?: string;
    owner?: string;
    mode?: string;
    /** Of files to delete or to move to the trash. */
    paths?: string[];
    recursive?: boolean;
    /** Of a host report. */
    commands?: boolean;
    values?: boolean;
};

/** One host of a task. Mirrors operations.BulkTaskHostView. */
export type BulkTaskHost = api.BulkTaskHostResponse;

export type BulkExecOutput = api.BulkExecResult;

export type BulkExecRequest = api.BulkExecRequest;

export type ConnectionCheck = api.ConnectionCheck;

/** Server-side bounds of a bulk call. */
export const MAX_BULK_AGENTS = 500;
export const BULK_EXEC_DEFAULT_TIMEOUT_S = 30;
export const BULK_EXEC_MAX_TIMEOUT_S = 300;

const base = (pid: string) => `/api/v1/projects/${encodeURIComponent(pid)}`;
const taskPath = (pid: string, id: string) => `${base(pid)}/bulk_tasks/${encodeURIComponent(id)}`;

/** Sends a JSON body. */
export function postJSON<T>(path: string, body: object, waitMs?: number): Promise<T> {
    return authJSON<T>(path, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
        waitMs,
    });
}

/** Puts back the files that a task replaced. */
export function restoreBulkTask(pid: string, taskID: string): Promise<BulkTask> {
    return postJSON(`${base(pid)}/bulk_tasks/${encodeURIComponent(taskID)}/restore`, {});
}

/** Runs a command on many hosts. */
export function startBulkExec(pid: string, body: BulkExecRequest): Promise<BulkTask> {
    return postJSON(`${base(pid)}/agents/bulk/exec`, { ...body, async: true });
}

/** Asks hosts whether they reach one address and port (#606). */
export function startConnectionCheck(pid: string, body: api.BulkConnectRequest): Promise<BulkTask> {
    return postJSON(`${base(pid)}/agents/bulk/connect`, body);
}

export interface BulkTaskQuery {
    /** None: every kind the caller may see. */
    kinds?: readonly string[];
    /** Unfinished tasks only. */
    active?: boolean;
    /** Only the runs of this script. */
    script?: string;
    /** Only the tasks of this host. */
    host?: string;
}

/** One page of a project's tasks, newest first. The server leaves out the
 *  kinds the caller may not see. */
export async function listBulkTasks(pid: string, query: BulkTaskQuery = {}, cursor?: string): Promise<Page<BulkTask>> {
    const p = new URLSearchParams();
    if (query.kinds?.length) p.set("kind", query.kinds.join(","));
    if (query.active) p.set("active", "true");
    if (query.script) p.set("script_id", query.script);
    if (query.host) p.set("host_id", query.host);
    const r = await authJSON<{ tasks: BulkTask[]; next_cursor?: string }>(
        pagePath(`${base(pid)}/bulk_tasks?${p}`, { cursor }),
        // Its answer may be lost, and the next poll waits for it.
        { signal: AbortSignal.timeout(30_000) },
    );
    return { items: r.tasks ?? [], next_cursor: r.next_cursor };
}

export function getBulkTask(pid: string, id: string): Promise<BulkTask> {
    return authJSON(taskPath(pid, id));
}

/** One page of a task's hosts, in the order they were named: all, or those
 *  in one of states, each a state, state:code or state:!code. */
export async function listBulkTaskHosts(
    pid: string,
    id: string,
    states: readonly string[] = [],
    page: { limit?: number; cursor?: string } = {},
): Promise<Page<BulkTaskHost>> {
    const p = new URLSearchParams();
    if (states.length > 0) p.set("state", states.join(","));
    const r = await authJSON<{ hosts: BulkTaskHost[]; next_cursor?: string }>(
        pagePath(`${taskPath(pid, id)}/hosts?${p}`, page),
    );
    return { items: r.hosts ?? [], next_cursor: r.next_cursor };
}

/** Every host of a task that matches, at most 500. */
export async function listAllBulkTaskHosts(pid: string, id: string, states: readonly string[]): Promise<BulkTaskHost[]> {
    const fetchPage = async (cursor?: string) => {
        const page = await listBulkTaskHosts(pid, id, states, { limit: 200, cursor });
        return { ...page, items: page.items.map((h) => ({ ...h, id: String(h.seq) })) };
    };
    return fetchRest(await fetchPage(), fetchPage);
}

/** Waits until a task on one host has ended there. */
export async function taskOfOneEnded(pid: string, id: string): Promise<BulkTaskHost> {
    for (;;) {
        const host = (await listBulkTaskHosts(pid, id)).items[0];
        if (host && host.state !== "queued" && host.state !== "running") return host;
        await new Promise((r) => setTimeout(r, 1000));
    }
}

export function getBulkTaskHost(pid: string, id: string, seq: number): Promise<BulkTaskHost> {
    return authJSON(`${taskPath(pid, id)}/hosts/${seq}`);
}

/** Cancels the hosts not started yet; running ones finish. */
export function cancelBulkTask(pid: string, id: string): Promise<BulkTask> {
    return postJSON(`${taskPath(pid, id)}/cancel`, {});
}

export type BulkRetry = api.BulkTaskRetryRequest;

/** Repeats a finished task on its hosts in these states; answers with the
 *  new task. */
export function retryBulkTask(pid: string, id: string, retry: BulkRetry): Promise<BulkTask> {
    return postJSON(`${taskPath(pid, id)}/retry`, retry);
}
