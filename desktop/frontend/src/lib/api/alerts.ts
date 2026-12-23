import type { InventoryKind } from "@/lib/inventoryKinds";
import type { Sentence } from "@/lib/sentence";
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
    | "host_offline"
    | "usage_high"
    | "host_health"
    | "oom_kill"
    | "item_new"
    | "file_changed";

export type AlertState = "open" | "acknowledged" | "resolved";

export interface AlertTexts {
    title?: Sentence[];
    detail?: Sentence[];
    resolved_reason?: Sentence[];
}

export interface Alert {
    id: string;
    rule_id: string;
    rule_name: string;
    /** The rule had the name that its kind gives it. */
    default_name?: boolean;
    kind: AlertKind;
    host_id: string;
    /** The host's name when the alert opened. */
    hostname: string;
    state: AlertState;
    severity: Severity;
    title: string;
    detail?: string;
    /** title, detail and resolved_reason by code; absent for old alerts. */
    texts?: AlertTexts;
    /** How often it happened. */
    count: number;
    opened_at_ms: number;
    last_seen_at_ms: number;
    acknowledged_at_ms?: number;
    acknowledged_by_name?: string;
    resolved_at_ms?: number;
    resolved_reason?: string;
    /** Kinds of the inventory that are collected every hour because of it. */
    collecting?: { kinds: InventoryKind[]; until_ms: number };
    /** What channels were told about it, or will be. Lists leave it out. */
    deliveries?: AlertDelivery[];
    /** Of which deliveries has the last 50. */
    deliveries_total?: number;
}

export interface AlertDelivery {
    /** Absent while it waits to join a message. */
    id?: string;
    channel_id: string;
    channel_name: string;
    event: "opened" | "resolved";
    state: "pending" | "sent" | "failed";
    attempts: number;
    next_attempt_at_ms?: number;
    error?: string;
    finished_at_ms?: number;
}

/** A message to a channel, with how much it told. */
export interface ChannelDelivery extends Pick<AlertDelivery, "state" | "attempts" | "next_attempt_at_ms" | "error" | "finished_at_ms"> {
    id: string;
    created_at_ms: number;
    opened: number;
    resolved: number;
    hosts_online: number;
    hosts_offline: number;
    /** Other events. */
    events: number;
}

/** What a rule about new items can tell of. */
export type AlertItem = "entry" | "container" | "port" | "program";

export interface AlertRuleParams {
    failures?: number;
    window_min?: number;
    min_severity?: Severity;
    offline_min?: number;
    metric?: "disk" | "memory" | "cpu" | "memory_pressure";
    limit_percent?: number;
    high_min?: number;
    items?: AlertItem[];
}

/** The hosts with tag, without those with not_tag: a key, or key=value. */
export interface AlertRuleScope {
    tag?: string;
    not_tag?: string;
}

export interface AlertRule {
    id: string;
    kind: AlertKind;
    builtin: boolean;
    /** name is the one that the kind gives a rule. */
    default_name?: boolean;
    name: string;
    enabled: boolean;
    severity: Severity;
    params: AlertRuleParams;
    scope: AlertRuleScope;
    last_alert_at_ms?: number;
    /** Where it sends its alerts. */
    channels: { id: string; name: string }[];
}

export type ChannelKind = "json" | "slack" | "feishu" | "telegram" | "wecom" | "dingtalk" | "email" | "ntfy" | "gotify" | "bark" | "discord";

/** Events beyond alerts and hosts going online or offline. */
export type ChannelEvent =
    | "host.pending"
    | "host.approved"
    | "bulk_task.ended"
    | "terminal.opened"
    | "plugin.installed"
    | "plugin.upgraded"
    | "enrollment_token.created"
    | "inspection.ended";

export interface AlertChannel {
    id: string;
    name: string;
    kind: ChannelKind;
    /** Where it sends to, as it may be shown: the host of a URL, a chat id, or the recipients of mails. */
    target: string;
    enabled: boolean;
    /** It is told of hosts that go online or offline. */
    host_events: boolean;
    events: ChannelEvent[];
    /** The names of the settings that are stored. */
    settings: string[];
    last_ok_at_ms?: number;
    /** Why the last message did not arrive; absent once one did again. */
    last_error?: string;
    last_error_at_ms?: number;
}

export interface AlertsSummary {
    open: number;
    by_severity: Partial<Record<Severity, number>>;
    failing_channels: number;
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

const rulePath = (pid: string, id: string) => `${base(pid)}/alert_rules/${encodeURIComponent(id)}`;

/** Changes what change names; params and scope as a whole. */
export function updateAlertRule(
    pid: string,
    id: string,
    change: Partial<Pick<AlertRule, "name" | "enabled" | "severity" | "params" | "scope">> & { channel_ids?: string[] },
): Promise<AlertRule> {
    return authJSON(rulePath(pid, id), {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(change),
    });
}

export function createAlertRule(
    pid: string,
    rule: Pick<AlertRule, "kind" | "name" | "enabled" | "params" | "scope"> & { severity?: Severity; channel_ids?: string[] },
): Promise<AlertRule> {
    return postJSON(`${base(pid)}/alert_rules`, rule);
}

export function deleteAlertRule(pid: string, id: string): Promise<{ deleted: boolean }> {
    return authJSON(rulePath(pid, id), { method: "DELETE" });
}

/** What a rule finds in the data the server has now. */
export interface AlertRulePreview {
    /** Alerts since from_ms for the login kinds, hosts offline that long
     *  now, current findings, or known SSH keys. */
    found: number;
    hosts: number;
    hosts_in_scope: number;
    examples: { host_id: string; hostname: string; title: string; detail?: string; texts?: AlertTexts }[];
    from_ms?: number;
    /** There was too much to read: only hosts_checked were looked at. */
    truncated?: boolean;
    hosts_checked: number;
}

export function previewAlertRule(pid: string, rule: Pick<AlertRule, "kind" | "params" | "scope">): Promise<AlertRulePreview> {
    return postJSON(`${base(pid)}/alert_rules/preview`, rule);
}

export function getAlert(pid: string, id: string): Promise<Alert> {
    return authJSON(`${base(pid)}/alerts/${encodeURIComponent(id)}`);
}

export interface AlertChannels {
    channels: AlertChannel[];
    server_bot: boolean;
    /** The kinds this server cannot send to, with the reason. */
    unavailable: Partial<Record<ChannelKind, string>>;
}

/** All channels: a project has at most 20. */
export function listAlertChannels(pid: string): Promise<AlertChannels> {
    return authJSON(`${base(pid)}/alert_channels?limit=${MAX_PAGE_LIMIT}`);
}

const channelPath = (pid: string, id: string) => `${base(pid)}/alert_channels/${encodeURIComponent(id)}`;

export async function listChannelDeliveries(pid: string, id: string, cursor?: string): Promise<Page<ChannelDelivery>> {
    const j = await authJSON<{ deliveries: ChannelDelivery[]; next_cursor?: string }>(pagePath(`${channelPath(pid, id)}/deliveries`, { cursor }));
    return { items: j.deliveries, next_cursor: j.next_cursor };
}

export interface AlertChannelFields {
    name?: string;
    enabled?: boolean;
    host_events?: boolean;
    events?: ChannelEvent[];
    /**
     * Such as url; they depend on the kind. They are stored encrypted and
     * never come back; "" removes one, and those left out stay.
     */
    settings?: Record<string, string>;
}

export function createAlertChannel(pid: string, channel: AlertChannelFields & { kind: ChannelKind }): Promise<AlertChannel> {
    return postJSON(`${base(pid)}/alert_channels`, channel);
}

export function updateAlertChannel(pid: string, id: string, change: AlertChannelFields): Promise<AlertChannel> {
    return authJSON(channelPath(pid, id), {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(change),
    });
}

export function deleteAlertChannel(pid: string, id: string): Promise<{ deleted: boolean }> {
    return authJSON(channelPath(pid, id), { method: "DELETE" });
}

/** Sends a message without alerts and waits for the answer. */
export function testAlertChannel(pid: string, id: string): Promise<{ ok: boolean; error?: string }> {
    return postJSON(`${channelPath(pid, id)}/test`, {});
}

export function retryAlertDelivery(pid: string, id: string): Promise<{ pending: boolean }> {
    return postJSON(`${base(pid)}/alert_deliveries/${encodeURIComponent(id)}/retry`, {});
}
