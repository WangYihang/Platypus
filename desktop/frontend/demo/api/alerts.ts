import type * as api from "@/lib/api/schema.gen";

import { HOUR, now } from "../world/time";
import { perProject } from "../world/world";
import { USER } from "./about";
import { mutedUntil } from "./alert_mutes";
import { type Raised, raised } from "./alert_rules";
import { lets, page } from "./pages";
import { type Call, P, type Routes, notFound } from "./server";
import { sessions } from "./sessions";

/** The new disk is ordered, so the visitor took that alert. */
export const takenAt = (diskFailed: number) => diskFailed + 5 * HOUR + 733;

function open({ host, rule, since, id, severity = rule.severity, count = 1, title, detail, texts }: Raised): api.AlertView {
    const at = since * 1000;
    rule.last_alert_at_ms = Math.max(rule.last_alert_at_ms ?? 0, at);
    const failed = host.facts.hardware?.diskFailed;
    const taken = id === "raid" && failed ? takenAt(failed) : undefined;
    const sent = rule.channels.map((c): api.AlertDeliveryView => ({ id: `sent-${host.facts.name}-${since}`, channel_id: c.id, channel_name: c.name, event: "opened", state: "sent", attempts: 1, finished_at_ms: at + 1840 }));
    return {
        id: `alert-${rule.id}-${host.facts.name}-${id.replace(/\W+/g, "-")}`, title, detail, texts, severity, count, kind: rule.kind, rule_id: rule.id, rule_name: rule.name, default_name: rule.default_name, project_id: host.project.id, host_id: host.id, hostname: host.facts.name,
        state: taken ? "acknowledged" : "open", opened_at_ms: at, last_seen_at_ms: at, deliveries: sent, deliveries_total: sent.length, ...(taken && { acknowledged_at_ms: taken * 1000, acknowledged_by: USER.id, acknowledged_by_name: USER.username }),
    };
}

/** Each time an agent was away for longer than the rule allows, and came back. */
function absences(project: string): Map<string, api.AlertView> {
    const alerts = new Map<string, api.AlertView>();
    for (const s of sessions.filter((one) => one.project_id === project)) {
        const next = sessions.filter((n) => n.host_id === s.host_id && n.connected_at > s.connected_at).at(-1);
        const [gone, back] = [Date.parse(s.disconnected_at ?? ""), Date.parse(next?.connected_at ?? "")];
        if (!(back - gone > 15 * 60_000)) continue;
        const time = new Date(gone).toISOString().slice(0, 16).replace("T", " ") + " UTC";
        const at = gone + 15 * 60_000;
        alerts.set(`offline ${s.id}`, {
            id: `alert-offline-${s.id}`, project_id: s.project_id, kind: "host_offline", rule_id: "rule-host_offline", rule_name: "Host offline", default_name: true, host_id: s.host_id, hostname: s.host_name!, state: "resolved", severity: "medium", count: 1,
            title: "Host is offline", detail: `Last seen ${time}.`, opened_at_ms: at, last_seen_at_ms: at, resolved_at_ms: back, resolved_reason: "The host is back online.",
            texts: { title: [{ code: "offline" }], detail: [{ code: "last_seen", values: { time } }], resolved_reason: [{ code: "back_online" }] },
        });
    }
    return alerts;
}
/** Alerts stay in the list after they are over: opened once, acknowledged and resolved here. */
const alertsIn = perProject(({ id }) => absences(id));

export function current(project?: string): api.AlertView[] {
    const alerts = alertsIn(project);
    const all = new Map(raised(project).map((r) => [`${r.rule.id} ${r.host.id} ${r.id}`, r]));
    for (const [key, r] of all) {
        const known = alerts.get(key);
        const alert = !known || known.state === "resolved" ? open(r) : Object.assign(known, { title: r.title, texts: r.texts });
        alerts.set(key, Object.assign(alert, { muted_until_ms: mutedUntil(r.host, r.rule) }));
    }
    for (const [key, alert] of alerts) {
        if (alert.state !== "resolved" && !all.has(key)) Object.assign(alert, { state: "resolved", resolved_at_ms: now() * 1000, muted_until_ms: undefined });
    }
    return [...alerts.values()].sort((a, b) => b.opened_at_ms - a.opened_at_ms);
}

function list({ at, query }: Call): api.AlertsPage {
    const { items, next_cursor } = page(current(at.project).filter((a) => lets(query, "state", a.state) && lets(query, "severity", a.severity) && lets(query, "kind", a.kind) && lets(query, "host_id", a.host_id) && lets(query, "rule_id", a.rule_id)), query);
    return { alerts: items, next_cursor };
}

function summary(project?: string): api.AlertsSummary {
    const active = current(project).filter((a) => a.state === "open");
    return { open: active.length, failing_channels: 0, by_severity: Object.fromEntries([...Map.groupBy(active, (a) => a.severity)].map(([s, all]) => [s, all.length])) };
}

function acknowledge(project: string | undefined, ids: string[]): { acknowledged: number } {
    const found = current(project).filter((a) => ids.includes(a.id) && a.state === "open");
    for (const a of found) Object.assign(a, { state: "acknowledged", acknowledged_at_ms: now() * 1000, acknowledged_by: USER.id, acknowledged_by_name: USER.username });
    return { acknowledged: found.length };
}

/** Only one's own name can be on an alert here, so there is nobody to take it over from. */
function hold(project: string | undefined, ids: string[], take: boolean): number {
    const found = current(project).filter((a) => ids.includes(a.id) && a.state === "open" && Boolean(a.taken_by) !== take);
    for (const a of found) Object.assign(a, take ? { taken_at_ms: now() * 1000, taken_by: USER.id, taken_by_name: USER.username } : { taken_at_ms: undefined, taken_by: undefined, taken_by_name: undefined });
    return found.length;
}

function one({ at }: Call): api.AlertView {
    const alert = current(at.project).find((a) => a.id === at.alert);
    if (!alert) throw notFound("alert");
    return alert;
}

function setComments(alert: api.AlertView, comments: api.AlertCommentView[]) {
    Object.assign(alert, { comments, comments_total: comments.length });
}

export const alertRoutes: Routes = {
    [`GET ${P}/alerts`]: list,
    [`GET ${P}/alerts/summary`]: ({ at }) => summary(at.project),
    [`POST ${P}/alerts/acknowledge`]: async (c) => acknowledge(c.at.project, (await c.json<{ ids: string[] }>()).ids),
    [`POST ${P}/alerts/take`]: async (c): Promise<api.TakenAlerts> => ({ taken: hold(c.at.project, (await c.json<{ ids: string[] }>()).ids, true), others: [] }),
    [`POST ${P}/alerts/release`]: async (c): Promise<api.ReleasedAlerts> => ({ released: hold(c.at.project, (await c.json<{ ids: string[] }>()).ids, false) }),
    [`GET ${P}/alerts/:alert`]: one,
    [`POST ${P}/alerts/:alert/comments`]: async (c) => {
        const alert = one(c), before = alert.comments ?? [];
        const comment: api.AlertCommentView = { id: crypto.randomUUID(), body: (await c.json<api.CommentAlertRequest>()).body, created_at_ms: now() * 1000, user_id: USER.id, user_name: USER.username };
        setComments(alert, [...before, comment]);
        return comment;
    },
    [`DELETE ${P}/alerts/:alert/comments/:comment`]: (c) => {
        const alert = one(c);
        setComments(alert, (alert.comments ?? []).filter((x) => x.id !== c.at.comment));
        return undefined;
    },
};
