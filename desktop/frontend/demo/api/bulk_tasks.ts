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
type Task = Pick<api.BulkTaskView, "id" | "kind" | "title" | "request" | "selector" | "created_at_ms" | "cancelled_at_ms" | "retry_of"> & { project_id: string; who: Person; hosts: OnHost[] };

const tasks: Task[] = [];
const encode = (text: string) => btoa(String.fromCharCode(...new TextEncoder().encode(text)));
const latency = (h: Host) => h.facts.latency + 90 + Math.floor(hash(h.seed, 51) * 160);

async function execute(h: Host, request: Record<string, unknown>): Promise<Partial<OnHost>> {
    let output = "";
    const shell = openShell(h, { write: (text) => (output += text), columns: 0 });
    const signal = AbortSignal.timeout(Number(request.timeout_ms) || 30_000);
    const code = await shell.run([request.command, ...((request.args as string[] | undefined) ?? [])].join(" "), signal);
    shell.end();
    const ran = { exit_code: code, output: output.trimEnd().split("\n").at(-1), result: { agent_id: h.agentID, ok: code === 0, exit_code: code, [code === 0 ? "stdout" : "stderr"]: encode(output) } };
    if (signal.aborted) return { ...ran, state: "failed", code: "timeout", error: "the command took too long" };
    return code === 0 ? { ...ran, state: "succeeded" } : { ...ran, state: "failed", code: "exit_nonzero" };
}

const queued = (hosts: Host[]) => hosts.map((h, seq): OnHost => ({ seq, host_id: h.id, hostname: h.facts.name, agent_id: h.agentID, state: "queued" }));
const hostOfRow = (row: OnHost) => fleet.find((h) => h.id === row.host_id)!;

function add(who: Person, at: number, hosts: Host[], more: Pick<Task, "kind" | "title" | "request" | "selector" | "retry_of">): Task {
    const task = { id: `task-${tasks.length + 1}`, project_id: hosts[0]?.project.id ?? "", who, created_at_ms: at, hosts: queued(hosts), ...more };
    tasks.unshift(task);
    return task;
}

async function run(task: Task, row: OnHost) {
    const h = hostOfRow(row);
    if (!h.online) return void Object.assign(row, { state: "offline" });
    await new Promise((resolve) => setTimeout(resolve, latency(h) * (1 + row.seq / 4)));
    // It may have been cancelled in between.
    if (row.state !== "queued") return;
    Object.assign(row, { state: "running", started_at_ms: Date.now() });
    const result = await execute(h, task.request ?? {});
    Object.assign(row, result, { finished_at_ms: Date.now() + latency(h) });
    changed();
}

/** One of before: what the command says is what it says now, for nothing it reads has changed since. */
function before(who: Person, at: number, hosts: Host[], command: string, selector?: string) {
    const task = add(who, at * 1000, hosts, { kind: "exec", title: command, request: { command, shell: true, timeout_ms: 30_000 }, selector });
    for (const row of task.hosts) {
        const h = hostOfRow(row);
        void execute(h, task.request!).then((result) => Object.assign(row, result, { started_at_ms: task.created_at_ms + 40 + row.seq * 3, finished_at_ms: task.created_at_ms + 40 + latency(h) }));
    }
}

const upgraded = world.clock.at(27, "19:12:44") * 1000;
for (const project of world.projects) {
    const hosts = hostsIn(project.id);
    const upgrade = add(world.visitor, upgraded, hosts, { kind: "agent_upgrade", title: `${VERSION} (stable)`, request: { target_version: VERSION, channel: "stable" } });
    for (const row of upgrade.hosts) {
        const start = upgraded + 60 + Math.floor(row.seq / 4) * 9400;
        Object.assign(row, { state: "succeeded", upgrade: { phase: "", status: "exited", resolved_version: VERSION }, started_at_ms: start, finished_at_ms: start + 6100 + Math.floor(hash(row.seq, 52) * 5200) } satisfies Partial<OnHost>);
    }
    for (const { who, at, command, tag } of project.tasks) before(who, at, hosts.filter((h) => (tag ? hasTag(h, tag) : h.linux)), command, tag && `tag:${tag}`);
}

const isDone = (row: OnHost) => row.state !== "queued" && row.state !== "running";
const countBy = (rows: OnHost[], of: (r: OnHost) => string) => Object.fromEntries([...Map.groupBy(rows, of)].map(([k, all]) => [k, all.length]));

function view({ who, hosts, ...task }: Task): api.BulkTaskView {
    const finished = hosts.every(isDone);
    return {
        ...task, created_by: who.id, created_by_name: who.name, hosts: hosts.length, max_concurrency: 16, state: finished ? "finished" : "running",
        counts: countBy(hosts, (r) => r.state), codes: countBy(hosts.filter((r) => r.code), (r) => `${r.state}:${r.code}`), ...(finished && { finished_at_ms: Math.max(task.created_at_ms, ...hosts.map((r) => r.finished_at_ms ?? 0)) }),
    };
}

function taskOf(id = ""): Task {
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

function start(agents: string[], more: Parameters<typeof add>[3]): api.BulkTaskView {
    const task = add(world.visitor, Date.now(), agents.flatMap((id) => fleet.find((h) => h.agentID === id) ?? []), more);
    void Promise.all(task.hosts.map((row) => run(task, row))).then(changed);
    return view(task);
}

export const bulkTaskRoutes: Routes = {
    [`POST ${P}/agents/bulk/exec`]: async (c) => {
        const { agent_ids: agents, selector, async: _, ...request } = await c.json<api.BulkExecRequest>();
        return start(agents, { kind: "exec", title: [request.command, ...(request.args ?? [])].join(" "), request, selector });
    },
    [`GET ${P}/bulk_tasks`]: ({ at, query }): api.BulkTasksResponse => {
        const { items, next_cursor } = page(tasks.filter((t) => t.project_id === at.project).map(view).filter((t) => lets(query, "kind", t.kind) && (!query.has("active") || t.state === "running")), query);
        return { tasks: items, next_cursor };
    },
    [`GET ${P}/bulk_tasks/:task`]: ({ at }) => view(taskOf(at.task)),
    [`GET ${P}/bulk_tasks/:task/hosts`]: ({ at, query }) => {
        const { items, next_cursor } = page(taskOf(at.task).hosts.filter((row) => fits(row, query)), query);
        return { hosts: items, next_cursor };
    },
    [`GET ${P}/bulk_tasks/:task/hosts/:seq`]: ({ at }) => {
        const row = taskOf(at.task).hosts[Number(at.seq)];
        if (!row) throw notFound("host");
        return row;
    },
    [`POST ${P}/bulk_tasks/:task/cancel`]: ({ at }) => {
        const task = taskOf(at.task);
        for (const row of task.hosts) if (row.state === "queued") row.state = "cancelled";
        task.cancelled_at_ms = Date.now();
        return view(task);
    },
    [`POST ${P}/bulk_tasks/:task/retry`]: async ({ at, json }) => {
        const { kind, title, request, selector, id, hosts } = taskOf(at.task);
        const { states } = await json<{ states?: string[] }>();
        const again = hosts.filter((row) => !states?.length || states.includes(row.state));
        return start(again.map((r) => r.agent_id), { kind, title, request, selector, retry_of: id });
    },
};
