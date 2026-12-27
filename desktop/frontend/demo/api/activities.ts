import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import { dropIns } from "../world/live";
import type { Person } from "../world/people";
import { hash } from "../world/random";
import { world } from "../world/current";
import { HOUR, OPENED, iso, now } from "../world/time";
import { fleet, hostByID, hostsIn } from "../world/world";
import { takenAt } from "./alerts";
import { has, lets, page } from "./pages";
import { type Answer, type Call, HOST, P, AGENT, type Routes } from "./server";
import { sessions } from "./sessions";

type Activity = api.ActivityView;
type What = Pick<Activity, "action" | "category"> & Partial<Activity>;

let lastID = 48_211;
const activities: Activity[] = [];

function note(who: Person | undefined, at: number, what: What): Activity {
    const time = iso(at);
    const actor = who ? { actor_type: "user", actor_user: who.id, actor_name: who.name, actor_ip: who.ip } : { actor_type: "system", actor_name: "platypus" };
    const activity: Activity = { id: ++lastID, project_id: world.projects[0]!.id, at: time, first_at: time, last_at: time, count: 1, outcome: "success", ...actor, ...what };
    activities.push(activity);
    return activity;
}

const on = (host: Host): Partial<Activity> => ({ project_id: host.project.id, target_type: "agent", target_id: host.agentID, target_label: host.facts.name });

/** What the visitor does through the API, by the request that does it. */
const ACTIONS: Record<string, (c: Call, body: Record<string, unknown>) => What> = {
    [`GET ${AGENT}/fs/read`]: (c) => file("file.read", c),
    [`DELETE ${AGENT}/fs/remove`]: (c) => file("file.delete", c),
    [`POST ${AGENT}/fs/delete`]: (c, { paths }) => ({ ...file("file.delete_many", c), meta: { paths: (paths as string[]).length } }),
    [`POST ${AGENT}/fs/trash`]: (c, { paths }) => ({ ...file("file.trash", c), meta: { paths: (paths as string[]).length } }),
    [`POST ${AGENT}/fs/rename`]: (c) => ({ ...file("file.rename", c, "from"), meta: { from: c.query.get("from"), to: c.query.get("to") } }),
    [`POST ${AGENT}/fs/mkdir`]: (c) => file("file.mkdir", c),
    [`PATCH ${AGENT}/fs/mode`]: (c) => ({ ...file("file.chmod", c), meta: { mode: c.query.get("mode") } }),
    [`PUT ${AGENT}/fs/upload`]: (c) => ({ ...file("upload.file", c), target_label: c.query.get("path") ?? "" }),
    [`PUT ${HOST}/note`]: (c) => ({ category: "agent", action: "host.note.set", ...on(hostByID(c.at.host)!) }),
    [`POST ${HOST}/tags`]: (c, { key }) => ({ category: "agent", action: "host.tag.set", ...on(hostByID(c.at.host)!), meta: { key } }),
    [`DELETE ${HOST}/tags/:key`]: (c) => ({ category: "agent", action: "host.tag.delete", ...on(hostByID(c.at.host)!), meta: { key: c.at.key } }),
    [`POST ${P}/alerts/acknowledge`]: (_, { ids }) => ({ category: "project", action: "alert.acknowledge", meta: { ids } }),
    [`PATCH ${P}/alert_rules/:rule`]: (c, meta) => ({ category: "project", action: "alert_rule.update", target_type: "alert_rule", target_id: c.at.rule, meta }),
    [`POST ${P}/alert_rules`]: (_, meta) => ({ category: "project", action: "alert_rule.create", target_type: "alert_rule", meta }),
    [`DELETE ${P}/alert_rules/:rule`]: (c) => ({ category: "project", action: "alert_rule.delete", target_type: "alert_rule", target_id: c.at.rule }),
    ...Object.fromEntries(["start", "stop", "restart"].map((action) => [`POST ${HOST}/containers/:container/${action}`, (c: Call): What => container(action, c)])),
    [`GET ${HOST}/containers/:container/logs`]: (c) => container("logs", c),
    [`POST ${P}/scripts`]: (_, { name }) => ({ category: "command", action: "script.create", target_type: "script", target_label: String(name) }),
    [`PATCH ${P}/scripts/:script`]: (c, { name }) => ({ category: "command", action: "script.update", target_type: "script", target_id: c.at.script, target_label: String(name) }),
    [`DELETE ${P}/scripts/:script`]: (c) => ({ category: "command", action: "script.delete", target_type: "script", target_id: c.at.script }),
    [`POST ${P}/scripts/:script/run`]: (c) => ({ category: "command", action: "script.run", target_type: "script", target_id: c.at.script }),
    [`POST ${P}/alert_mutes`]: (_, meta) => ({ category: "admin", action: "alert_mute.create", meta }),
    [`PATCH ${P}/alert_mutes/:mute`]: (c, meta) => ({ category: "admin", action: "alert_mute.move_end", meta: { mute_id: c.at.mute, ...meta } }),
    [`DELETE ${P}/alert_mutes/:mute`]: (c) => ({ category: "admin", action: "alert_mute.end", meta: { mute_id: c.at.mute } }),
    [`DELETE ${P}/recordings/:recording`]: (c) => ({ category: "session", action: "recording.delete", target_type: "recording", target_id: c.at.recording }),
    [`PATCH ${P}/recordings/:recording`]: (c) => ({ category: "session", action: "recording.update", target_type: "recording", target_id: c.at.recording }),
    [`POST ${HOST}/security-scan`]: (c) => ({ category: "agent", action: "security.scan", ...on(hostByID(c.at.host)!) }),
    [`POST ${HOST}/file-integrity/accept`]: (c) => ({ category: "agent", action: "inventory.file_integrity.accept", ...on(hostByID(c.at.host)!) }),
    [`POST ${P}/package_updates/check`]: (_, { security_only, agent_ids: ids }) => ({ category: "command", action: "package_updates.check", meta: { security_only, agents: (ids as string[]).length } }),
    [`POST ${P}/package_updates/install`]: (_, { check_id }) => ({ category: "command", action: "package_updates.install", meta: { check_id } }),
    [`POST ${P}/agents/bulk/exec`]: (_, { command, agent_ids: ids }) => ({ category: "command", action: "command.exec.bulk", meta: { command, hosts: (ids as string[]).length } }),
    [`POST ${HOST}/reports`]: (c) => ({ category: "agent", action: "host.report.create", ...on(hostByID(c.at.host)!) }),
    [`PUT ${P}/tunnel_policy`]: (_, meta) => ({ category: "project", action: "tunnel.policy.set", meta }),
    [`PUT ${P}/ssh_policy`]: (_, meta) => ({ category: "project", action: "ssh.policy.set", meta }),
    "POST /api/v1/account/pat": (_, { name }) => ({ category: "admin", action: "pat.issue", target_label: String(name) }),
    "DELETE /api/v1/account/pat/:token": (c) => ({ category: "admin", action: "pat.revoke", target_id: c.at.token }),
    [`PUT ${P}/problems/expected`]: (_, meta) => ({ category: "project", action: "problems.expect", meta }),
    [`POST ${P}/inspections/:inspection/run`]: (c) => ({ category: "project", action: "inspection.run", target_type: "inspection", target_id: c.at.inspection }),
};

function file(action: string, c: Call, name = "path"): What {
    return { category: "file", action, ...on(hostByID(c.at.host)!), meta: { path: c.query.get(name) } };
}

function container(action: string, c: Call): What {
    const host = hostByID(c.at.host)!;
    const name = host.containers.find((x) => host.containerID(x) === c.at.container)?.name;
    return { category: action === "logs" ? "file" : "command", action: `container.${action}`, ...on(host), meta: { container: name } };
}

/** The same routes, of which those with an entry above leave one behind when they work. */
export function noted(routes: Routes): Routes {
    const wrapped = Object.entries(ACTIONS).filter(([route]) => routes[route]).map(([route, what]): [string, Routes[string]] => [
        route,
        async (c): Promise<Answer> => {
            const answer = await routes[route]!(c);
            const body = typeof c.body === "string" ? (JSON.parse(c.body) as Record<string, unknown>) : {};
            note(world.visitor, now(), { ...(c.at.project && { project_id: c.at.project }), ...what(c, body) });
            return answer;
        },
    ]);
    return { ...routes, ...Object.fromEntries(wrapped) };
}

/** A terminal that somebody opens; the answer is for when it closes. */
export function shellOpened(host: Host, who: Person, at: number) {
    const shell = { category: "session", ...on(host), session_id: `shell-${host.facts.name}-${at}`, meta: { shell: host.kind.shell } };
    note(who, at, { ...shell, action: "shell.open" });
    return (end: number, error?: string) => note(who, end, { ...shell, action: "shell.close", duration_ms: (end - at) * 1000, ...(error && { outcome: "error", error }) });
}

for (const host of fleet) for (const v of host.visits) if (v.via === "platypus") shellOpened(host, v.who, v.at)(v.end, v.broken);

for (const s of sessions) {
    const host = hostByID(s.host_id)!;
    const session = { category: "session", ...on(host), actor_type: "agent", actor_name: host.facts.name, session_id: s.id };
    note(undefined, Date.parse(s.connected_at) / 1000, { ...session, action: "session.start" });
    if (s.disconnected_at) note(undefined, Date.parse(s.disconnected_at) / 1000, { ...session, action: "session.end", duration_ms: Date.parse(s.disconnected_at) - Date.parse(s.connected_at) });
}

for (const h of fleet) {
    const failed = h.facts.hardware?.diskFailed;
    if (failed) note(world.visitor, takenAt(failed), { project_id: h.project.id, category: "project", action: "alert.acknowledge", meta: { ids: [`${h.facts.name} raid`] } });
}
/** A file that somebody reads now and then. */
const LOOKED_AT: Record<Host["os"], [string, string]> = { linux: ["/etc/fstab", "/etc/crontab"], darwin: ["/etc/hosts", "/etc/pf.conf"], windows: ["C:\\Windows\\win.ini", "C:\\Windows\\System32\\drivers\\etc\\hosts"] };
const lookedAt = (h: Host, n: number) => LOOKED_AT[h.os][n > 0.5 ? 0 : 1];

// People sign in on working days, and look into a file now and then.
for (const project of world.projects) {
    const hosts = hostsIn(project.id);
    for (let day = 30; day >= 1; day--) {
        for (const [i, who] of project.people.entries()) {
            const pick = (n: number) => hash(day, i, n);
            const at = Math.floor(world.clock.workday(day, "08:12:00") + pick(81) * 2.4 * HOUR);
            if (pick(80) < 0.35 || at > OPENED) continue;
            // Nobody signs in again for each page.
            if (pick(8) < 0.2) note(who, at, { project_id: project.id, category: "auth", action: "user.login", target_type: "user", target_id: who.id, target_label: who.name });
            if (who.role === "viewer" || pick(82) <= 0.6) continue;
            const host = hosts[Math.floor(pick(83) * hosts.length)]!;
            note(who, at + 400 + Math.floor(pick(84) * 5 * HOUR), { category: "file", action: "file.read", ...on(host), meta: { path: lookedAt(host, pick(85)) } });
        }
    }
}

/** Somebody copies files to a host with their own rsync. */
function copied(host: Host, who: Person, at: number, dir: string) {
    const ssh = (action: string, more: Record<string, unknown> = {}): What => ({ category: "session", ...on(host), action, session_id: `ssh-${host.facts.name}-${at}`, meta: { host_user: "root", ...more } });
    note(who, at, ssh("ssh.open"));
    note(who, at + 1, { ...ssh("ssh.command", { command: `rsync --server -logDtpre.iLsfxCIvu . ${dir}/` }), category: "command" });
    note(who, at + 9, ssh("ssh.files"));
    note(who, at + 41, { ...ssh("ssh.close", { reason: "closed" }), duration_ms: 41_260 });
}

for (const project of world.projects) {
    const who = project.people.find((p) => p.role !== "viewer");
    const host = hostsIn(project.id).find((h) => h.os === "linux");
    if (who && host) copied(host, who, world.clock.workday(1, "10:42:07"), "/etc/cron.d");
}

const SOURCES: Record<string, string> = { user: "human", agent: "agent", system: "system" };

export const activitiesOn = (host: Host) => activities.filter((a) => a.target_id === host.agentID && a.actor_type === "user");

let told = OPENED - 3 * HOUR;
/** Those who look at the pages of Platypus while the visitor does. */
function colleagues() {
    for (const project of world.projects) {
        for (const { who, at, host, visit, pick } of dropIns(project, told, now())) {
            if (visit) continue;
            // Nobody signs in again for each page.
            if (pick(8) < 0.2) note(who, at, { project_id: project.id, category: "auth", action: "user.login", target_type: "user", target_id: who.id, target_label: who.name });
            const h = fleet.find((f) => f.facts.name === host)!;
            if (who.role !== "viewer") note(who, at, { category: "file", action: "file.read", ...on(h), meta: { path: lookedAt(h, pick(10)) } });
        }
    }
    told = now();
}

function found({ at, query }: Call): Activity[] {
    colleagues();
    const [from, to] = ["from", "to"].map((name) => query.get(name) ?? "");
    const actor = (query.get("actor") ?? "").toLowerCase();
    return activities
        .filter((a) => (!at.project || a.project_id === at.project) && a.at >= from! && (!to || a.at < to) && lets(query, "category", a.category) && lets(query, "action", a.action) && lets(query, "outcome", a.outcome) && lets(query, "source", SOURCES[a.actor_type]) && lets(query, "actor_type", a.actor_type))
        .filter((a) => `${a.actor_name} ${a.actor_user}`.toLowerCase().includes(actor) && lets(query, "session_id", a.session_id) && lets(query, "target_type", a.target_type) && lets(query, "target_id", a.target_id) && has(query, a.action, a.target_label, a.actor_name, a.error, JSON.stringify(a.meta)))
        .sort((a, b) => (a.at < b.at ? 1 : a.at > b.at ? -1 : b.id - a.id));
}

const list = (c: Call): api.ListActivitiesResponse => page(found(c), c.query);

function exported(c: Call): Response {
    const { query } = c;
    const all = found(c);
    if (query.get("format") !== "csv") return new Response(all.map((a) => `${JSON.stringify(a)}\n`).join(""), { headers: { "Content-Type": "application/x-ndjson" } });
    const columns = ["id", "at", "actor_name", "category", "action", "target_label", "outcome"] as const;
    return new Response([columns.join(","), ...all.map((a) => columns.map((k) => String(a[k] ?? "")).join(","))].join("\n"), { headers: { "Content-Type": "text/csv" } });
}

export const activityRoutes: Routes = {
    [`GET ${P}/activities`]: list,
    "GET /api/v1/activities": list,
    [`GET ${P}/activities/export`]: exported,
};
