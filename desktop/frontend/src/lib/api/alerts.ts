import { authJSON } from "../auth";
import { postJSON } from "./bulk";
import { type Page, fetchRest, MAX_PAGE_LIMIT, pagePath } from "./paging";
import type { Severity } from "./hosts";

// Alerts and alert rules (#467), the wire shapes of
// internal/operations/ops_alerts.go. Times are Unix milliseconds.

export type AlertKind =
    | "ssh_key_added"
    | "login_after_failures"
    | "finding_new"
    | "login_failures"
    | "host_offline";

export type AlertState = "open" | "acknowledged" | "resolved";

export interface Alert {
    id: string;
    rule_id: string;
    rule_name: string;
    kind: AlertKind;
    host_id: string;
    /** The host's name when the alert opened. */
    hostname: string;
    state: AlertState;
    severity: Severity;
    title: string;
    detail?: string;
    /** How often it happened. */
    count: number;
    opened_at_ms: number;
    last_seen_at_ms: number;
    acknowledged_at_ms?: number;
    acknowledged_by_name?: string;
    resolved_at_ms?: number;
    resolved_reason?: string;
}

export interface AlertRule {
    id: string;
    kind: AlertKind;
    builtin: boolean;
    name: string;
    enabled: boolean;
    severity: Severity;
    params: { failures?: number; window_min?: number; min_severity?: Severity; offline_min?: number };
    scope: { tag?: string; not_tag?: string };
    last_alert_at_ms?: number;
}

export interface AlertsSummary {
    open: number;
    by_severity: Partial<Record<Severity, number>>;
}

export interface AlertQuery {
    state?: readonly string[];
    severity?: readonly string[];
    kind?: readonly string[];
    host_id?: string;
}

/** The most alerts one request may acknowledge. */
export const MAX_ACKNOWLEDGE = 200;

const base = (pid: string) => `/api/v1/projects/${encodeURIComponent(pid)}`;

export async function listAlerts(pid: string, query: AlertQuery, cursor?: string): Promise<Page<Alert>> {
    const p = new URLSearchParams();
    for (const [name, value] of Object.entries(query)) if (value?.length) p.set(name, String(value));
    const j = await authJSON<{ alerts: Alert[]; next_cursor?: string }>(pagePath(`${base(pid)}/alerts?${p}`, { cursor }));
    return { items: j.alerts, next_cursor: j.next_cursor };
}

export function getAlertsSummary(pid: string): Promise<AlertsSummary> {
    return authJSON(`${base(pid)}/alerts/summary`);
}

/** acknowledgeAlerts returns how many of the alerts were still open. */
export async function acknowledgeAlerts(pid: string, ids: readonly string[]): Promise<number> {
    let done = 0;
    for (let i = 0; i < ids.length; i += MAX_ACKNOWLEDGE) {
        const j = await postJSON<{ acknowledged: number }>(`${base(pid)}/alerts/acknowledge`, {
            ids: ids.slice(i, i + MAX_ACKNOWLEDGE),
        });
        done += j.acknowledged;
    }
    return done;
}

export interface AlertRules {
    rules: AlertRule[];
    /** How often logins and the SSH audit are collected; 0 when they are
     *  not collected on a schedule. */
    collection_interval_sec: number;
}

export async function listAlertRules(pid: string): Promise<AlertRules> {
    type Answer = AlertRules & { next_cursor?: string };
    const page = (cursor?: string) =>
        authJSON<Answer>(pagePath(`${base(pid)}/alert_rules`, { limit: MAX_PAGE_LIMIT, cursor }));
    const items = (a: Answer) => ({ items: a.rules, next_cursor: a.next_cursor });
    const first = await page();
    const rules = await fetchRest(items(first), async (cursor) => items(await page(cursor)));
    return { rules, collection_interval_sec: first.collection_interval_sec };
}

export function setAlertRuleEnabled(pid: string, id: string, enabled: boolean): Promise<AlertRule> {
    return authJSON(`${base(pid)}/alert_rules/${encodeURIComponent(id)}`, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ enabled }),
    });
}
