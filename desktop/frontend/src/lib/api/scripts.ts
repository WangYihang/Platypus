import { authJSON } from "../auth";
import { type BulkTask, postJSON } from "./bulk";
import { MAX_PAGE_LIMIT } from "./paging";
import type { Refine } from "./refine";
import type { Schedule, ScheduleField } from "./schedule";
import type * as api from "./schema.gen";

// Saved scripts (#615), the wire shapes of internal/operations/ops_scripts.go.
// Times are Unix milliseconds.

export type Script = Refine<api.ScriptView, { schedule?: Schedule; last_run?: BulkTask }>;

export type Interpreter = Script["interpreter"];

export type ScriptFields = Refine<Required<api.ScriptFields>, { schedule: ScheduleField }>;

export type ScriptHosts = api.ScriptHosts;

export type ReadyScript = api.ReadyScript;

export type NewHostRun = api.NewHostRunView;

const base = (pid: string) => `/api/v1/projects/${encodeURIComponent(pid)}`;
const path = (pid: string, id: string) => `${base(pid)}/scripts/${encodeURIComponent(id)}`;

/** All of them, without their text: a project has at most 200. */
export async function listScripts(pid: string): Promise<Script[]> {
    const j = await authJSON<{ scripts: Script[] }>(`${base(pid)}/scripts?limit=${MAX_PAGE_LIMIT}`);
    return j.scripts;
}

/** The scripts that come with the server. */
export async function listReadyScripts(pid: string): Promise<ReadyScript[]> {
    const j = await authJSON<api.ReadyScripts>(`${base(pid)}/ready_scripts`);
    return j.scripts;
}

/** The scripts that ran on a host because it was new, the first one first. */
export async function listNewHostRuns(pid: string, hostID: string): Promise<NewHostRun[]> {
    const j = await authJSON<api.NewHostRuns>(`${base(pid)}/hosts/${encodeURIComponent(hostID)}/new_host_runs`);
    return j.runs;
}

export function getScript(pid: string, id: string): Promise<Script> {
    return authJSON(path(pid, id));
}

export function createScript(pid: string, fields: ScriptFields): Promise<Script> {
    return postJSON(`${base(pid)}/scripts`, fields);
}

/** Saves a change that was made on this revision, or fails with 409. */
export function updateScript(pid: string, id: string, revision: number, fields: ScriptFields): Promise<Script> {
    return authJSON(path(pid, id), {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ ...fields, revision }),
    });
}

export function deleteScript(pid: string, id: string): Promise<{ deleted: boolean }> {
    return authJSON(path(pid, id), { method: "DELETE" });
}

/** Runs it as it was at a revision, on these agents or on its own hosts. */
export function runScript(pid: string, { id, revision }: Script, agentIDs?: string[]): Promise<BulkTask> {
    return postJSON(`${path(pid, id)}/run`, { revision, agent_ids: agentIDs });
}

/** Counts the hosts that a script would run on. */
export function countScriptHosts(pid: string, { scope, interpreter }: Pick<ScriptFields, "scope" | "interpreter">): Promise<ScriptHosts> {
    const p = new URLSearchParams({ interpreter });
    if (scope.tag) p.set("tag", scope.tag);
    if (scope.not_tag) p.set("not_tag", scope.not_tag);
    return authJSON(`${base(pid)}/script_hosts?${p}`);
}
