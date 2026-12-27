import type { Hop } from "../hops";
import type { HostTree } from "../hostTree";
import { isSlow } from "../quality";
import type { Item } from "./items";
import { inNs, type Links } from "./model";

/** The line to a host that carries others takes much longer than it did. */
export interface SlowWay {
    host: string;
    /** How many are connected through it. */
    behind: number;
    /** The time of its whole way, in ns. */
    was: number;
    now: number;
}

/** What is as far away as ever is not told. */
const RISE_NS = 100e6;

/** The slow line that most hosts are behind. */
export function slowWay({ hosts }: Pick<HostTree, "hosts">, hops: ReadonlyMap<string, Hop>, links: Links): SlowWay | undefined {
    const parents = new Map(hosts.map((h) => [h.id, h.parent]));
    const slow = new Map(hosts.flatMap(({ id, link }): [string, SlowWay][] => {
        const first = links.get(id)?.at(-1)?.rtt;
        if (first === undefined || !link?.rtt_ns || !isSlow(hops.get(id)?.ns)) return [];
        const was = inNs(first);
        return link.rtt_ns - was < RISE_NS ? [] : [[id, { host: id, behind: 0, was, now: link.rtt_ns }]];
    }));
    if (slow.size === 0) return undefined;
    for (const { parent } of hosts) for (let id: string | undefined = parent; id; id = parents.get(id)) {
        const way = slow.get(id);
        if (way) way.behind++;
    }
    const [most] = [...slow.values()].sort((a, b) => b.behind - a.behind);
    return most!.behind > 0 ? most : undefined;
}

/** Whether item came after the way was slow, or is that hosts left it for that. */
export const isAfter = (item: Item | undefined, { host }: SlowWay, since: number) =>
    !!item && (item.to >= since || item.changes.some((c) => c.before?.via === host && c.after?.why === "slow"));
