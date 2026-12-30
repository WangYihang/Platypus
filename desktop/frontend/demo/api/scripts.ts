// Saved scripts. A run is a task of many hosts, in the shell of the terminal.

import type * as api from "@/lib/api/schema.gen";

import type { ScriptData } from "../world/contract";
import { world } from "../world/current";
import type { Host } from "../world/host";
import type { Person } from "../world/people";
import { now } from "../world/time";
import { fleet, hostsIn, perProject } from "../world/world";
import { addTask, execute, pastTask, tasksIn, viewOf } from "./bulk_tasks";
import { inScope } from "./host_tags";
import { dueFrom, nextRun } from "./schedule";
import { type Call, P, Refusal, type Routes, notFound } from "./server";

type Script = api.ScriptView & { text: string; scope: api.AlertScope; saver: Person };

const runsOn = (h: Host, interpreter = "bash") => (interpreter === "powershell") === (h.os === "windows");
const inside = (project: string, scope: api.AlertScope = {}) => hostsIn(project).filter((h) => inScope(h, scope));
const selector = ({ tag, not_tag }: api.AlertScope) => [tag && `tag:${tag}`, not_tag && `not tag:${not_tag}`].filter(Boolean).join(", ");

const request = (s: Script) => ({ command: s.text, interpreter: s.interpreter, timeout_ms: s.timeout_sec * 1000 });
const taskFor = (s: Script, scheduled = false) => ({ kind: "exec" as const, title: s.name, request: request(s), selector: selector(s.scope), script_id: s.id, ...(scheduled && { scheduled }), work: execute });

const scriptsIn = perProject(({ id: project, scripts }) => scripts.map((data, i) => made(project, i, data)));

// Their runs are among the tasks from the start.
for (const { id } of world.projects) scriptsIn(id);

/** One that is there already, with the runs that it had. */
function made(project: string, i: number, { who, at, name, text, tag, schedule, runs = [] }: ScriptData): Script {
    const script: Script = {
        id: `script-${i + 1}`, project_id: project, name, text, interpreter: "bash", scope: tag ? { tag } : {}, timeout_sec: 300, revision: 1, created_at_ms: at * 1000, updated_at_ms: at * 1000, updated_by: who.id, updated_by_name: who.name, saver: who,
        ...(schedule && { schedule, next_run_at_ms: nextRun(schedule) * 1000 }),
    };
    const hosts = inside(project, script.scope).filter((h) => runsOn(h));
    for (const run of runs) pastTask(run.who, run.at, hosts, taskFor(script));
    if (schedule) for (const due of dueFrom(at, schedule)) {
        if (due > now()) break;
        pastTask(who, due + 2, hosts, taskFor(script, true));
    }
    return script;
}

function start(s: Script, who: Person, hosts: Host[], scheduled = false) {
    if (s.interpreter === "python3") throw new Refusal(400, "unsupported", "python3: not part of the demo");
    if (hosts.length === 0) throw new Refusal(409, "conflict", "there is no host to run the script on");
    return addTask(who, hosts, { ...taskFor(s, scheduled), project_id: s.project_id });
}

/** Those that became due since somebody looked have run by themselves. */
function current(project = ""): Script[] {
    const all = scriptsIn(project);
    for (const s of all) {
        if (!s.schedule || s.next_run_at_ms! > Date.now()) continue;
        s.next_run_at_ms = nextRun(s.schedule) * 1000;
        const hosts = inside(s.project_id, s.scope).filter((h) => runsOn(h, s.interpreter));
        if (hosts.length > 0 && s.interpreter !== "python3") start(s, s.saver, hosts, true);
        else Object.assign(s, { skipped: "no_hosts", skipped_at_ms: Date.now() });
    }
    return all;
}

function scriptOf({ at }: Call): Script {
    const script = current(at.project).find((s) => s.id === at.script);
    if (!script) throw notFound("script");
    return script;
}

function view({ saver: _saver, ...script }: Script): api.ScriptView {
    const last = tasksIn(script.project_id).find((t) => t.script_id === script.id);
    return { ...script, last_run: last && viewOf(last) };
}

/** What somebody saves of it, with whose right it runs from then on. */
function saved(script: Script, { schedule = {}, ...fields }: api.ScriptFields): api.ScriptView {
    const at = Date.now();
    const planned = schedule.every ? { schedule, next_run_at_ms: nextRun(schedule) * 1000 } : { schedule: undefined, next_run_at_ms: undefined };
    return view(Object.assign(script, fields, planned, { updated_at_ms: at, updated_by: world.visitor.id, updated_by_name: world.visitor.name, saver: world.visitor, skipped: undefined, skipped_at_ms: undefined }));
}

function check(revision: number | undefined, script: Script) {
    if (revision && revision !== script.revision) throw new Refusal(409, "conflict", "the script was changed meanwhile; load it again");
}

export const scriptRoutes: Routes = {
    [`GET ${P}/scripts`]: ({ at }): api.ScriptsPage => ({ scripts: current(at.project).map((s) => ({ ...view(s), text: undefined })) }),
    [`GET ${P}/scripts/:script`]: (c) => view(scriptOf(c)),
    [`POST ${P}/scripts`]: async ({ at, json }) => {
        const fields = await json<api.ScriptFields>();
        const all = scriptsIn(at.project);
        const script: Script = { id: `script-${Date.now()}`, project_id: at.project!, name: "", text: "", interpreter: "bash", scope: {}, timeout_sec: 300, revision: 1, created_at_ms: Date.now(), updated_at_ms: 0, updated_by: "", saver: world.visitor };
        all.push(script);
        return saved(script, fields);
    },
    [`PATCH ${P}/scripts/:script`]: async (c) => {
        const { revision, ...fields } = await c.json<api.ScriptChange>();
        const script = scriptOf(c);
        check(revision, script);
        script.revision++;
        return saved(script, fields);
    },
    [`DELETE ${P}/scripts/:script`]: (c): api.DeletedScript => {
        const all = scriptsIn(c.at.project);
        all.splice(all.indexOf(scriptOf(c)), 1);
        return { deleted: true };
    },
    [`POST ${P}/scripts/:script/run`]: async (c) => {
        const { revision, agent_ids: agents } = await c.json<api.ScriptRun>();
        const script = scriptOf(c);
        check(revision, script);
        const chosen = agents ? fleet.filter((h) => agents.includes(h.agentID)) : inside(script.project_id, script.scope);
        return viewOf(start(script, world.visitor, chosen.filter((h) => runsOn(h, script.interpreter))));
    },
    [`GET ${P}/ready_scripts`]: async (): Promise<api.ReadyScripts> => ({ scripts: (await import("./catalog/ready_scripts")).READY }),
    // Nobody approves a host while the demo is open.
    [`GET ${P}/hosts/:host/new_host_runs`]: (): api.NewHostRuns => ({ runs: [] }),
    [`GET ${P}/script_hosts`]: ({ at, query }): api.ScriptHosts => {
        const all = inside(at.project!, { tag: query.get("tag") ?? undefined, not_tag: query.get("not_tag") ?? undefined });
        const hosts = all.filter((h) => runsOn(h, query.get("interpreter") ?? undefined)).length;
        return { hosts, left_out: all.length - hosts, look_only: 0 };
    },
};
