import dayjs from "dayjs";

import { type TimelineEvent, type TimelineSource, type TimelineSourceName } from "@/lib/api";
import { listWords } from "@/lib/listWords";
import type { Permission } from "@/lib/permissions";

import { CHANGE_LABEL, KIND_LABEL } from "../changes/changes";
import { loginFrom } from "../plugins/sys-logins/authEventColumns";
import { word } from "@/i18n";

/** The sources, as the page calls them, and what each needs. */
export const SOURCES: Record<TimelineSourceName, { label: string; needs: Permission }> = {
    changes: { label: "Changes", needs: "inventory:read" },
    logins: { label: "Logins", needs: "inventory:history" },
    failed_logins: { label: "Failed logins", needs: "inventory:history" },
    commands: { label: "Commands", needs: "inventory:history" },
    connections: { label: "Connections", needs: "hosts:read" },
    alerts: { label: "Alerts", needs: "hosts:read" },
    platypus: { label: "Platypus", needs: "activity:read" },
};

// Its name in a sentence.
const inWords = ({ source }: TimelineSource) => (source === "platypus" ? SOURCES[source].label : SOURCES[source].label.toLowerCase());

const HOUR = 3600;

/** The address of what happened an hour before and after a time. */
export const around = (atSeconds: number, withFailed = false) =>
    `timeline?around=${Math.floor(atSeconds)}${withFailed ? "&failed=1" : ""}`;

/** The hour before and after ?around=, or undefined without one. */
export function hoursAround(value?: string) {
    const at = Number(value);
    return at > 0 && Number.isSafeInteger(at) ? { at, since: Math.max(at - HOUR, 1), until: at + HOUR + 1 } : undefined;
}

/** What happened, in words. A command is itself. */
export function titleOf(e: TimelineEvent): string {
    if (e.change) return `${CHANGE_LABEL[e.change.change]}: ${e.change.title}`;
    if (e.command) return e.command.command;
    if (e.connection) {
        const { online, session } = e.connection;
        if (!online) return "Agent disconnected";
        return session.remote_addr ? `Agent connected from ${session.remote_addr}` : "Agent connected";
    }
    if (e.alert) return e.alert.title;
    if (e.activity) return [e.activity.action, e.activity.target_label].filter(Boolean).join(" ");
    const l = e.login;
    if (!l) return "";
    const from = loginFrom(l);
    return [
        word("collected:logins.kinds", l.kind),
        l.target_user && `as ${l.target_user}`,
        from && `from ${from}`,
        l.command && `: ${l.command}`,
    ]
        .filter(Boolean)
        .join(" ")
        .replace(" : ", ": ");
}

export const userOf = (e: TimelineEvent): string | undefined =>
    e.change?.user ?? e.login?.user ?? e.command?.username ?? e.activity?.actor_name;

/** One row of the page: an event, or several of a kind in a row. */
export interface Entry {
    id: string;
    day: string;
    /** The newest first. */
    events: [TimelineEvent, ...TimelineEvent[]];
}

const dayOf = (e: TimelineEvent) => dayjs(e.at_us / 1000).format("dddd, D MMMM YYYY");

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

const times = (n: number) => (n === 1 ? "once" : `${n.toLocaleString("en-US")} times`);

/** How often it happened: a log can say so in one event. */
export const countOf = (entry: Entry) => entry.events.reduce((n, e) => n + (e.login?.count ?? e.activity?.count ?? 1), 0);

/** The title of a row. */
export function entryTitle(entry: Entry): string {
    const [e] = entry.events;
    const n = countOf(entry);
    if (n === 1) return titleOf(e);
    if (e.source === "failed_logins") {
        const from = e.login && loginFrom(e.login);
        return `${n.toLocaleString("en-US")} failed logins${from ? ` from ${from}` : ""}`;
    }
    if (e.source === "connections") {
        const on = entry.events.filter((x) => x.connection?.online).length;
        if (on === 1 && n === 2) return e.connection?.online ? "Agent reconnected" : "Agent connected and disconnected";
        return `Agent connected ${times(on)}, disconnected ${times(n - on)}`;
    }
    return `${titleOf(e)} (${times(n)})`;
}

/** The agent connected and still is. */
export const isLive = ({ events: [e] }: Entry) => !!e.connection?.online && !e.connection.session.disconnected_at;

/** The users of a row, the newest first, each once. */
export const entryUsers = (entry: Entry) => [...new Set(entry.events.flatMap((e) => userOf(e) ?? []))];

/** The time of a row by the clock; its day is in the heading. */
export function entryTime({ events }: Entry): string {
    const [newest, oldest] = [events[0], events[events.length - 1]!].map((e) => dayjs(e.at_us / 1000));
    if (events[0].time === "seen") return `Seen ${newest!.format("HH:mm")}`;
    const [from, to] = [oldest!.format("HH:mm"), newest!.format("HH:mm")];
    return events.length === 1 || from === to ? newest!.format("HH:mm:ss") : `${from} to ${to}`;
}

/** When it happened, in full, and by whose clock. */
export function eventTime(e: TimelineEvent): string {
    const at = (us: number) => new Date(us / 1000).toLocaleString();
    const clock = e.clock === "host" ? "by the host's clock" : "by the server's clock";
    if (e.time === "occurred") return `${at(e.at_us)}, ${clock}`;
    const seen = `First seen ${at(e.at_us)}, ${clock}.`;
    return e.after_us ? `${seen} It happened after ${at(e.after_us)}.` : `${seen} When it happened is not known.`;
}

/** What someone does not see, and the permission each needs. */
export function missingSources(sources: readonly TimelineSource[]): string[] {
    const by = new Map<string, string[]>();
    for (const s of sources) if (!s.allowed) by.set(s.needs, [...(by.get(s.needs) ?? []), inWords(s)]);
    const alerts = sources.flatMap((s) => (s.allowed && s.also_needs) || []);
    const capital = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);
    return [
        ...[...by].map(([needs, labels]) => `${capital(listWords(labels))} are not shown: you need ${needs}.`),
        ...(alerts.length > 0 ? [`Some alerts are not shown: you need ${listWords(alerts)}.`] : []),
    ];
}

/** How far back the sources that are shown go. */
export function reach(sources: readonly TimelineSource[]): string {
    // Of the failed logins the server does not say it.
    const shown = sources.filter((s) => s.shown && s.source !== "failed_logins");
    const known = shown.flatMap((s) => (s.since_us ? [`${inWords(s)} ${dayjs(s.since_us / 1000).format("D MMM YYYY")}`] : []));
    const nothing = shown.filter((s) => !s.since_us).map(inWords);
    const kinds = (of: "not_collected" | "limited") => shown.flatMap((s) => s[of]?.map((k) => KIND_LABEL[k] ?? k) ?? []).join(", ");
    const [notCollected, limited] = [kinds("not_collected"), kinds("limited")];
    return [
        known.length > 0 && `Goes back to: ${known.join(", ")}.`,
        nothing.length > 0 && `Nothing recorded: ${nothing.join(", ")}.`,
        notCollected && `Changes not collected yet: ${notCollected}.`,
        limited && `${limited}: the host has more than is compared, so some changes are missing.`,
    ]
        .filter(Boolean)
        .join(" ");
}
