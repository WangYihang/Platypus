import { useMemo } from "react";

import type { TopologyHistory, TopologyMachine, TopologySnapshot } from "@/lib/api";
import { hostName } from "@/lib/hostName";

import { itemsOf } from "./items";
import { changesOf, lastBefore, linksOf, nextOf } from "./model";
import { NO_NET } from "./parts";
import { MANY } from "./plan";

/** What a snapshot says of the hosts that there are, by id. */
const machinesIn = (snapshot: TopologySnapshot | undefined) =>
    new Map((snapshot?.machines ?? []).filter((m) => m.approval_status !== "rejected").map((m): [string, TopologyMachine] => [m.host_id, m]));

/** All that follows from an answer of the server, whatever time one looks at. */
export function usePastFacts(snapshot: TopologySnapshot | undefined, history: TopologyHistory | undefined) {
    const machines = useMemo(() => machinesIn(snapshot), [snapshot]);
    return useMemo(() => {
        const from = Date.parse(history?.from ?? "") || 0;
        const links = linksOf(history ?? { links: [] }, machines);
        const netOf = (host: string) => history?.networks[host] ?? NO_NET;
        const large = links.size > MANY;
        const changes = history?.counts ? [] : changesOf(links, from);
        return {
            machines,
            links,
            netOf,
            large,
            changes,
            items: itemsOf(changes, large ? netOf : undefined),
            last: lastBefore(links, from),
            /** Behind whom each host is, or was last. */
            was: new Map([...links].map(([host, list]) => [host, nextOf(list.at(-1))])),
            /** When anything changed, the oldest first. */
            times: [...links.values()].flat().flatMap((l) => (l.to === undefined ? [l.from] : [l.from, l.to])).sort((a, b) => a - b),
            nameOf: (host: string) => hostName({ ...machines.get(host), id: host }),
        };
    }, [machines, history]);
}
export type PastFacts = ReturnType<typeof usePastFacts>;
