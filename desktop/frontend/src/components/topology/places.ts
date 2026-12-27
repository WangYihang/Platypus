import type { Item } from "./arrange";
import { SERVER } from "./hostTree";

/** Behind whom each host is or was, its home first. */
export type Places = ReadonlyMap<string, readonly string[]>;

/**
 * withPlaces keeps the home of a host that is elsewhere free, and puts it
 * after those at home where it is, so that no other host moves for it. With
 * the first guest there is room for all that were ever there: the next ones
 * move nobody.
 */
export function withPlaces(hosts: readonly Pick<Item, "id" | "parent">[], places: Places): Item[] {
    const there = new Set([SERVER, ...hosts.map((h) => h.id)]);
    const placesOf = ({ id, parent }: Pick<Item, "id" | "parent">) => {
        const all = (places.get(id) ?? []).filter((p) => there.has(p));
        return all.includes(parent) ? all : [...all, parent];
    };
    const visited = new Set(hosts.flatMap((h) => (placesOf(h)[0] === h.parent ? [] : [h.parent])));
    // Where the card of a host is, or the room for it if it is away: what has
    // left the hosts behind it stays as it was.
    const away = new Map(hosts.flatMap((h) => (placesOf(h)[0] === h.parent ? [] : [[h.id, `${h.id} ${placesOf(h)[0]}`]])));
    const homeOf = (id: string) => away.get(id) ?? id;
    const homes: Item[] = [];
    const guests: Item[] = [];
    for (const { id, parent } of hosts) {
        for (const [i, place] of placesOf({ id, parent }).entries()) {
            const to = i === 0 ? homes : guests;
            if (place === parent) to.push({ id, parent });
            else if (i === 0) to.push({ id: `${id} ${place}`, parent: homeOf(place), room: { left: id } });
            else if (visited.has(place)) to.push({ id: `${id} ${place}`, parent: place, room: "kept" });
        }
    }
    return [...homes, ...guests];
}
