// One command on many hosts. It runs in the shell of the terminal, on each host by itself.

import type * as api from "@/lib/api/schema.gen";

import { openShell } from "../shell/open";
import { changed } from "../world/changes";
import { world } from "../world/current";
import type { Host } from "../world/host";
import type { Person } from "../world/people";
import { hash } from "../world/random";
import { fleet, hostsIn } from "../world/world";
import { VERSION } from "./about";
import { hasTag } from "./host_tags";
import { lets, page, valuesOf } from "./pages";
import { P, type Routes, notFound } from "./server";

type OnHost = api.BulkTaskHostResponse;
export type Task = Pick<api.BulkTaskView, "id" | "kind" | "title" | "request" | "selector" | "created_at_ms" | "cancelled_at_ms" | "retry_of" | "script_id" | "scheduled"> & {
    project_id: string;
    who: Person;
    hosts: OnHost[];
    /** What it does on one host. */
    work: Work;
};
export type Work = (h: Host, request: Record<string, unknown>, row: OnHost) => Promise<Partial<OnHost>>;
type New = Pick<Task, "kind" | "title" | "request" | "selector" | "retry_of" | "script_id" | "scheduled" | "work"> & { id?: string; project_id?: string };

const tasks: Task[] = [];
const encode = (text: string) => btoa(String.fromCharCode(...new TextEncoder().encode(text)));
const latency = (h: Host) => h.facts.latency + 90 + Math.floor(hash(h.seed, 51) * 160);

export const tasksIn = (project = "") => tasks.filter((t) => t.project_id === project).sort((a, b) => b.created_at_ms - a.created_at_ms);

export async function execute(h: Host, request: Record<string, unknown>): Promise<Partial<OnHost>> {
    let output = "";
    const shell = openShell(h, { write: (text) => void (output += text), columns: 0 });
    const signal = AbortSignal.timeout(Number(request.timeout_ms) || 30_000);
    const code = await shell.run([request.command, ...((request.args as string[] | undefined) ?? [])].join(" "), signal);
    shell.end();
    const ran = { exit_code: code, output: output.trimEnd().split("\n").at(-1), result: { agent_id: h.agentID, ok: code === 0, exit_code: code, [code === 0 ? "stdout" : "stderr"]: encode(output) } };
    if (signal.aborted) return { ...ran, state: "failed", code: "timeout", error: "the command took too long" };
    return code === 0 ? { ...ran, state: "succeeded" } : { ...ran, state: "failed", code: "exit_nonzero" };
}

const queued = (hosts: Host[]) => hosts.map((h, seq): OnHost => ({ seq, host_id: h.id, hostname: h.facts.name, agent_id: h.agentID, state: "queued" }));
const hostOfRow = (row: OnHost) => fleet.find((h) => h.id === row.host_id)!;

function add(who: Person, at: number, hosts: Host[], more: New): Task {
    const task = { id: `task-${tasks.length + 1}`, project_id: hosts[0]?.project.id ?? "", who, created_at_ms: at, hosts: queued(hosts), ...more };
    tasks.unshift(task);
    return task;
}

async function run(task: Task, row: OnHost) {
    const h = hostOfRow(row);
    if (!h.online && task.kind !== "host_report") return void Object.assign(row, { state: "offline" });
    await new Promise((resolve) => setTimeout(resolve, latency(h) * (1 + row.seq / 4)));
    // It may have been cancelled in between.
    if (row.state !== "queued") return;
    Object.assign(row, { state: "running", started_at_ms: Date.now() });
    changed();
    const result = await task.work(h, task.request ?? {}, row);
    if ((row as OnHost).state !== "running") return; // cancelled
    Object.assign(row, result, { finished_at_ms: Date.now() + latency(h) });
    changed();
}

/** One of before: what the command says is what it says now, for nothing it reads has changed since. */
export function pastTask(who: Person, at: number, hosts: Host[], more: New) {
    const task = add(who, at * 1000, hosts, more);
    for (const row of task.hosts) {
        const h = hostOfRow(row);
        void task.work(h, task.request!, row).then((result) => Object.assign(row, result, { started_at_ms: task.created_at_ms + 40 + row.seq * 3, finished_at_ms: task.created_at_ms + 40 + latency(h) }));
    }
}

const upgraded = world.clock.at(27, "19:12:44") * 1000;
for (const project of world.projects) {
    const hosts = hostsIn(project.id);
    const upgrade = add(world.visitor, upgraded, hosts, { kind: "agent_upgrade", title: `${VERSION} (stable)`, request: { target_version: VERSION, channel: "stable" }, work: execute });
    for (const row of upgrade.hosts) {
        const start = upgraded + 60 + Math.floor(row.seq / 4) * 9400;
        Object.assign(row, { state: "succeeded", upgrade: { phase: "", status: "exited", resolved_version: VERSION }, started_at_ms: start, finished_at_ms: start + 6100 + Math.floor(hash(row.seq, 52) * 5200) } satisfies Partial<OnHost>);
    }
    for (const { who, at, command, tag } of project.tasks) {
        pastTask(who, at, hosts.filter((h) => (tag ? hasTag(h, tag) : h.linux)), { kind: "exec", title: command, request: { command, shell: true, timeout_ms: 30_000 }, selector: tag && `tag:${tag}`, work: execute });
    }
    // Of what is done on the page of one host. Nothing else on the hosts tells of these.
    const [first] = hosts.filter((h) => h.linux);
    const docker = hosts.find((h) => h.containers.length > 0);
    const past = (h: Host | undefined, day: number, time: string, kind: Task["kind"], title: string, end: Partial<OnHost>) =>
        h && pastTask(world.visitor, world.clock.workday(day, time), [h], { kind, title, request: {}, work: async () => end });
    past(first, 2, "11:20:16", "file_delete", "38 in /tmp/", { state: "succeeded", removed: { total: 38, done: 38, left: 0 } });
    past(first, 3, "15:41:09", "inventory_read", "services", { state: "succeeded" });
    past(first, 4, "10:07:52", "service_action", `enable ${first?.services[0]?.name}`, { state: "succeeded" });
    past(docker, 5, "14:33:28", "container_action", `restart ${docker?.containers[0]?.name}`, { state: "failed", code: "timeout", error: "the host did not answer in time" });
}

const NO_RETRY = ["service_action", "container_action"];
/** What can be stopped while it runs. */
const STOPS = ["security_scan", "config_audit", "file_delete", "file_trash"];

function percentOf({ removed, job, upgrade }: OnHost): number | undefined {
    const [done, total] = removed ? [removed.done + removed.left, removed.total] : job ? [job.done, job.total] : [upgrade?.bytes_done ?? 0, upgrade?.bytes_total ?? 0];
    return total ? Math.round((done / total) * 100) : undefined;
}

/** Files are deleted again only from where the last task ended. */
function retryOf({ id, kind }: Pick<Task, "id" | "kind">, finished: boolean) {
    const next = (kind === "file_delete" || kind === "file_trash") && tasks.find((t) => t.retry_of === id);
    return { can_retry: finished && !NO_RETRY.includes(kind) && !next, ...(next && { retried_as: next.id }) };
}

const itemsOf = ({ removed: r }: OnHost) => r && { done: r.done + r.left, total: r.total };
const isDone = (row: OnHost) => row.state !== "queued" && row.state !== "running";
const countBy = (rows: OnHost[], of: (r: OnHost) => string) => Object.fromEntries([...Map.groupBy(rows, of)].map(([k, all]) => [k, all.length]));

export function viewOf({ who, hosts, work: _work, ...task }: Task): api.BulkTaskView {
    const finished = hosts.every(isDone);
    return {
        ...task, created_by: who.id, created_by_name: who.name, hosts: hosts.length, max_concurrency: 16, state: finished ? "finished" : "running",
        ...(hosts.length === 1 && { hostname: hosts[0]!.hostname, ...(["running", "cancelled"].includes(hosts[0]!.state) && { percent: percentOf(hosts[0]!), items: itemsOf(hosts[0]!) }) }), ...retryOf(task, finished),
        can_cancel: !finished && (STOPS.includes(task.kind) || hosts.some((r) => r.state === "queued")),
        counts: countBy(hosts, (r) => r.state), codes: countBy(hosts.filter((r) => r.code), (r) => r.code!), ...(finished && { finished_at_ms: Math.max(task.created_at_ms, ...hosts.map((r) => r.finished_at_ms ?? 0)) }),
    };
}

export function taskOf(id = ""): Task {
    const task = tasks.find((t) => t.id === id);
    if (!task) throw notFound("task");
    return task;
}

/** A filter is a state, state:code or state:!code. */
function fits(row: OnHost, query: URLSearchParams): boolean {
    const asked = valuesOf(query, "state");
    return asked.length === 0 || asked.some((a) => {
        const [state, code] = a.split(":");
        return row.state === state && (!code || (code.startsWith("!") ? row.code !== code.slice(1) : row.code === code));
    });
}

/** A new one, that begins at once. */
export function addTask(who: Person, hosts: Host[], more: New): Task {
    const task = add(who, Date.now(), hosts, more);
    void Promise.all(task.hosts.map((row) => run(task, row))).then(changed);
    return task;
}
const start = (agents: string[], more: New) => viewOf(addTask(world.visitor, agents.flatMap((id) => fleet.find((h) => h.agentID === id) ?? []), more));

export const bulkTaskRoutes: Routes = {
    [`POST ${P}/agents/bulk/exec`]: async (c) => {
        const { agent_ids: agents, selector, async: _, ...request } = await c.json<api.BulkExecRequest>();
        return start(agents, { kind: "exec", title: [request.command, ...(request.args ?? [])].join(" "), request, selector, work: execute });
    },
    [`GET ${P}/bulk_tasks`]: ({ at, query }): api.BulkTasksResponse => {
        const { items, next_cursor } = page(tasksIn(at.project).filter((t) => lets(query, "kind", t.kind) && lets(query, "script_id", t.script_id) && (!query.has("host_id") || t.hosts.some((row) => row.host_id === query.get("host_id")))).map(viewOf).filter((t) => !query.has("active") || t.state === "running"), query);
        return { tasks: items, next_cursor };
    },
    [`GET ${P}/bulk_tasks/:task`]: ({ at }) => viewOf(taskOf(at.task)),
    [`GET ${P}/bulk_tasks/:task/hosts`]: ({ at, query }) => {
        const { items, next_cursor } = page(taskOf(at.task).hosts.filter((row) => fits(row, query)), query);
        // The packages themselves come with a single host only.
        return { hosts: items.map((row) => (row.packages ? { ...row, packages: { ...row.packages, changes: undefined, log: undefined } } : row)), next_cursor };
    },
    [`GET ${P}/bulk_tasks/:task/hosts/:seq`]: ({ at }) => {
        const row = taskOf(at.task).hosts[Number(at.seq)];
        if (!row) throw notFound("host");
        return row;
    },
    [`POST ${P}/bulk_tasks/:task/cancel`]: ({ at }) => {
        const task = taskOf(at.task);
        for (const row of task.hosts) if (row.state === "queued" || (STOPS.includes(task.kind) && row.state === "running")) Object.assign(row, { state: "cancelled", code: "cancelled", finished_at_ms: Date.now() });
        task.cancelled_at_ms = Date.now();
        return viewOf(task);
    },
    [`POST ${P}/bulk_tasks/:task/retry`]: async ({ at, json }) => {
        const { id, hosts, kind, title, request, selector, script_id, work } = taskOf(at.task);
        const { states } = await json<{ states?: string[] }>();
        const again = hosts.filter((row) => !states?.length || states.includes(row.state));
        return start(again.map((r) => r.agent_id), { kind, title, request, selector, script_id, work, retry_of: id });
    },
};
