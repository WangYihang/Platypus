import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import { DAY, HOUR, MINUTE, OPENED, iso, now } from "../world/time";
import { PROJECT, fleet } from "../world/world";
import { SERVICE_FAILED, failedServices } from "./collected";
import { collectedAt } from "./hosts";
import { USER } from "./project";
import { P, type Routes, notFound } from "./server";

const LIMIT = 90;
const sentence = (code: string, values: Record<string, string>) => [{ code, values }];
const time = (unix: number) => iso(unix).slice(0, 16).replace("T", " ") + " UTC";

type Found = Pick<api.AlertView, "id" | "kind" | "severity" | "title" | "detail" | "texts" | "rule_name"> & { host: Host; since: number };

/** What an alert says as long as it is true on the host. */
function found(host: Host): Found[] {
    const full = host.files.disks.map((disk) => ({ disk, percent: (host.files.used(disk) / disk.total) * 100 })).filter((d) => d.percent >= LIMIT);
    const usage = full.map(({ disk, percent }): Found => {
        const values = { disk: disk.mountpoint, percent: percent.toFixed(0) };
        // As the curve of the disk has it.
        const over = host.files.usedAt(disk, OPENED) - (disk.total * LIMIT) / 100;
        const since = Math.round(OPENED - Math.max(0, (over / disk.dailyGrowth) * DAY)) + 15 * MINUTE;
        return {
            host, since, id: `alert-usage-${host.facts.name}-${disk.mountpoint}`, kind: "usage_high", rule_name: "High usage", severity: "high", title: `Disk ${values.disk} is ${values.percent}% full`,
            detail: `At ${LIMIT}% or more for 15 min, up to ${time(since)}.`,
            texts: { title: sentence("disk_full", values), detail: sentence("usage_since", { limit: String(LIMIT), minutes: "15", time: time(since) }) },
        };
    });
    const services = failedServices(host).map((s): Found => ({
        host, since: s.since + 5 * MINUTE, id: `alert-service-${host.facts.name}-${s.name}`, kind: "service_failed", rule_name: "Failed service", severity: "high",
        title: `Service failed: ${s.name}`, detail: `exit code ${s.exitCode}.`,
        texts: { title: sentence("problem_of", { finding: "services.service_failed", name: s.name }), detail: sentence("problem_detail", { detail: `exit code ${s.exitCode}` }) },
    }));
    const offline: Found[] = host.online ? [] : [{
        host, since: host.lastSeen() + 15 * MINUTE, id: `alert-offline-${host.facts.name}`, kind: "host_offline", rule_name: "Host offline", severity: "medium", title: "Host is offline",
        detail: `Last seen ${time(host.lastSeen())}.`, texts: { title: sentence("offline", {}), detail: sentence("last_seen", { time: time(host.lastSeen()) }) },
    }];
    return [...usage, ...services, ...offline];
}

// Alerts stay in the list after they are over: opened once, acknowledged and resolved here.
const alerts = new Map<string, api.AlertView>();

function open({ host, since, ...is }: Found): api.AlertView {
    const at = since * 1000;
    return { ...is, project_id: PROJECT, rule_id: `rule-${is.kind}`, default_name: true, host_id: host.id, hostname: host.facts.name, state: "open", count: 1, opened_at_ms: at, last_seen_at_ms: at };
}

function current(): api.AlertView[] {
    const all = fleet.flatMap(found);
    for (const f of all) {
        const known = alerts.get(f.id);
        if (!known || known.state === "resolved") alerts.set(f.id, open(f));
        else Object.assign(known, { title: f.title, texts: f.texts, last_seen_at_ms: now() * 1000 });
    }
    for (const alert of alerts.values()) {
        if (alert.state !== "resolved" && !all.some((f) => f.id === alert.id)) Object.assign(alert, { state: "resolved", resolved_at_ms: now() * 1000 });
    }
    return [...alerts.values()].sort((a, b) => b.opened_at_ms - a.opened_at_ms);
}

function list(query: URLSearchParams): api.AlertsPage {
    const any = (name: string, value: string) => !query.get(name) || query.get(name)!.split(",").includes(value);
    return { alerts: current().filter((a) => any("state", a.state) && any("severity", a.severity) && any("kind", a.kind) && any("host_id", a.host_id)) };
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

function problems(query: URLSearchParams): api.Problems {
    const all = fleet.flatMap((h) =>
        failedServices(h).map((s): api.Problem => ({
            host_id: h.id, hostname: h.facts.name, kind: "services", item: s.name, name: s.name, problem: "service_failed", severity: "high", detail: `exit code ${s.exitCode}`, ...SERVICE_FAILED,
            first_seen_unix: s.since, checked_at_unix: collectedAt(h),
        })),
    );
    const any = (name: string, value: string) => !query.has(name) || query.getAll(name).includes(value);
    const q = (query.get("q") ?? "").toLowerCase();
    const shown = all.filter((p) => any("host_id", p.host_id!) && any("kind", p.kind) && any("severity", p.severity) && any("problem", p.problem) && `${p.hostname} ${p.item}`.toLowerCase().includes(q));
    return {
        problems: shown, hosts: new Set(shown.map((p) => p.host_id)).size, counts: { critical: 0, high: shown.length, medium: 0, low: 0, info: 0 }, kinds: { services: shown.length }, all_kinds: ["services"],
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
    [`GET ${P}/alert_rules`]: (): api.AlertRulesPage => ({ rules: [], collection_interval_sec: HOUR }),
    [`GET ${P}/problems`]: ({ query }) => problems(query),
};
