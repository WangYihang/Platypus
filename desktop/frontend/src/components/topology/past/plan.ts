import { byName } from "@/lib/byName";
import { hostName } from "@/lib/hostName";
import type { TopologyMachine } from "@/lib/api";

import { type HostTree, SERVER, type TreeHost } from "../hostTree";
import type { Places } from "../places";
import { HIDDEN, type Links, nextOf, type State } from "./model";
import type { Window } from "./spans";

/** From here on a host is a square in the box of its network. */
export const MANY = 60;

/** Behind whom each host was in the window, the first one first: its place
 *  there stays free while it is elsewhere. */
export function placesIn(links: Links, { from, to }: Window): Places {
    return new Map([...links].flatMap(([host, list]) => {
        const inside = list.filter((l, i) => l.from < to && ((l.to ?? Infinity) > from || (list[i + 1]?.from ?? Infinity) > from));
        return inside.length === 0 ? [] : [[host, [...new Set(inside.map(nextOf))]] as const];
    }));
}

/** The next host of each. Two that are behind each other, which the clocks of
 *  two servers can make of a change, are not drawn so. */
function parentsIn(state: State): Map<string, string> {
    const parents = new Map<string, string>();
    for (const [id, { link }] of state) {
        const next = nextOf(link);
        let up: string | undefined = state.has(next) ? next : SERVER;
        while (up && up !== id) up = parents.get(up);
        parents.set(id, up === id || !state.has(next) ? SERVER : next);
    }
    return parents;
}

/** The topology of the past. sinceText: since when a host is offline. */
export function treeAt(state: State, machines: ReadonlyMap<string, TopologyMachine>, sinceText: (at: number) => string): HostTree {
    const parents = parentsIn(state);
    const hosts = [...state].flatMap(([id, { link, online, waiting, since }]): TreeHost[] => {
        const machine = machines.get(id);
        if (!machine) return [];
        return [{
            id,
            name: hostName({ ...machine, id }),
            state: online ? "online" : waiting ? "waiting" : "offline",
            machine: { ...machine, online, waiting: !online && waiting, approval_status: "approved" },
            parent: parents.get(id)!,
            ...(online ? { link: { a: parents.get(id)!, b: id, up: true, rtt_ns: link.rtt === undefined ? undefined : Math.max(link.rtt, 0.5) * 1e6, ...(link.via === HIDDEN && { through_another: true }) } } : { since: sinceText(since) }),
        }];
    });
    return { hosts: hosts.sort((a, b) => byName(a.name, b.name) || (a.id < b.id ? -1 : 1)), others: [] };
}
