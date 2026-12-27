import { type Arranged, arrange, arrangeIn, cardIn, type Item, PAST_CARD, scaleOf, type Size } from "./arrange";
import { type HostTree, SERVER, type TreeHost } from "./hostTree";
import { type Places, withPlaces } from "./places";

/** The id of the card that stands for the hosts without one. */
export const MORE = "more";

/** Cards are never made smaller than this to get more of them in: their text
 *  could not be read. */
const SMALLEST = 0.75;
/** A little smaller, if the others then stay where they are while some are away. */
const SMALLEST_KEPT = 0.7;
/** As many as are ever tried. */
const MOST = 200;

export interface Picture {
    arranged: Arranged;
    /** The hosts without a card of their own. */
    rest: TreeHost[];
}

/** What is to stay as it was. */
export interface Before {
    places: Places;
    last?: Arranged;
    /** Hosts between others and the server that have to be seen. */
    first?: ReadonlySet<string>;
}
const NOTHING: Before = { places: new Map() };

/**
 * picture gives every host a card if all of them can be read in the room
 * there is, for that also one without what it uses. If not, those that wait for
 * approval come first, then those in first, then those in high, then those that
 * are offline, the last to go first, then those that others are connected through,
 * each with what it is connected through itself, and one card counts the rest.
 */
export function picture({ hosts }: Pick<HostTree, "hosts">, room: Size, usage: boolean, high: ReadonlySet<string>, { places, last, first: troubled }: Before = NOTHING): Picture {
    if (hosts.length <= MOST) {
        const all = hosts.map(({ id, parent }): Item => ({ id, parent }));
        const kept = withPlaces(all, places);
        const cards = (usage ? [true, false] : [false]).map((with_) => cardIn(room, with_));
        // Without what they use, rather than elsewhere.
        const ways = [...(kept.length > all.length ? cards.map((card) => ({ items: kept, card, least: SMALLEST_KEPT })) : []), ...cards.map((card) => ({ items: all, card, least: SMALLEST }))];
        for (const { items, card, least } of ways) {
            const arranged = arrange(items, room, card, last, least);
            if (scaleOf(arranged, room) >= least || (hosts.length <= 2 && items === all)) return { arranged, rest: [] };
        }
    }
    const of = (state: TreeHost["state"]) => hosts.filter((h) => h.state === state);
    const seen = (h: TreeHost) => Date.parse(h.machine.last_seen_at) || 0;
    const online = of("online");
    const carriers = new Set([...hosts.map((h) => h.parent), ...(troubled ?? [])]);
    const inOrder = [
        ...of("pending"),
        ...online.filter((h) => high.has(h.id)),
        ...of("offline").sort((a, b) => seen(b) - seen(a)),
        ...online.filter((h) => carriers.has(h.id)),
        ...online,
    ];
    const first = withParents([...of("pending"), ...hosts.filter((h) => troubled?.has(h.id)), ...inOrder]);
    // Those in first are not put forward too: they would change places.
    const order = [...new Set(inOrder)];
    const cut = (n: number) => {
        const some = new Set(first.slice(0, n));
        return arrange([...order.filter((h) => some.has(h)), { id: MORE, parent: SERVER }], room, cardIn(room, usage));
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

/**
 * pictureOfPast is the topology at one time of a span, of which places has all
 * the ways. The columns are as high at every time of it, so that a host that
 * keeps its way keeps its place.
 */
export function pictureOfPast({ hosts }: Pick<HostTree, "hosts">, room: Size, places: Places): Picture {
    const ever = [...places].flatMap(([id, all]) => all.map((parent, i): Item => (i === 0 ? { id, parent } : { id: `${id} ${parent}`, parent, room: "kept" })));
    const { rows } = arrange(ever, room, PAST_CARD);
    return { arranged: arrangeIn(withPlaces(hosts, places), rows, PAST_CARD), rest: [] };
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
