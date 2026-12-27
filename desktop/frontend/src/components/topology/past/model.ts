// What the network was at a time, and what changed, out of the links alone
// (docs/design/relay-history.md).
import type { PastLink, TopologyHistory } from "@/lib/api";

import { SERVER } from "../hostTree";
import { correctLate } from "./late";
import { waitForServer } from "./stops";

/** In place of the host between, if the reader may not see it. */
export const HIDDEN = "?";
/** The server did not keep the way of a link from before v2.8.0. */
export const UNKNOWN = "??";

/** One link of a host; times in ms. */
export interface Link {
    host: string;
    /** The next host, SERVER, HIDDEN or UNKNOWN. */
    via: string;
    from: number;
    /** undefined while it is up. */
    to?: number;
    rtt?: number;
    why?: PastLink["why"];
    /** What the agent measured of the way it left, and of this better one. */
    better?: PastLink["better"];
    endedBy?: PastLink["ended_by"];
    /** The server ended it by stopping: until when that is why the host has no
     *  connection. From then on it is offline. */
    waits?: number;
    /** The host had earlier ones in the time, which are not told. */
    cut?: boolean;
}

/** By host, its links from the oldest on. */
export type Links = ReadonlyMap<string, readonly Link[]>;

/** Under a millisecond is stored as 0, which would read as not known. */
export const inNs = (ms: number) => Math.max(ms, 0.5) * 1e6;

const viaOf = (l: PastLink, known: ReadonlyMap<string, unknown>) =>
    l.way === "direct" ? SERVER : l.way === "unknown" ? UNKNOWN : l.via && known.has(l.via) ? l.via : HIDDEN;

/** The links of the hosts that are known, by host. */
export function linksOf({ links, cut = [] }: Pick<TopologyHistory, "links" | "cut">, known: ReadonlyMap<string, unknown>): Links {
    const out = new Map<string, Link[]>();
    for (const l of links) {
        if (!known.has(l.host_id)) continue;
        const link: Link = { host: l.host_id, via: viaOf(l, known), from: Date.parse(l.start), to: l.end ? Date.parse(l.end) : undefined, rtt: l.rtt_ms, why: l.why, better: l.better, endedBy: l.ended_by };
        const list = out.get(l.host_id);
        if (list) list.push(link);
        else out.set(l.host_id, [link]);
    }
    for (const host of cut) for (const first of out.get(host)?.slice(0, 1) ?? []) first.cut = true;
    const all = [...out.values()].flat();
    correctLate(all);
    waitForServer(all);
    return out;
}

export interface At {
    /** The link then, or the last one: what is offline stays there. */
    link: Link;
    online: boolean;
    /** The server had stopped, and the host has not connected again yet. */
    waiting: boolean;
    /** Since when it is so. */
    since: number;
}
/** By host; without those that had not come yet. */
export type State = ReadonlyMap<string, At>;

export function stateAt(links: Links, t: number): State {
    const out = new Map<string, At>();
    for (const [host, list] of links) {
        const link = list.findLast((l) => l.from <= t);
        if (!link) continue;
        const ended = link.to !== undefined && link.to <= t ? link.to : undefined;
        out.set(host, { link, online: ended === undefined, waiting: ended !== undefined && t < (link.waits ?? 0), since: ended ?? link.from });
    }
    return out;
}

/** The host that another one is behind, or SERVER. */
export const nextOf = (link: Link | undefined) => (link && link.via !== HIDDEN && link.via !== UNKNOWN ? link.via : SERVER);

/** A host and those between it and the server, the next one first. */
export function wayOf(state: State, host: string): Set<string> {
    const way = new Set<string>();
    for (let id = host; id !== SERVER && !way.has(id); id = nextOf(state.get(id)?.link)) way.add(id);
    return way;
}

/** stop: the server stopped. It says nothing of the host, which may be well. */
export type Kind = "lost" | "back" | "moved" | "new" | "stop";

/** What happened to one host. */
export interface Change {
    host: string;
    at: number;
    kind: Kind;
    before?: Link;
    after?: Link;
    /** For how long it was offline, in ms; Infinity if it is not known to end. */
    away: number;
}

/** Whether after goes elsewhere than before; not if either is not known. */
export const isElsewhere = ({ before, after }: Change) => !!before && !!after && before.via !== after.via && before.via !== UNKNOWN && after.via !== UNKNOWN;

/** All changes from from on, the oldest first. */
export function changesOf(links: Links, from: number): Change[] {
    const all = [...links.values()].flatMap((list) => [...list, undefined].flatMap((after, i) => between(list[i - 1], after)));
    return all.filter((c) => c.at >= from).sort((a, b) => a.at - b.at);
}

/** The first link that is told of a host. */
const begun = (after: Link): Change[] => (after.cut ? [] : [{ host: after.host, at: after.from, kind: "new", after, away: 0 }]);

/** What happened from one link of a host to its next one. */
function between(before: Link | undefined, after: Link | undefined): Change[] {
    if (!before) return after ? begun(after) : [];
    const { host, to: at } = before;
    if (at === undefined) return [];
    const lost = before.waits === undefined ? "lost" : "stop";
    if (!after) return [{ host, at, kind: lost, before, away: Infinity }];
    const away = after.from - at;
    const back: Change = { host, at: after.from, kind: "back", before, after, away };
    if (isElsewhere(back)) back.kind = "moved";
    // That it is there again soon after a stop, by the same way, goes without saying.
    if (lost === "stop") return [{ ...back, at, kind: lost }, ...(back.kind === "moved" || after.from > before.waits! ? [back] : [])];
    // The moment that a host needs to go over to another way is no outage.
    if (away >= 1000 || (away > 0 && back.kind !== "moved")) return [{ ...back, at, kind: lost }, back];
    // A link that replaces another one at once is no outage. Of two links that
    // are not known nothing can be said.
    return before.via === UNKNOWN || after.via === UNKNOWN ? [] : [{ ...back, kind: "moved" }];
}

/** When something last changed before the time that links are about. */
export function lastBefore(links: Links, from: number): number | undefined {
    let last: number | undefined;
    for (const list of links.values()) {
        for (const { from: start, to } of list) for (const at of [start, to]) if (at !== undefined && at < from && at > (last ?? 0)) last = at;
    }
    return last;
}
