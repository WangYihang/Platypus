import { WAIT } from "../answer";
import { authJSON } from "../auth";
import { confirmed } from "../confirmed";
import { postJSON } from "./bulk";
import { type Page, fetchRest, MAX_PAGE_LIMIT, pagePath } from "./paging";
import type { Severity } from "./hosts";
import type * as api from "./schema.gen";
import type { Refine } from "./refine";
import type { Schedule } from "./schedule";

// Alerts and alert rules (#467), the wire shapes of
// internal/operations/ops_alerts.go. Times are Unix milliseconds.

export type AlertKind = api.AlertView["kind"];

export type AlertState = api.AlertView["state"];

export type Alert = api.AlertView;

export type AlertComment = api.AlertCommentView;

export type TakenAlerts = api.TakenAlerts;

export type AlertDelivery = api.AlertDeliveryView;

/** A message to a channel, with how much it told. */
export type ChannelDelivery = api.AlertChannelDelivery;

/** What a rule about new items can tell of. */
export type AlertItem = NonNullable<api.Params["items"]>[number];

export type AlertRuleParams = api.Params;

/** The hosts with tag, without those with not_tag: a key, or key=value. */
export type AlertRuleScope = api.AlertScope;

export type AlertRule = api.AlertRuleView;

export type ChannelKind = api.AlertChannelView["kind"];

/** Events beyond alerts and hosts going online or offline. */
export type ChannelEvent = api.AlertChannelView["events"][number];

export type AlertChannel = Refine<api.AlertChannelView, { weekly_summary?: ChannelSchedule }>;

/** What a project sees of a channel of the server. */
export type ServerChannel = api.ServerChannelView;

/** Another channel that sends to the same address. */
export type SameAddress = api.SameAddress;

/** Its time zone is that of the channel. */
export type ChannelSchedule = Omit<Schedule, "time_zone">;

export type AlertsSummary = Refine<api.AlertsSummary, { by_severity: Partial<Record<Severity, number>> }>;

export interface AlertQuery {
    state?: readonly string[];
    severity?: readonly string[];
    kind?: readonly string[];
    host_id?: string;
}

/** The most alerts one request may acknowledge or take. */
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

/** takeAlerts gives open alerts to the caller, with over also those that somebody else has. */
export async function takeAlerts(pid: string, ids: readonly string[], over: boolean): Promise<TakenAlerts> {
    const all: TakenAlerts = { taken: 0, others: [] };
    for (let i = 0; i < ids.length; i += MAX_ACKNOWLEDGE) {
        const j = await postJSON<TakenAlerts>(`${base(pid)}/alerts/take`, { ids: ids.slice(i, i + MAX_ACKNOWLEDGE), take_over: over });
        all.taken += j.taken;
        all.others.push(...j.others);
    }
    return all;
}

/** releaseAlert returns how many alerts, 0 or 1, the caller had and gave back. */
export async function releaseAlert(pid: string, id: string): Promise<number> {
    return (await postJSON<api.ReleasedAlerts>(`${base(pid)}/alerts/release`, { ids: [id] })).released;
}

const commentsPath = (pid: string, id: string) => `${base(pid)}/alerts/${encodeURIComponent(id)}/comments`;

export function commentAlert(pid: string, id: string, body: string): Promise<AlertComment> {
    return postJSON(commentsPath(pid, id), { body });
}

export function deleteAlertComment(pid: string, id: string, comment: string): Promise<void> {
    return authJSON(`${commentsPath(pid, id)}/${encodeURIComponent(comment)}`, { method: "DELETE" });
}

export type AlertRules = Pick<api.AlertRulesPage, "rules" | "collection_interval_sec">;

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
export type AlertRulePreview = api.Preview;

export function previewAlertRule(pid: string, rule: Pick<AlertRule, "kind" | "params" | "scope">): Promise<AlertRulePreview> {
    return postJSON(`${base(pid)}/alert_rules/preview`, rule);
}

export function getAlert(pid: string, id: string): Promise<Alert> {
    return authJSON(`${base(pid)}/alerts/${encodeURIComponent(id)}`);
}

export type AlertChannels = Refine<api.AlertChannelsPage, { channels: AlertChannel[]; unavailable: Partial<Record<ChannelKind, string>> }>;

/** In place of a project: the channels of the server, which are told of all projects. */
export const ALL_PROJECTS = "";

const channelBase = (pid: string) => (pid === ALL_PROJECTS ? "/api/v1/admin" : base(pid));

/** All channels: a project, or the server, has at most 20. */
export function listAlertChannels(pid: string): Promise<AlertChannels> {
    return authJSON(`${channelBase(pid)}/alert_channels?limit=${MAX_PAGE_LIMIT}`);
}

const channelPath = (pid: string, id: string) => `${channelBase(pid)}/alert_channels/${encodeURIComponent(id)}`;

export async function listChannelDeliveries(pid: string, id: string, cursor?: string): Promise<Page<ChannelDelivery>> {
    const j = await authJSON<{ deliveries: ChannelDelivery[]; next_cursor?: string }>(pagePath(`${channelPath(pid, id)}/deliveries`, { cursor }));
    return { items: j.deliveries, next_cursor: j.next_cursor };
}

export type AlertChannelFields = api.AlertChannelFields;

/** The words of a channel for messages about one host. */
export type HostTemplate = api.HostTemplate;

export type HostPreview = api.HostPreview;

export type TemplateProblem = api.TemplateProblem;

/** What a message about a host depends on, beside the host and the template. */
export type HostMessageSettings = Pick<api.PreviewHostMessageFields, "language" | "time_zone" | "addresses" | "people" | "note">;

export function previewHostMessage(pid: string, message: api.PreviewHostMessageFields): Promise<HostPreview> {
    return postJSON(`${channelBase(pid)}/alert_channels/preview`, message);
}

export function createAlertChannel(pid: string, channel: AlertChannelFields & { kind: ChannelKind }): Promise<AlertChannel> {
    return postJSON(`${channelBase(pid)}/alert_channels`, channel);
}

/** Only channels of the server tell of accounts and rights, and stopping that takes a confirmation. */
const silencing = <T>(pid: string, send: (receipt: Record<string, string>) => Promise<T>): Promise<T> =>
    pid === ALL_PROJECTS ? confirmed("channel", send) : send({});

export function updateAlertChannel(pid: string, id: string, change: AlertChannelFields): Promise<AlertChannel> {
    return silencing(pid, (receipt) =>
        authJSON(channelPath(pid, id), {
            method: "PATCH",
            headers: { "Content-Type": "application/json", ...receipt },
            body: JSON.stringify(change),
        }),
    );
}

/** Answers ask_account_events: whether all channels of the server are told of accounts and rights. */
export function answerAccountEvents(on: boolean): Promise<api.AnsweredAccountEvents> {
    return postJSON(`${channelBase(ALL_PROJECTS)}/alert_channels/account_events`, { on });
}

export function deleteAlertChannel(pid: string, id: string): Promise<{ deleted: boolean }> {
    return silencing(pid, (receipt) => authJSON(channelPath(pid, id), { method: "DELETE", headers: receipt }));
}

/** Sends a message without alerts and waits for the answer. */
export function testAlertChannel(pid: string, id: string): Promise<{ ok: boolean; error?: string }> {
    return postJSON(`${channelPath(pid, id)}/test`, {}, WAIT.host);
}

/** Messages about alerts held back for a while. */
export type AlertMute = api.AlertMuteView;

export interface MuteQuery {
    /** Leaves out those that are over. */
    current?: boolean;
    /** Leaves out those that are not for this host. */
    host_id?: string;
}

/** The running come first, then the planned, then those that are over. */
export async function listAlertMutes(pid: string, { current, host_id }: MuteQuery, cursor?: string): Promise<Page<AlertMute>> {
    const p = new URLSearchParams({ ...(current && { current: "true" }), ...(host_id && { host_id }) });
    const j = await authJSON<{ mutes: AlertMute[]; next_cursor?: string }>(pagePath(`${base(pid)}/alert_mutes?${p}`, { cursor }));
    return { items: j.mutes, next_cursor: j.next_cursor };
}

const mutePath = (pid: string, id: string) => `${base(pid)}/alert_mutes/${encodeURIComponent(id)}`;

export function createAlertMute(pid: string, mute: api.CreateAlertMuteRequest): Promise<AlertMute> {
    return postJSON(`${base(pid)}/alert_mutes`, mute);
}

export function moveAlertMuteEnd(pid: string, id: string, endsAtMs: number): Promise<AlertMute> {
    return authJSON(mutePath(pid, id), {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ ends_at_ms: endsAtMs }),
    });
}

/** Ends a mute now, or takes back one that has not begun. */
export async function endAlertMute(pid: string, id: string): Promise<void> {
    await authJSON(mutePath(pid, id), { method: "DELETE" });
}

export function retryAlertDelivery(pid: string, id: string): Promise<{ pending: boolean }> {
    return postJSON(`${channelBase(pid)}/alert_deliveries/${encodeURIComponent(id)}/retry`, {});
}
