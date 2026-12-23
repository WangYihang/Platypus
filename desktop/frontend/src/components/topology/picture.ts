import { type Arranged, arrange, scaleOf, type Size } from "./arrange";
import { type HostTree, SERVER, type TreeHost } from "./hostTree";

/** The id of the card that stands for the hosts without one. */
export const MORE = "more";

/** Cards are never made smaller than this to get more of them in: their text
 *  could not be read. */
const SMALLEST = 0.75;
/** As many as are ever tried. */
const MOST = 200;

export interface Picture {
    arranged: Arranged;
    /** The hosts without a card of their own. */
    rest: TreeHost[];
}

/**
 * picture gives every host a card if all of them can be read in the room
 * there is. If not, those that wait for approval come first, then those in
 * high, then those that are offline, the last to go first, each with what it
 * is connected through, and one card counts the rest.
 */
export function picture({ hosts }: Pick<HostTree, "hosts">, room: Size, usage: boolean, high: ReadonlySet<string>): Picture {
    if (hosts.length <= MOST) {
        const all = arrange(hosts, room, usage);
        if (scaleOf(all, room) >= SMALLEST || hosts.length <= 2) return { arranged: all, rest: [] };
    }
    const of = (state: TreeHost["state"]) => hosts.filter((h) => h.state === state);
    const seen = (h: TreeHost) => Date.parse(h.machine.last_seen_at) || 0;
    const online = of("online");
    const inOrder = [...of("pending"), ...online.filter((h) => high.has(h.id)), ...of("offline").sort((a, b) => seen(b) - seen(a)), ...online.filter((h) => !high.has(h.id))];
    const first = withParents(inOrder);
    const cut = (n: number) => {
        const some = new Set(first.slice(0, n));
        return arrange([...inOrder.filter((h) => some.has(h)), { id: MORE, parent: SERVER }], room, usage);
    };
    let shown = 1;
    let tooMany = Math.min(hosts.length, MOST);
    while (tooMany - shown > 1) {
        const n = (shown + tooMany) >> 1;
        if (scaleOf(cut(n), room) >= SMALLEST) shown = n;
        else tooMany = n;
    }
    return { arranged: cut(shown), rest: first.slice(shown) };
}

/** The same hosts, each after the one it is connected through. */
function withParents(hosts: TreeHost[]): TreeHost[] {
    const byId = new Map(hosts.map((h) => [h.id, h]));
    const out = new Set<TreeHost>();
    const add = (h: TreeHost) => {
        if (out.has(h)) return;
        const parent = byId.get(h.parent);
        if (parent) add(parent);
        out.add(h);
    };
    hosts.forEach(add);
    return [...out];
}
