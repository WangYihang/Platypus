// What the network was at a time, and what changed, out of the links alone
// (docs/design/relay-history.md).
import type { PastLink, TopologyHistory } from "@/lib/api";

import { SERVER } from "../hostTree";
import { correctLate } from "./late";

/** In place of the host between, if the reader may not see it. */
export const HIDDEN = "?";
/** The server did not keep the way of a link from before v2.4.0. */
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
    endedBy?: PastLink["ended_by"];
}

/** By host, its links from the oldest on. */
export type Links = ReadonlyMap<string, readonly Link[]>;

const viaOf = (l: PastLink, known: ReadonlyMap<string, unknown>) =>
    l.way === "direct" ? SERVER : l.way === "unknown" ? UNKNOWN : l.via && known.has(l.via) ? l.via : HIDDEN;

/** The links of the hosts that are known, by host. */
export function linksOf({ links }: Pick<TopologyHistory, "links">, known: ReadonlyMap<string, unknown>): Links {
    const out = new Map<string, Link[]>();
    for (const l of links) {
        if (!known.has(l.host_id)) continue;
        const link: Link = { host: l.host_id, via: viaOf(l, known), from: Date.parse(l.start), to: l.end ? Date.parse(l.end) : undefined, rtt: l.rtt_ms, why: l.why, endedBy: l.ended_by };
        const list = out.get(l.host_id);
        if (list) list.push(link);
        else out.set(l.host_id, [link]);
    }
    correctLate([...out.values()].flat());
    return out;
}

export interface At {
    /** The link then, or the last one: what is offline stays there. */
    link: Link;
    online: boolean;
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
        out.set(host, { link, online: ended === undefined, since: ended ?? link.from });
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

export type Kind = "lost" | "back" | "moved" | "new";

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
    const out: Change[] = [];
    for (const [host, list] of links) {
        for (const [i, after] of [...list, undefined].entries()) {
            const before = list[i - 1];
            const lost = before?.to;
            if (before && lost === undefined) continue;
            const away = !before || lost === undefined ? 0 : after ? after.from - lost : Infinity;
            // A link that replaces another one at once is no outage.
            if (lost !== undefined && away > 0) out.push({ host, at: lost, kind: "lost", before, after, away });
            if (!after) continue;
            const change: Change = { host, at: after.from, kind: before ? "back" : "new", before, after, away };
            if (away === 0 && before) {
                // Of two links that are not known nothing can be said.
                if (before.via === UNKNOWN || after.via === UNKNOWN) continue;
                change.kind = "moved";
            } else if (isElsewhere(change)) change.kind = "moved";
            out.push(change);
        }
    }
    return out.filter((c) => c.at >= from).sort((a, b) => a.at - b.at);
}

/** When something last changed before the time that links are about. */
export function lastBefore(links: Links, from: number): number | undefined {
    let last: number | undefined;
    for (const list of links.values()) {
        for (const { from: start, to } of list) for (const at of [start, to]) if (at !== undefined && at < from && at > (last ?? 0)) last = at;
    }
    return last;
}
