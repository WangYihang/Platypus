import type { TopologyLinkTraffic } from "@/lib/api";
import { formatBytes } from "@/lib/format";

import { type HostTree, SERVER } from "./hostTree";

/** From here on the way to a host is slow enough to notice in a terminal. */
const SLOW_NS = 200e6;

export const isSlow = (rttNs: number | undefined) => (rttNs ?? 0) >= SLOW_NS;

/** "12 ms", or nothing where it was not measured. */
export function rttText(rttNs: number | undefined): string | undefined {
    if (!rttNs) return undefined;
    return rttNs < 1e6 ? "<1 ms" : `${Math.round(rttNs / 1e6)} ms`;
}

/** How much goes over a host's connection just now. */
export type Traffic = Pick<TopologyLinkTraffic, "to_host" | "from_host">;
export type Busy = "quiet" | "some" | "much" | "most";

/** From how many bytes a second on. A terminal in use stays below the first, a
 *  file transfer is above the second, on a slow line too. */
const SOME = 16 * 1024;
const MUCH = 128 * 1024;
const MOST = 1024 * 1024;
export const FROM = { some: SOME, much: MUCH, most: MOST };

const totalOf = (t: Traffic | undefined) => (t ? t.to_host + t.from_host : 0);

export function busyOf(traffic: Traffic | undefined): Busy {
    const total = totalOf(traffic);
    return total >= MOST ? "most" : total >= MUCH ? "much" : total >= SOME ? "some" : "quiet";
}

/** "9.4 MiB/s", and "312 KiB/s": a card has room for no more. */
export const rateText = (bytesPerSecond: number) => `${formatBytes(bytesPerSecond).replace(/(?<=\d{3})\.\d|\.0(?= )/, "")}/s`;

/** "12.3 MiB/s" in both directions, or nothing for a quiet connection. */
export const trafficText = (traffic: Traffic | undefined) => (busyOf(traffic) === "quiet" ? undefined : rateText(totalOf(traffic)));

/** What goes over the line to each host: also what is for those behind it. */
export function trafficOver({ hosts }: Pick<HostTree, "hosts">, traffic: ReadonlyMap<string, Traffic>): Map<string, Traffic> {
    const parents = new Map(hosts.map((h) => [h.id, h.parent]));
    const out = new Map<string, Traffic>();
    for (const [host, { to_host, from_host }] of traffic) {
        for (let id = host; parents.has(id) && id !== SERVER; id = parents.get(id)!) {
            const all = out.get(id);
            out.set(id, { to_host: (all?.to_host ?? 0) + to_host, from_host: (all?.from_host ?? 0) + from_host });
        }
    }
    return out;
}
