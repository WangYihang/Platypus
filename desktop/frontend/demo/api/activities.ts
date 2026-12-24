import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import { ADA, BEN, CHLOE, type Person } from "../world/people";
import { hash } from "../world/random";
import { workday } from "../world/clock";
import { DISK_FAILED } from "../world/story";
import { HOUR, OPENED, iso, now } from "../world/time";
import { PROJECT, fleet, hostByID } from "../world/world";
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
    const activity: Activity = { id: ++lastID, project_id: PROJECT, at: time, first_at: time, last_at: time, count: 1, outcome: "success", ...actor, ...what };
    activities.push(activity);
    return activity;
}

const on = (host: Host): Partial<Activity> => ({ target_type: "agent", target_id: host.agentID, target_label: host.facts.name });

/** What the visitor does through the API, by the request that does it. */
const ACTIONS: Record<string, (c: Call, body: Record<string, unknown>) => What> = {
    [`GET ${AGENT}/fs/read`]: (c) => file("file.read", c),
    [`DELETE ${AGENT}/fs/remove`]: (c) => file("file.delete", c),
    [`POST ${AGENT}/fs/rename`]: (c) => ({ ...file("file.rename", c, "from"), meta: { from: c.query.get("from"), to: c.query.get("to") } }),
    [`POST ${AGENT}/fs/mkdir`]: (c) => file("file.mkdir", c),
    [`PATCH ${AGENT}/fs/mode`]: (c) => ({ ...file("file.chmod", c), meta: { mode: c.query.get("mode") } }),
    [`PUT ${AGENT}/fs/upload`]: (c) => file("file.write", c),
    [`PUT ${HOST}/note`]: (c) => ({ category: "agent", action: "host.note.set", ...on(hostByID(c.at.host)!) }),
    [`POST ${HOST}/tags`]: (c, { key }) => ({ category: "agent", action: "host.tag.set", ...on(hostByID(c.at.host)!), meta: { key } }),
    [`DELETE ${HOST}/tags/:key`]: (c) => ({ category: "agent", action: "host.tag.delete", ...on(hostByID(c.at.host)!), meta: { key: c.at.key } }),
    [`POST ${P}/alerts/acknowledge`]: (_, { ids }) => ({ category: "project", action: "alert.acknowledge", meta: { ids } }),
    [`PATCH ${P}/alert_rules/:rule`]: (c, meta) => ({ category: "project", action: "alert_rule.update", target_type: "alert_rule", target_id: c.at.rule, meta }),
    [`POST ${P}/alert_rules`]: (_, meta) => ({ category: "project", action: "alert_rule.create", target_type: "alert_rule", meta }),
    [`DELETE ${P}/alert_rules/:rule`]: (c) => ({ category: "project", action: "alert_rule.delete", target_type: "alert_rule", target_id: c.at.rule }),
    [`DELETE ${P}/recordings/:recording`]: (c) => ({ category: "session", action: "recording.delete", target_type: "recording", target_id: c.at.recording }),
    [`PATCH ${P}/recordings/:recording`]: (c) => ({ category: "session", action: "recording.update", target_type: "recording", target_id: c.at.recording }),
    [`POST ${HOST}/security-scan`]: (c) => ({ category: "agent", action: "security.scan", ...on(hostByID(c.at.host)!) }),
    [`POST ${HOST}/file-integrity/accept`]: (c) => ({ category: "agent", action: "file_integrity.accept", ...on(hostByID(c.at.host)!) }),
    [`POST ${P}/agents/bulk/exec`]: (_, { command, agent_ids: ids }) => ({ category: "command", action: "command.exec.bulk", meta: { command, hosts: (ids as string[]).length } }),
    [`POST ${HOST}/reports`]: (c) => ({ category: "agent", action: "host.report.create", ...on(hostByID(c.at.host)!) }),
    [`PUT ${P}/tunnel_policy`]: (_, meta) => ({ category: "project", action: "tunnel.policy.set", meta }),
    "POST /api/v1/account/pat": (_, { name }) => ({ category: "admin", action: "pat.issue", target_label: String(name) }),
    "DELETE /api/v1/account/pat/:token": (c) => ({ category: "admin", action: "pat.revoke", target_id: c.at.token }),
    [`PUT ${P}/problems/expected`]: (_, meta) => ({ category: "project", action: "problems.expect", meta }),
    [`POST ${P}/inspections/:inspection/run`]: (c) => ({ category: "project", action: "inspection.run", target_type: "inspection", target_id: c.at.inspection }),
};

function file(action: string, c: Call, name = "path"): What {
    return { category: "file", action, ...on(hostByID(c.at.host)!), meta: { path: c.query.get(name) } };
}

/** The same routes, of which those with an entry above leave one behind when they work. */
export function noted(routes: Routes): Routes {
    const wrapped = Object.entries(ACTIONS).filter(([route]) => routes[route]).map(([route, what]): [string, Routes[string]] => [
        route,
        async (c): Promise<Answer> => {
            const answer = await routes[route]!(c);
            const body = typeof c.body === "string" ? (JSON.parse(c.body) as Record<string, unknown>) : {};
            note(ADA, now(), what(c, body));
            return answer;
        },
    ]);
    return { ...routes, ...Object.fromEntries(wrapped) };
}

/** A terminal that somebody opens; the answer is for when it closes. */
export function shellOpened(host: Host, who: Person, at: number) {
    const shell = { category: "session", ...on(host), session_id: `shell-${host.facts.name}-${at}`, meta: { shell: "/bin/bash" } };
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

note(ADA, DISK_FAILED + 5 * HOUR + 733, { category: "project", action: "alert.acknowledge", meta: { ids: ["db-02 raid"] } });
// People sign in on working days, and look into a file now and then.
for (let day = 30; day >= 1; day--) {
    for (const [i, who] of [ADA, BEN, CHLOE].entries()) {
        const at = Math.floor(workday(day, "08:12:00") + hash(day, i, 81) * 2.4 * HOUR);
        if (hash(day, i, 80) < 0.35 || at > OPENED) continue;
        note(who, at, { category: "auth", action: "user.login", target_type: "user", target_id: who.id, target_label: who.name });
        if (who !== CHLOE && hash(day, i, 82) > 0.6) {
            const host = fleet[Math.floor(hash(day, i, 83) * fleet.length)]!;
            note(who, at + 400 + Math.floor(hash(day, i, 84) * 5 * HOUR), { category: "file", action: "file.read", ...on(host), meta: { path: hash(day, i, 85) > 0.5 ? "/etc/fstab" : "/etc/crontab" } });
        }
    }
}

const SOURCES: Record<string, string> = { user: "human", agent: "agent", system: "system" };

export const activitiesOn = (host: Host) => activities.filter((a) => a.target_id === host.agentID && a.actor_type === "user");

function found(query: URLSearchParams): Activity[] {
    const [from, to] = ["from", "to"].map((name) => query.get(name) ?? "");
    const actor = (query.get("actor") ?? "").toLowerCase();
    return activities
        .filter((a) => a.at >= from! && (!to || a.at < to) && lets(query, "category", a.category) && lets(query, "action", a.action) && lets(query, "outcome", a.outcome) && lets(query, "source", SOURCES[a.actor_type]) && lets(query, "actor_type", a.actor_type))
        .filter((a) => `${a.actor_name} ${a.actor_user}`.toLowerCase().includes(actor) && lets(query, "session_id", a.session_id) && lets(query, "target_type", a.target_type) && lets(query, "target_id", a.target_id) && has(query, a.action, a.target_label, a.actor_name, a.error, JSON.stringify(a.meta)))
        .sort((a, b) => (a.at < b.at ? 1 : a.at > b.at ? -1 : b.id - a.id));
}

const list = (query: URLSearchParams): api.ListActivitiesResponse => page(found(query), query);

function exported(query: URLSearchParams): Response {
    const all = found(query);
    if (query.get("format") !== "csv") return new Response(all.map((a) => `${JSON.stringify(a)}\n`).join(""), { headers: { "Content-Type": "application/x-ndjson" } });
    const columns = ["id", "at", "actor_name", "category", "action", "target_label", "outcome"] as const;
    return new Response([columns.join(","), ...all.map((a) => columns.map((k) => String(a[k] ?? "")).join(","))].join("\n"), { headers: { "Content-Type": "text/csv" } });
}

export const activityRoutes: Routes = {
    [`GET ${P}/activities`]: ({ query }) => list(query),
    "GET /api/v1/activities": ({ query }) => list(query),
    [`GET ${P}/activities/export`]: ({ query }) => exported(query),
};
