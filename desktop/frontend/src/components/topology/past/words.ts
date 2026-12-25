import dayjs from "dayjs";

import { language, type T } from "@/i18n";
import { counted, spaced } from "@/lib/nouns";
import { formatSeconds } from "@/lib/time";

import { SERVER } from "../hostTree";
import { rttText } from "../quality";
import { type Item, lostWith } from "./items";
import { type Change, HIDDEN, isElsewhere, type Link, UNKNOWN } from "./model";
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

function reason(s: Speaker, c: Change): string {
    const { t } = s;
    const lost = c.after?.why === "silent" ? lostWith(s.items, c) : undefined;
    const said = c.after?.why ?? "unknown";
    // The host only knows that its connection ended.
    const stopped = c.before?.waits !== undefined && ["ended", "silent", "unknown"].includes(said);
    const why = lost ? t("topology:past.lostVia", { host: between(s.nameOf(lost)) }).trim() : t(`topology:past.why.${stopped ? "server" : said}`);
    return t("topology:past.reason", { why });
}

/** "Latency from 12 ms up to 41 ms". */
function latency(t: T, changes: readonly Change[]): string | undefined {
    const known = changes.filter((c) => c.before?.rtt !== undefined && c.after?.rtt !== undefined);
    if (known.length === 0) return undefined;
    const ns = (link: Link | undefined) => Math.max(link!.rtt!, 0.5) * 1e6;
    const [from, to] = [middle(known.map((c) => ns(c.before)))!, middle(known.map((c) => ns(c.after)))!];
    const [a, b] = [rttText(from), rttText(to)];
    if (a === b) return undefined;
    // "about <1 ms" would say it twice.
    const about = (ms = "") => spaced(changes.length > 1 && !ms.startsWith("<") ? `${t("topology:past.about")}${ms}` : ms);
    return t(to > from ? "topology:past.slower" : "topology:past.faster", { a: about(a), b: about(b) });
}

/** That only a part is told of these hosts. */
export const cutWords = ({ t, nameOf }: Speaker, cut: readonly string[]) =>
    cut.length === 0 ? undefined : t("topology:past.cut", { who: between(cut.length === 1 ? nameOf(cut[0]!) : counted(t, "host", cut.length)) }).trim();

const hosts = (changes: readonly Change[]) => new Set(changes.map((c) => c.host)).size;

/** Those that a loss hit: how many came back soon, and how, and the others. */
function comeback(s: Speaker, changes: readonly Change[]): string[] {
    const { t } = s;
    const soon = changes.filter((c) => c.away < 60_000);
    const later = changes.filter((c) => c.away >= 60_000 && c.away < Infinity);
    const never = changes.filter((c) => c.away === Infinity);
    const via = common(soon.filter(isElsewhere), (c) => c.after!.via);
    const all = soon.every(isElsewhere);
    const who = (list: readonly Change[]) => between(counted(t, "host", hosts(list)));
    return [
        soon.length > 0 &&
            said(
                t,
                t("topology:past.soon", { who: who(soon), time: lasting(t, Math.max(1000, ...soon.map((c) => Math.ceil(c.away / 1000) * 1000))) }),
                all && via !== undefined && (via === SERVER ? t("topology:past.nowDirect") : t("topology:past.nowVia", { via: ways(s).name(via) })),
            ),
        later.length > 0 && t("topology:past.later", { who: who(later), time: clock(Math.max(...later.map((c) => c.after!.from))) }),
        never.length > 0 && t("topology:past.never", { who: who(never) }),
    ].filter((x) => x !== false);
}

function lostWords(s: Speaker, { changes, head }: Item): Told {
    const { t } = s;
    const n = hosts(changes);
    const first = changes[0]!;
    if (changes.length === 1) {
        return { title: t("topology:past.lost", { who: between(s.nameOf(first.host)) }), more: [first.away < Infinity ? t("topology:past.lasted", { time: lasting(t, first.away) }) : t("topology:past.notBack")] };
    }
    if (head === undefined) return { title: t("topology:past.lostTogether", { who: between(counted(t, "host", n)) }), more: comeback(s, changes) };
    return {
        title: t("topology:past.lostHead", { host: between(s.nameOf(head)), who: between(counted(t, "host", n - 1)) }),
        more: comeback(s, changes),
    };
}

/** What happened, in words. */
export function tell(s: Speaker, item: Item): Told {
    const { title, more } = told(s, item);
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
    const why = lead ? reason(s, lead) : common(changes, (c) => reason(s, c));
    const more = [said(t, why, outage.length > 0 && t("topology:past.broken", { time: range(t, outage) }), latency(t, changes))].filter(Boolean);
    if (kind === "moved") return { title: wayTitle(s, who, first), more };
    if (head !== undefined) return { title: t("topology:past.backHead", { host: between(s.nameOf(head)), who: between(counted(t, "host", hosts(changes) - 1)) }), more };
    const via = common(changes, (c) => c.after?.via);
    return { title: via === undefined ? t("topology:past.back", { who }) : backTitle(s, who, first.before, first.after), more };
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
