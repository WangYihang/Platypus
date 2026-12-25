// Messages about alerts that are held back for a while. The alerts are in the list all the same.

import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import type { Person } from "../world/people";
import { DAY } from "../world/time";
import { hostByID, perProject } from "../world/world";
import { USER } from "./about";
import { rulesIn } from "./alert_rules";
import { hasTag } from "./host_tags";
import { page } from "./pages";
import { type Call, P, Refusal, type Routes, notFound } from "./server";

type Mute = Omit<api.AlertMuteView, "hostname" | "rule_name" | "rule_kind" | "default_name">;

const LONGEST = 30 * DAY * 1000;

const by = ({ id, name }: Person) => ({ created_by: id, created_by_name: name });

const mutesIn = perProject(({ mutes = [] }) =>
    mutes.map(({ who, tag, reason, made, from, to, ended }, i): Mute => ({
        id: `mute-${i + 1}`, tag, reason, ...by(who), created_at_ms: made * 1000, starts_at_ms: from * 1000, ends_at_ms: (ended?.at ?? to) * 1000,
        ...(ended && { ended_by: ended.who.id, ended_by_name: ended.who.name }),
    })),
);

const runs = (m: Mute, now = Date.now()) => m.starts_at_ms <= now && m.ends_at_ms > now;
const isFor = (m: Mute, host?: Host) => (m.host_id ? m.host_id === host?.id : !m.tag || (!!host && hasTag(host, m.tag)));

/** Until when nobody is told about an alert. That somebody may have guessed a password is told unless its own rule is muted. */
export function mutedUntil(host: Host, rule: api.AlertRuleView): number | undefined {
    const all = mutesIn(host.project.id).filter((m) => runs(m) && isFor(m, host) && (m.rule_id ? m.rule_id === rule.id : rule.kind !== "login_after_failures"));
    return all.length > 0 ? Math.max(...all.map((m) => m.ends_at_ms)) : undefined;
}

function view(m: Mute, project?: string): api.AlertMuteView {
    const rule = rulesIn(project).find((r) => r.id === m.rule_id);
    return { ...m, hostname: hostByID(m.host_id)?.facts.name, ...(rule && { rule_name: rule.name, rule_kind: rule.kind, default_name: rule.default_name }) };
}

/** The running ones, the planned, then those that are over, each with the last to end first. */
function list({ at, query }: Call): api.AlertMutesPage {
    const now = Date.now();
    const rank = (m: Mute) => (m.ends_at_ms <= now ? 0 : m.starts_at_ms > now ? 1 : 2);
    const host = hostByID(query.get("host_id") ?? "");
    const wanted = mutesIn(at.project).filter((m) => (query.get("current") !== "true" || rank(m) > 0) && (!host || isFor(m, host)));
    const { items, next_cursor } = page(wanted.sort((a, b) => rank(b) - rank(a) || b.ends_at_ms - a.ends_at_ms), query);
    return { mutes: items.map((m) => view(m, at.project)), next_cursor };
}

function checkEnd(from: number, to: number) {
    if (to <= Math.max(from, Date.now())) throw new Refusal(400, "invalid_argument", "ends_at_ms must be in the future and after the start");
    if (to - from > LONGEST) throw new Refusal(400, "invalid_argument", "a mute may last 30 days at most");
}

async function create({ at, json }: Call): Promise<api.AlertMuteView> {
    const { starts_at_ms: from = 0, ...asked } = await json<api.CreateAlertMuteRequest>();
    const now = Date.now();
    const all = mutesIn(at.project);
    const mute: Mute = { ...asked, id: `mute-${now}`, created_by: USER.id, created_by_name: USER.username, created_at_ms: now, starts_at_ms: Math.max(from, now) };
    checkEnd(mute.starts_at_ms, mute.ends_at_ms);
    all.push(mute);
    return view(mute, at.project);
}

function current({ at }: Call): Mute {
    const mute = mutesIn(at.project).find((m) => m.id === at.mute);
    if (!mute) throw notFound("mute");
    if (mute.ends_at_ms <= Date.now()) throw new Refusal(409, "conflict", "the mute is over: make another");
    return mute;
}

export const alertMuteRoutes: Routes = {
    [`GET ${P}/alert_mutes`]: list,
    [`POST ${P}/alert_mutes`]: create,
    [`PATCH ${P}/alert_mutes/:mute`]: async (c) => {
        const mute = current(c);
        const { ends_at_ms: to } = await c.json<api.MoveAlertMuteEndRequest>();
        checkEnd(mute.starts_at_ms, to);
        return view(Object.assign(mute, { ends_at_ms: to }), c.at.project);
    },
    // One that has not begun is taken back.
    [`DELETE ${P}/alert_mutes/:mute`]: (c) => {
        const mute = current(c);
        const all = mutesIn(c.at.project);
        if (runs(mute)) Object.assign(mute, { ends_at_ms: Date.now(), ended_by: USER.id, ended_by_name: USER.username });
        else all.splice(all.indexOf(mute), 1);
        return {};
    },
};
