// Bulk actions and the stored tasks they create (#533). Mirrors
// internal/api/handler_bulk_exec_v2.go and handler_bulk_tasks_v1.go.
//
// A bulk action goes to exactly the agents named; selector only records
// how they were chosen (e.g. "tag:env=prod"). The web UI always starts one
// with async: the server answers with the task at once and goes on by
// itself.

import { authJSON } from "../auth";
import type { BulkInstallRow } from "./agents/plugins";
import { type Page, fetchRest, pagePath } from "./paging";

export type BulkTaskKind = "exec" | "agent_upgrade" | "plugin_install" | "plugin_upgrade";

export type BulkHostState = "queued" | "running" | "succeeded" | "failed" | "offline" | "cancelled" | "unknown";

/** Mirrors operations.BulkTaskView. Times are Unix milliseconds. */
export interface BulkTask {
    id: string;
    kind: BulkTaskKind;
    /** In one line, what it does: the command, the plugin or the version. */
    title: string;
    state: "running" | "finished";
    hosts: number;
    /** Hosts per state. */
    counts: Partial<Record<BulkHostState, number>>;
    /** Hosts per code (BulkTaskHost.code). */
    codes?: Record<string, number>;
    selector?: string;
    max_concurrency: number;
    /** The task this one repeats for some of its hosts. */
    retry_of?: string;
    created_by: string;
    created_by_name?: string;
    created_at_ms: number;
    cancelled_at_ms?: number;
    finished_at_ms?: number;
    /** What was asked for; its fields depend on kind. Not in a list. */
    request?: BulkTaskRequest;
}

export interface BulkTaskRequest {
    command?: string;
    args?: string[];
    shell?: boolean;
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
}

/** One host of a task. Mirrors operations.BulkTaskHostView. */
export interface BulkTaskHost {
    /** Its place in the task. */
    seq: number;
    host_id: string;
    agent_id: string;
    hostname: string;
    state: BulkHostState;
    /** Refines state, such as exit_nonzero or no_reply. */
    code?: string;
    error?: string;
    started_at_ms?: number;
    finished_at_ms?: number;
    /** For a command that ran: its exit code and the start of its output. */
    exit_code?: number;
    output?: string;
    upgrade?: {
        phase: string;
        resolved_version?: string;
        error_code?: string;
        error_message?: string;
        bytes_done?: number;
        bytes_total?: number;
    };
    plugin?: BulkInstallRow;
    /** All that is kept of a command's output; on a single host only. */
    result?: BulkExecOutput;
}

export interface BulkExecOutput {
    /** Base64, as Go encodes []byte, each cut to 16 KiB. */
    stdout?: string;
    stderr?: string;
    stdout_truncated?: boolean;
    stderr_truncated?: boolean;
    /** Size of the full output. */
    stdout_bytes?: number;
    stderr_bytes?: number;
}

export interface BulkExecRequest {
    agent_ids: string[];
    /** Program to run or, with shell, a line for the shell of each host. */
    command: string;
    args?: string[];
    /** `sh -c`, on Windows hosts `cmd /c`. */
    shell?: boolean;
    timeout_ms?: number;
    selector?: string;
}

/** Server-side bounds of a bulk call. */
export const MAX_BULK_AGENTS = 500;
export const BULK_EXEC_DEFAULT_TIMEOUT_S = 30;
export const BULK_EXEC_MAX_TIMEOUT_S = 300;

const base = (pid: string) => `/api/v1/projects/${encodeURIComponent(pid)}`;
const taskPath = (pid: string, id: string) => `${base(pid)}/bulk_tasks/${encodeURIComponent(id)}`;

/** Sends a JSON body. */
export function postJSON<T>(path: string, body: object): Promise<T> {
    return authJSON<T>(path, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
    });
}

/** Runs a command on many hosts. */
export function startBulkExec(pid: string, body: BulkExecRequest): Promise<BulkTask> {
    return postJSON(`${base(pid)}/agents/bulk/exec`, { ...body, async: true });
}

export interface BulkTaskQuery {
    /** None: every kind the caller may see. */
    kinds?: readonly string[];
    /** Unfinished tasks only. */
    active?: boolean;
}

/** One page of a project's tasks, newest first. The server leaves out the
 *  kinds the caller may not see. */
export async function listBulkTasks(pid: string, query: BulkTaskQuery = {}, cursor?: string): Promise<Page<BulkTask>> {
    const p = new URLSearchParams();
    if (query.kinds?.length) p.set("kind", query.kinds.join(","));
    if (query.active) p.set("active", "true");
    const r = await authJSON<{ tasks: BulkTask[]; next_cursor?: string }>(
        pagePath(`${base(pid)}/bulk_tasks?${p}`, { cursor }),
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

export function getBulkTaskHost(pid: string, id: string, seq: number): Promise<BulkTaskHost> {
    return authJSON(`${taskPath(pid, id)}/hosts/${seq}`);
}

/** Cancels the hosts not started yet; running ones finish. */
export function cancelBulkTask(pid: string, id: string): Promise<BulkTask> {
    return postJSON(`${taskPath(pid, id)}/cancel`, {});
}

export interface BulkRetry {
    /** As for listBulkTaskHosts. */
    states: string[];
    /** Plugin tasks: approves the scope change with this digest and
     *  repeats only the hosts that wait for it. */
    confirm_scope_change?: true;
    scope_digest?: string;
}

/** Repeats a finished task on its hosts in these states; answers with the
 *  new task. */
export function retryBulkTask(pid: string, id: string, retry: BulkRetry): Promise<BulkTask> {
    return postJSON(`${taskPath(pid, id)}/retry`, retry);
}
