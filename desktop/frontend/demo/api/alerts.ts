import type * as api from "@/lib/api/schema.gen";

import { ADA } from "../world/people";
import { DISK_FAILED } from "../world/story";
import { HOUR, now } from "../world/time";
import { PROJECT, fleet } from "../world/world";
import { USER } from "./about";
import { type Raised, raised } from "./alert_rules";
import { collectedAt } from "./audits";
import { failedServices } from "./collected";
import { bySeverity, countSeverities, textsOf } from "./findings";
import { has, lets, page } from "./pages";
import { P, type Routes, notFound } from "./server";
import { sessions } from "./sessions";

// Alerts stay in the list after they are over: opened once, acknowledged and resolved here.
const alerts = new Map<string, api.AlertView>();

/** The disk is ordered, so ada took this one. */
const TAKEN: Record<string, number> = { "db-02 raid": DISK_FAILED + 5 * HOUR + 733 };

function open({ host, rule, since, id, severity = rule.severity, count = 1, title, detail, texts }: Raised): api.AlertView {
    const at = since * 1000;
    rule.last_alert_at_ms = Math.max(rule.last_alert_at_ms ?? 0, at);
    const taken = TAKEN[`${host.facts.name} ${id}`];
    const sent = rule.channels.map((c): api.AlertDeliveryView => ({ id: `sent-${host.facts.name}-${since}`, channel_id: c.id, channel_name: c.name, event: "opened", state: "sent", attempts: 1, finished_at_ms: at + 1840 }));
    return {
        id: `alert-${rule.id}-${host.facts.name}-${id.replace(/\W+/g, "-")}`, title, detail, texts, severity, count, kind: rule.kind, rule_id: rule.id, rule_name: rule.name, default_name: rule.default_name, project_id: PROJECT, host_id: host.id, hostname: host.facts.name,
        state: taken ? "acknowledged" : "open", opened_at_ms: at, last_seen_at_ms: at, deliveries: sent, deliveries_total: sent.length, ...(taken && { acknowledged_at_ms: taken * 1000, acknowledged_by: ADA.id, acknowledged_by_name: ADA.name }),
    };
}

/** Each time an agent was away for longer than the rule allows, and came back. */
for (const s of sessions) {
    const next = sessions.filter((n) => n.host_id === s.host_id && n.connected_at > s.connected_at).at(-1);
    const [gone, back] = [Date.parse(s.disconnected_at ?? ""), Date.parse(next?.connected_at ?? "")];
    if (!(back - gone > 15 * 60_000)) continue;
    const time = new Date(gone).toISOString().slice(0, 16).replace("T", " ") + " UTC";
    const at = gone + 15 * 60_000;
    alerts.set(`offline ${s.id}`, {
        id: `alert-offline-${s.id}`, project_id: PROJECT, kind: "host_offline", rule_id: "rule-host_offline", rule_name: "Host offline", default_name: true, host_id: s.host_id, hostname: s.host_name!, state: "resolved", severity: "medium", count: 1,
        title: "Host is offline", detail: `Last seen ${time}.`, opened_at_ms: at, last_seen_at_ms: at, resolved_at_ms: back, resolved_reason: "The host is back online.",
        texts: { title: [{ code: "offline" }], detail: [{ code: "last_seen", values: { time } }], resolved_reason: [{ code: "back_online" }] },
    });
}

export function current(): api.AlertView[] {
    const all = new Map(raised().map((r) => [`${r.rule.id} ${r.host.id} ${r.id}`, r]));
    for (const [key, r] of all) {
        const known = alerts.get(key);
        if (!known || known.state === "resolved") alerts.set(key, open(r));
        else Object.assign(known, { title: r.title, texts: r.texts });
    }
    for (const [key, alert] of alerts) {
        if (alert.state !== "resolved" && !all.has(key)) Object.assign(alert, { state: "resolved", resolved_at_ms: now() * 1000 });
    }
    return [...alerts.values()].sort((a, b) => b.opened_at_ms - a.opened_at_ms);
}

function list(query: URLSearchParams): api.AlertsPage {
    const { items, next_cursor } = page(current().filter((a) => lets(query, "state", a.state) && lets(query, "severity", a.severity) && lets(query, "kind", a.kind) && lets(query, "host_id", a.host_id) && lets(query, "rule_id", a.rule_id)), query);
    return { alerts: items, next_cursor };
}

function summary(): api.AlertsSummary {
    const active = current().filter((a) => a.state === "open");
    return { open: active.length, failing_channels: 0, by_severity: Object.fromEntries([...Map.groupBy(active, (a) => a.severity)].map(([s, all]) => [s, all.length])) };
}

function acknowledge(ids: string[]): { acknowledged: number } {
    const found = current().filter((a) => ids.includes(a.id) && a.state === "open");
    for (const a of found) Object.assign(a, { state: "acknowledged", acknowledged_at_ms: now() * 1000, acknowledged_by: USER.id, acknowledged_by_name: USER.username });
    return { acknowledged: found.length };
}

async function problems(query: URLSearchParams): Promise<api.Problems> {
    const { title, description, remediation } = await textsOf("services.service_failed");
    const all = fleet.flatMap((h) =>
        failedServices(h).map((s): api.Problem => ({
            host_id: h.id, hostname: h.facts.name, kind: "services", item: s.name, name: s.name, problem: "service_failed", severity: "high", detail: `exit code ${s.exitCode}`, title, description, remediation,
            first_seen_unix: s.since, checked_at_unix: collectedAt(h),
        })),
    );
    const shown = all.filter((p) => lets(query, "host_id", p.host_id) && lets(query, "kind", p.kind) && lets(query, "severity", p.severity) && lets(query, "problem", p.problem) && has(query, p.hostname, p.item)).sort(bySeverity);
    return {
        problems: shown, hosts: new Set(shown.map((p) => p.host_id)).size, counts: countSeverities(shown), kinds: { services: shown.length }, all_kinds: ["services"],
        coverage: [{ kind: "services", checked: fleet.length, failed: 0, never: 0 }], can_mark: false, expected: 0,
    };
}

export const alertRoutes: Routes = {
    [`GET ${P}/alerts`]: ({ query }) => list(query),
    [`GET ${P}/alerts/summary`]: summary,
    [`POST ${P}/alerts/acknowledge`]: async (c) => acknowledge((await c.json<{ ids: string[] }>()).ids),
    [`GET ${P}/alerts/:alert`]: ({ at }) => {
        const alert = current().find((a) => a.id === at.alert);
        if (!alert) throw notFound("alert");
        return alert;
    },
    [`GET ${P}/problems`]: ({ query }) => problems(query),
};
