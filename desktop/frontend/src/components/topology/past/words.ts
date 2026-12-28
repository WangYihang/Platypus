import dayjs from "dayjs";

import { language, type T } from "@/i18n";
import { counted, spaced, written } from "@/lib/nouns";
import { formatSeconds } from "@/lib/time";

import { SERVER } from "../hostTree";
import { rttText } from "../quality";
import { type Item, lostWith } from "./items";
import type { SlowWay } from "./slow";
import { type Change, HIDDEN, inNs, isElsewhere, type Link, UNKNOWN } from "./model";
import { NO_NET } from "./parts";

export const clock = (at: number) => dayjs(at).format("HH:mm:ss");
export const day = (t: T, at: number) => dayjs(at).format(t("topology:past.day"));

export interface Told {
    title: string;
    /** The reason, and what can be told besides. */
    more: string[];
}

export interface Speaker {
    t: T;
    /** The name of a host, by id. */
    nameOf: (host: string) => string;
    items: readonly Item[];
    /** They go up to now: who is not back may still come. */
    live?: boolean;
}

/** Chinese has a space between its own and Latin letters, on each side. */
const between = (what: string) => (language() === "zh-CN" && /\w$/.test(what) ? `${spaced(what)} ` : spaced(what));

export const lasting = (t: T, ms: number) => spaced(ms < 1000 ? t("topology:past.instant") : formatSeconds(ms / 1000));
function range(t: T, list: readonly number[]): string {
    // The seconds of half an hour are not worth a range.
    const unit = Math.min(...list) >= 600_000 ? 60_000 : 1;
    const [a, b] = [Math.min(...list), Math.max(...list)].map((ms) => lasting(t, Math.floor(ms / unit) * unit)) as [string, string];
    return a === b ? a : t("topology:past.range", { a, b });
}
const middle = (list: number[]) => list.sort((a, b) => a - b)[list.length >> 1];

const said = (t: T, ...parts: (string | false | undefined)[]) => parts.filter(Boolean).join(t("topology:past.comma"));

const ways = ({ t, nameOf }: Speaker) => ({
    name: (via: string) => between(via === HIDDEN ? t("topology:graph.another") : nameOf(via)),
    was: (via: string) => (via === SERVER ? t("topology:past.wasDirect") : t("topology:past.wasVia", { via: spaced(via === HIDDEN ? t("topology:graph.another") : nameOf(via)) })),
});

/** What several changes had in common, or nothing. */
function common<V>(changes: readonly Change[], of: (c: Change) => V): V | undefined {
    const all = new Set(changes.map(of));
    return all.size === 1 ? of(changes[0]!) : undefined;
}

/** The way that a host took, after who. */
function wayTitle(s: Speaker, who: string, c: Pick<Change, "before" | "after" | "kind">): string {
    const { t } = s;
    const [before, after] = [c.before!.via, c.after!.via];
    const { name, was } = ways(s);
    if (before !== after) {
        return after === SERVER ? t("topology:past.toDirect", { who, was: was(before) }) : t("topology:past.toVia", { who, via: name(after), was: was(before) });
    }
    return after === SERVER ? t("topology:past.sameDirect", { who }) : t("topology:past.sameVia", { who, via: name(after) });
}

function backTitle(s: Speaker, who: string, before: Link | undefined, after: Link | undefined): string {
    const { t } = s;
    if (!after || after.via === UNKNOWN || before?.via === UNKNOWN) return t("topology:past.back", { who });
    return after.via === SERVER ? t("topology:past.backDirect", { who }) : t("topology:past.backVia", { who, via: ways(s).name(after.via) });
}

/** For so long, in ms, a host that lost its connection is not called offline. */
const SOON = 60_000;

/** Whether only the connection failed: the agent ran all the time, and soon had another one. */
const isLinkOnly = ({ before, after, away }: Change) => away < SOON && before?.waits === undefined && (after?.why === "silent" || after?.why === "ended");

/** "gw-01 went offline", or only lost its connection, at the time that c was lost. */
function lostNext(s: Speaker, c: Change): string | undefined {
    if (c.after?.why !== "silent" && c.after?.why !== "ended") return undefined;
    const next = lostWith(s.items, c);
    if (next === undefined) return undefined;
    const own = s.items.flatMap((i) => (i.kind === "lost" ? i.changes : [])).findLast((x) => x.host === next && x.at <= c.at + SOON);
    return s.t(own && isLinkOnly(own) ? "topology:past.lostLink" : "topology:past.lostVia", { host: between(s.nameOf(next)) }).trim();
}

function reason(s: Speaker, c: Change): string {
    const { t } = s;
    const lost = lostNext(s, c);
    const said = c.after?.why ?? "unknown";
    // The host only knows that its connection ended.
    const stopped = c.before?.waits !== undefined && ["ended", "silent", "unknown"].includes(said);
    const why = lost ?? t(`topology:past.why.${stopped ? "server" : said}`);
    return t("topology:past.reason", { why });
}

/** "Latency from 12 ms up to 41 ms". */
function latency(t: T, changes: readonly Change[]): string | undefined {
    // What the agent itself has measured and gone by comes first. The server
    // takes the median of its last three pings, 20 s apart: of a way that has just
    // become slow it does not know yet.
    const known = changes.flatMap(({ before, after }) => {
        if (after?.better) return [[after.better.was_rtt_ms, after.better.rtt_ms] as const];
        return before?.rtt === undefined || after?.rtt === undefined || after.why === "slow" ? [] : [[before.rtt, after.rtt] as const];
    });
    if (known.length === 0) return undefined;
    const [from, to] = [inNs(middle(known.map(([a]) => a))!), inNs(middle(known.map(([, b]) => b))!)];
    const [a, b] = [rttText(from), rttText(to)];
    if (a === b) return undefined;
    // "about <1 ms" would say it twice.
    const about = (ms = "") => spaced(changes.length > 1 && !ms.startsWith("<") ? `${t("topology:past.about")}${ms}` : ms);
    return t(to > from ? "topology:past.slower" : "topology:past.faster", { a: about(a), b: about(b) });
}

/** "The busiest host on the way carried 40 connections, now 12", if that is why. */
function load(t: T, changes: readonly Change[]): string | undefined {
    const known = changes.flatMap(({ after }) => (after?.why === "lighter" && after.better ? [after.better] : []));
    if (known.length === 0) return undefined;
    return t("topology:past.load", { a: written(middle(known.map((b) => b.was_load))!), b: written(middle(known.map((b) => b.load))!) });
}

/** That only a part is told of these hosts. */
export const cutWords = ({ t, nameOf }: Speaker, cut: readonly string[]) =>
    cut.length === 0 ? undefined : t("topology:past.cut", { who: between(cut.length === 1 ? nameOf(cut[0]!) : counted(t, "host", cut.length)) }).trim();

const hosts = (changes: readonly Change[]) => new Set(changes.map((c) => c.host)).size;

/** Those that a loss hit: how many came back soon, and how, and the others. */
function comeback(s: Speaker, changes: readonly Change[]): string[] {
    const { t } = s;
    const soon = changes.filter((c) => c.away < SOON);
    const later = changes.filter((c) => c.away >= SOON && c.away < Infinity);
    const never = changes.filter((c) => c.away === Infinity);
    const moved = Map.groupBy(soon.filter(isElsewhere), (c) => c.after!.via);
    const [via] = moved.keys();
    const all = moved.size === 1 && soon.every(isElsewhere);
    const who = (list: readonly Change[]) => between(counted(t, "host", hosts(list)));
    return [
        soon.length > 0 &&
            said(
                t,
                t("topology:past.soon", { who: who(soon), time: lasting(t, Math.max(1000, ...soon.map((c) => Math.ceil(c.away / 1000) * 1000))) }),
                all && via !== undefined && (via === SERVER ? t("topology:past.nowDirect") : t("topology:past.nowVia", { via: ways(s).name(via) })),
                ...(all || soon[0]!.kind === "stop" ? [] : wentTo(s, moved)),
            ),
        later.length > 0 && t(later.length > 1 ? "topology:past.later" : "topology:past.laterOne", { who: who(later), time: clock(Math.max(...later.map((c) => c.after!.from))) }),
        never.length > 0 && t(s.live ? "topology:past.notYet" : "topology:past.never", { who: who(never) }),
    ].filter((x) => x !== false);
}

/** Where the hosts of an entry went, if that is worth a word for each. */
function wentTo(s: Speaker, moved: ReadonlyMap<string, readonly Change[]>): string[] {
    const { t } = s;
    const who = (list: readonly Change[]) => between(counted(t, "host", hosts(list)));
    if (moved.size > 3) return [t("topology:past.nowBehind", { who: between(counted(t, "host", moved.size)) })];
    return [...moved].map(([via, list]) => (via === SERVER ? t("topology:past.someDirect", { who: who(list) }) : t("topology:past.someVia", { who: who(list), via: ways(s).name(via) })));
}

/** The host whose connection failed, and to whom that was; nothing if it was
 *  gone for longer, or that is not known. */
function lostWay(s: Speaker, c: Change): { host: string; from: string } | undefined {
    const via = c.before!.via;
    if (!isLinkOnly(c) || via === UNKNOWN) return undefined;
    return { host: between(s.nameOf(c.host)), from: between(via === SERVER ? s.t("topology:graph.toServer") : via === HIDDEN ? s.t("topology:graph.another") : s.nameOf(via)) };
}

function lostWords(s: Speaker, { changes, head }: Item): Told {
    const { t } = s;
    const n = hosts(changes);
    const first = changes[0]!;
    const cause = changes.find((c) => c.host === (head ?? first.host))!;
    const way = lostWay(s, cause);
    if (changes.length === 1) {
        const went = isElsewhere(first) && (first.after!.via === SERVER ? t("topology:past.nowDirect") : t("topology:past.nowVia", { via: ways(s).name(first.after!.via) }));
        return {
            title: way ? t("topology:past.lostWay", way) : t("topology:past.lost", { who: between(s.nameOf(first.host)) }),
            more: [first.away < Infinity ? said(t, t("topology:past.lasted", { time: lasting(t, first.away) }), went) : t(s.live ? "topology:past.stillAway" : "topology:past.notBack")],
        };
    }
    if (head === undefined) return { title: t("topology:past.lostTogether", { who: between(counted(t, "host", n)) }), more: comeback(s, changes) };
    return {
        title: way ? t("topology:past.lostWayHead", { ...way, who: between(counted(t, "host", n - 1)) }) : t("topology:past.lostHead", { host: between(s.nameOf(head)), who: between(counted(t, "host", n - 1)) }),
        // Of a host that only lost its connection, the title says it all.
        more: [...comeback(s, changes), ...(cause.after?.why === "started" ? [reason(s, cause)] : [])],
    };
}

/** What happened, in words. */
export const tell = (s: Speaker, item: Item): Told => tidied(told(s, item));

function tidied({ title, more }: Told): Told {
    // A sign of full width has its space within; "<" is a Latin one.
    const tidy = (text: string) => text.trim().replace(/([，（]) /g, "$1").replace(/(\p{Script=Han})</gu, "$1 <");
    return { title: tidy(title), more: more.map(tidy) };
}

function told(s: Speaker, item: Item): Told {
    const { t } = s;
    const { kind, changes, head, net } = item;
    const first = changes[0]!;
    if (net !== undefined) return tellNet(s, item, net);
    const who = between(changes.length === 1 ? s.nameOf(first.host) : counted(t, "host", hosts(changes)));
    if (kind === "lost") return lostWords(s, item);
    if (kind === "stop") return { title: t("topology:past.server", { who }), more: comeback(s, changes) };
    if (kind === "new") return { title: t("topology:past.new", { who }), more: [] };
    const outage = changes.filter((c) => c.away > 0).map((c) => c.away);
    const lead = changes.find((c) => c.host === head);
    const again = returned(s, item);
    if (again) return again;
    const why = lead ? reason(s, lead) : common(changes, (c) => reason(s, c));
    const more = [said(t, why, outage.length > 0 && t("topology:past.broken", { time: range(t, outage) }), load(t, changes), latency(t, changes))].filter(Boolean);
    if (kind === "moved" && head !== undefined) {
        const to = Map.groupBy(changes, (c) => c.after!.via);
        return { title: t("topology:past.movedHead", { host: between(s.nameOf(head)), who: between(counted(t, "host", hosts(changes) - 1)) }), more: [...more, said(t, ...wentTo(s, to))] };
    }
    if (kind === "moved") return { title: wayTitle(s, who, first), more };
    if (head !== undefined) return { title: t("topology:past.backHead", { host: between(s.nameOf(head)), who: between(counted(t, "host", hosts(changes) - 1)) }), more };
    const via = common(changes, (c) => c.after?.via);
    return { title: via === undefined ? t("topology:past.back", { who }) : backTitle(s, who, first.before, first.after), more };
}

/** If a host is back, and others that had left it have returned to it. */
function returned(s: Speaker, { kind, changes, head }: Item): Told | undefined {
    const { t } = s;
    const others = changes.filter((c) => c.kind === "moved");
    const lead = changes.find((c) => c.host === head);
    if (kind !== "back" || !lead || others.length === 0) return undefined;
    return {
        title: t("topology:past.backReturned", { host: between(s.nameOf(lead.host)), who: between(counted(t, "host", hosts(others))) }),
        more: [t("topology:past.broken", { time: lasting(t, lead.away) }), said(t, common(others, (c) => reason(s, c)), latency(t, others))].filter(Boolean),
    };
}

/** What a part of a large network did. */
function tellNet(s: Speaker, item: Item, net: string): Told {
    const { t } = s;
    const { kind, changes } = item;
    const who = between(counted(t, "host", hosts(changes)));
    const what = { lost: () => t("topology:past.lost", { who }), back: () => t("topology:past.back", { who }), moved: () => t("topology:past.moved", { who }), new: () => t("topology:past.new", { who }), stop: () => "" }[kind]();
    const vias = new Set(changes.map((c) => c.after?.via).filter((v) => v !== undefined && v !== SERVER));
    const why = kind === "moved" && common(changes, (c) => reason(s, c));
    const more = kind === "lost" ? comeback(s, changes) : [said(t, why, vias.size > 0 && t("topology:past.nowBehind", { who: between(counted(t, "host", vias.size)) }))].filter(Boolean);
    return { title: t("topology:past.net", { net: net === NO_NET ? t("topology:past.noNet") : net, what: what.trim() }), more };
}

/** One host of an entry that already says the way: only what differs. */
export function tellOne(s: Speaker, c: Change, item: Item): string {
    const { t } = s;
    if (c.kind === "lost" || c.kind === "stop") return c.away < Infinity ? t(c.kind === "stop" ? "topology:past.broken" : "topology:past.lasted", { time: lasting(t, c.away) }) : t("topology:past.notBack");
    if (c.kind === "new") return "";
    const { name } = ways(s);
    const via = c.after!.via;
    const way = item.kind !== "moved" || item.net !== undefined ? (via === SERVER ? t("topology:past.nowDirect") : via !== UNKNOWN && t("topology:past.nowVia", { via: name(via) })) : undefined;
    return said(t, isElsewhere(c) && way, c.away > 0 && t("topology:past.broken", { time: lasting(t, c.away) }), latency(t, [c])) || t("topology:past.sameLatency");
}

/** When, with "about" where only the server's late notice tells it. */
export function when(t: T, { from, to, changes }: Pick<Item, "from" | "to" | "changes">): string {
    const late = changes.some((c) => c.kind === "lost" && c.before?.endedBy === "notice");
    const [a, b] = [clock(from), clock(to)];
    return (late ? t("topology:past.about") : "") + (a === b ? a : `${a} – ${b}`);
}

/** Since when a host is on its way of now, and why it took it; nothing if it has none. */
export function whyNow(s: Speaker, link: Link | undefined, changes: readonly Change[]): Told | undefined {
    if (!link || link.to !== undefined) return undefined;
    const { t } = s;
    const c = changes.findLast((c) => c.after === link) ?? { host: link.host, at: link.from, kind: "back" as const, after: link, away: 0 };
    const was = isElsewhere(c) && ways(s).was(c.before!.via).trim();
    const more = [reason(s, c), was, c.away > 0 && c.away < Infinity && t("topology:past.broken", { time: lasting(t, c.away) }), load(t, [c]), latency(t, [c])];
    const today = Date.now() - link.from < 12 * 3_600_000;
    return tidied({ title: t("topology:past.sinceWay", { time: `${today ? "" : `${day(t, link.from)} `}${clock(link.from)}` }), more: more.filter((x) => typeof x === "string") });
}

/** That the way of a host is slow, and nobody has left it yet. It is a state, and
 *  not among the changes that are counted. */
export function tellSlow({ t, nameOf }: Speaker, { host, behind, was, now }: SlowWay): Told {
    const title = t("topology:past.slowWay", { host: between(nameOf(host)), who: between(counted(t, "host", behind)) });
    return tidied({ title, more: [t("topology:past.slowNow", { a: spaced(rttText(was)!), b: spaced(rttText(now)!) })] });
}
