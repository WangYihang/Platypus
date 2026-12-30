import dayjs from "dayjs";

import type { ActivityItem, TimelineEvent, TimelineSource, TimelineSourceName } from "@/lib/api";
import { changeTitle } from "@/lib/detailText";
import { listWords } from "@/lib/listWords";
import { collectedKinds } from "@/lib/lookOnly";
import { spaced, written } from "@/lib/nouns";
import type { Permission } from "@/lib/permissions";
import { pluginName } from "@/lib/pluginName";
import { sentences } from "@/lib/sentence";
import { shortCommand } from "@/pages/activities/shortCommand";
import { preparationTitle } from "@/preparation/event";

import { changeLabel, kindLabel } from "../changes/changes";
import { loginFrom } from "../plugins/sys-logins/authEventColumns";
import { locale, t, word } from "@/i18n";
import { personName } from "@/lib/personName";

/** The sources, and what each needs. */
export const SOURCES: Record<TimelineSourceName, Permission> = {
    changes: "inventory:read",
    logins: "inventory:history",
    failed_logins: "inventory:history",
    commands: "inventory:history",
    connections: "hosts:read",
    alerts: "hosts:read",
    platypus: "activity:read",
};

/** A source, as the page calls it. */
export const sourceLabel = (source: TimelineSourceName) => t(`host:timeline.source.${source}`);

const inWords = ({ source }: TimelineSource) => t(`host:timeline.inSentence.${source}`);

// What was done to: the page is of one host, so that is not said again.
function objectOf(a: ActivityItem): string | undefined {
    if (/^(download|upload|tunnel\.target)/.test(a.action)) return a.target_label;
    const meta = typeof a.meta === "object" ? a.meta : {};
    if (typeof meta.plugin_id === "string" && a.action.startsWith("plugin.")) return pluginName({ id: meta.plugin_id, name: meta.plugin_id });
    return shortCommand(a) ?? [meta.path, meta.from, meta.name, meta.key, meta.container].find((v) => typeof v === "string");
}

function activityTitle(a: ActivityItem): string {
    const prepared = preparationTitle(a);
    if (prepared) return prepared;
    const words = word("activities:kind", a.action, "");
    const what = [words || a.action, words ? objectOf(a) : a.target_label].filter(Boolean).join(" ");
    return a.outcome === "success" ? what : t("activities:kindOutcome", { what, outcome: word("activities:outcome", a.outcome) });
}

// The server does some things itself, as "system:reconcile" and others.
const actorOf = (a: ActivityItem) => (a.actor_type === "system" ? t("activities:actorType.system") : personName(t, a.actor_name));

/** What happened, in words. A command is itself. */
export function titleOf(e: TimelineEvent): string {
    if (e.change?.item === "machine") return t("host:changes.otherMachine");
    if (e.change) return t("host:timeline.what.change", { change: changeLabel(e.change.change), title: changeTitle(e.change.title) });
    if (e.command) return e.command.command;
    if (e.connection) {
        const { online, session } = e.connection;
        if (!online) return t("host:timeline.what.disconnected");
        return session.remote_addr ? t("host:timeline.what.connectedFrom", { address: session.remote_addr }) : t("host:timeline.what.connected");
    }
    if (e.alert) return sentences(e.alert.title, e.alert.texts?.title);
    if (e.activity) return activityTitle(e.activity);
    const l = e.login;
    if (!l) return "";
    const from = loginFrom(l);
    let what = word("collected:logins.kinds", l.kind);
    if (l.target_user) what = t("host:timeline.login.as", { what, user: l.target_user });
    if (from) what = t("host:timeline.login.from", { what, from });
    return l.command ? t("host:timeline.login.command", { what, command: l.command }) : what;
}

export const userOf = (e: TimelineEvent): string | undefined =>
    e.change?.user ?? e.login?.user ?? e.command?.username ?? (e.activity && actorOf(e.activity));

/** One row of the page: an event, or several of a kind in a row. */
export interface Entry {
    id: string;
    day: string;
    /** The newest first. */
    events: [TimelineEvent, ...TimelineEvent[]];
}

const dayOf = (e: TimelineEvent) => dayjs(e.at_us / 1000).format(t("host:timeline.format.heading"));

const idOf = (e: TimelineEvent) => {
    const c = e.connection;
    return `${e.source} ${c ? `${c.online} ${c.session.id}` : (e.change ?? e.login ?? e.command ?? e.alert ?? e.activity)?.id}`;
};

// What events that share a row have in common; undefined stays alone.
function likeness(e: TimelineEvent): string | undefined {
    switch (e.source) {
        case "failed_logins":
            return (e.login && loginFrom(e.login)) || "";
        case "connections":
            return "";
        case "logins":
        case "commands":
        case "platypus":
            return `${userOf(e)} ${titleOf(e)}`;
    }
    return undefined;
}

/**
 * fold puts events of a day that come one after the other and are of a kind
 * into one row. The connections stay apart when they are all there is.
 */
export function fold(events: readonly TimelineEvent[], onlyConnections = false): Entry[] {
    const out: Entry[] = [];
    let last: string | undefined;
    for (const e of events) {
        const day = dayOf(e);
        const like = onlyConnections ? undefined : likeness(e);
        const key = like === undefined ? undefined : `${day} ${e.source} ${e.time} ${like}`;
        if (key !== undefined && key === last) out[out.length - 1]!.events.push(e);
        else out.push({ id: idOf(e), day, events: [e] });
        last = key;
    }
    return out;
}

const times = (n: number) => t("host:timeline.times", { count: n, n: written(n) });

// For one failed login sshd and PAM write several lines. As the alerts, a row counts
// those of kind login_failed, and the others only if there are none.
function counted({ events }: Entry): Entry["events"] {
    const [first, ...rest] = events.filter((e) => e.login?.kind === "login_failed");
    return first ? [first, ...rest] : events;
}

/** How often it happened: a log can say so in one event. */
export const countOf = (entry: Entry) => counted(entry).reduce((n, e) => n + (e.login?.count ?? e.activity?.count ?? 1), 0);

/** The title of a row. */
export function entryTitle(entry: Entry): string {
    const [e] = counted(entry);
    const n = countOf(entry);
    if (n === 1) return titleOf(e);
    if (e.login?.kind === "login_failed") {
        const from = e.login && loginFrom(e.login);
        return from ? t("host:timeline.what.failedFrom", { count: n, n: written(n), from }) : t("host:timeline.what.failed", { count: n, n: written(n) });
    }
    if (e.source === "connections") {
        const on = entry.events.filter((x) => x.connection?.online).length;
        if (on === 1 && n === 2) return e.connection?.online ? t("host:timeline.what.reconnected") : t("host:timeline.what.connectedAndGone");
        return t("host:timeline.what.connections", { on: times(on), off: times(n - on) });
    }
    return t("host:timeline.what.repeated", { what: titleOf(e), times: times(n) });
}

/** The agent connected and still is. */
export const isLive = ({ events: [e] }: Entry) => !!e.connection?.online && !e.connection.session.disconnected_at;

/** The users of a row, the newest first, each once. */
export const entryUsers = (entry: Entry) => [...new Set(entry.events.flatMap((e) => userOf(e) ?? []))];

/** The time of a row by the clock; its day is in the heading. */
export function entryTime({ events }: Entry): string {
    const [newest, oldest] = [events[0], events[events.length - 1]!].map((e) => dayjs(e.at_us / 1000));
    if (events[0].time === "seen") return t("host:timeline.format.seen", { time: newest!.format("HH:mm") });
    const [from, to] = [oldest!.format("HH:mm"), newest!.format("HH:mm")];
    return events.length === 1 || from === to ? newest!.format("HH:mm:ss") : t("host:timeline.format.range", { from, to });
}

/** When it happened, in full, and by whose clock. */
export function eventTime(e: TimelineEvent): string {
    const at = (us: number) => ({ at: new Date(us / 1000).toLocaleString(locale()) });
    const byHost = e.clock === "host";
    if (e.time === "occurred") return t(byHost ? "host:time.host" : "host:time.server", at(e.at_us));
    return [
        t(byHost ? "host:time.seenHost" : "host:time.seenServer", at(e.at_us)),
        e.after_us ? t("host:time.after", at(e.after_us)) : t("host:time.unknown"),
    ].join(t("common:space"));
}

/** What someone does not see, and the permission each needs. */
export function missingSources(sources: readonly TimelineSource[]): string[] {
    const by = new Map<string, string[]>();
    for (const s of sources) if (!s.allowed) by.set(s.needs, [...(by.get(s.needs) ?? []), inWords(s)]);
    const alerts = sources.flatMap((s) => (s.allowed && s.also_needs) || []);
    const capital = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);
    return [
        ...[...by].map(([needs, labels]) => t("host:timeline.missing.sources", { sources: spaced(capital(listWords(labels))), permission: needs })),
        ...(alerts.length > 0 ? [t("host:timeline.missing.alerts", { permissions: listWords(alerts) })] : []),
    ];
}

/** How far back the sources that are shown go. */
export function reach(sources: readonly TimelineSource[], host: { look_only: boolean; os?: string }): string {
    // Of the failed logins the server does not say it.
    const shown = sources.filter((s) => s.shown && s.source !== "failed_logins");
    const known = shown.flatMap((s) => (s.since_us ? [t("host:timeline.reach.since", { source: inWords(s), day: dayjs(s.since_us / 1000).format(t("host:timeline.format.day")) })] : []));
    const nothing = shown.filter((s) => !s.since_us).map(inWords);
    const kinds = (of: "not_collected" | "limited") => shown.flatMap((s) => collectedKinds(s[of], host)?.map(kindLabel) ?? []).join(t("common:comma"));
    const [notCollected, limited] = [kinds("not_collected"), kinds("limited")];
    return [
        known.length > 0 && t("host:timeline.reach.backTo", { sources: known.join(t("common:comma")) }),
        nothing.length > 0 && t("host:timeline.reach.nothing", { sources: nothing.join(t("common:comma")) }),
        notCollected && t("host:timeline.reach.notCollected", { kinds: notCollected }),
        limited && t("host:timeline.reach.limited", { kinds: limited }),
    ]
        .filter(Boolean)
        .join(t("common:space"));
}
