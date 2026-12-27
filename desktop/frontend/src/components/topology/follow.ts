import { type Hop, hopsOf } from "./hops";
import { type HostTree, SERVER, type TreeHost } from "./hostTree";
import type { Places } from "./places";

/** What has just happened to a host. */
export interface News {
    kind: "lost" | "back" | "moved";
    at: number;
    /** It stays lit: this is a picture of the past. */
    stays?: boolean;
}

export interface Followed {
    /** The hosts, those offline behind whom they were last. */
    tree: HostTree;
    places: Places;
    news: ReadonlyMap<string, News>;
    /** By host, how long the line to it takes. */
    hops: ReadonlyMap<string, Hop>;
}

/** For how long the place that a host has left stays free. */
const KEPT_MS = 60 * 60_000;
/** For how long one sees that something happened: the time that a host may need
 *  to get to its new place, and then the four seconds of just-now. */
export const LIT_MS = 10_000;

interface Known extends Followed {
    /** When a host left a place, by both ids. */
    leftAt: ReadonlyMap<string, number>;
}

/**
 * follow is the topology after another one: what is offline stays where it
 * was, and what goes elsewhere can come back to its place. was says behind
 * whom a host was last, for those that were offline from the start.
 */
export function follow(tree: HostTree, before: Known | undefined, was: ReadonlyMap<string, string>, now: number): Known {
    const old = new Map(before?.tree.hosts.map((h) => [h.id, h]));
    const hosts = behindTheLast(tree, old, was);
    const news = new Map([...(before?.news ?? [])].filter(([, n]) => now - n.at < LIT_MS));
    for (const host of hosts) {
        const kind = whatHappened(old.get(host.id), host);
        if (kind) news.set(host.id, { kind, at: now });
    }
    // Places are given up only when something moves anyway.
    const same = before && old.size === hosts.length && hosts.every((h) => old.get(h.id)?.parent === h.parent);
    return { tree: { ...tree, hosts }, news, hops: hopsOf({ hosts, at: tree.at }, before?.hops, now), ...(same ? { places: before.places, leftAt: before.leftAt } : placesAfter(hosts, old, before, now)) };
}

type Hosts = ReadonlyMap<string, TreeHost>;

/** The hosts, those offline behind whom they were last. */
function behindTheLast({ hosts }: HostTree, old: Hosts, was: ReadonlyMap<string, string>): TreeHost[] {
    const parents = new Map(hosts.map((h) => [h.id, h.parent]));
    const stays = (h: TreeHost) => {
        if (h.link || h.state === "online") return h.parent;
        const last = old.get(h.id);
        return last?.state === "online" ? last.parent : (was.get(h.id) ?? last?.parent ?? SERVER);
    };
    return hosts.map((h) => {
        const parent = stays(h);
        if (parent === h.parent || !parents.has(parent) || isBehind(parents, parent, h.id)) return h;
        parents.set(h.id, parent);
        return { ...h, parent };
    });
}

function whatHappened(last: TreeHost | undefined, { state, parent }: TreeHost): News["kind"] | undefined {
    if (!last || state === "pending") return undefined;
    // That the server stopped says nothing of a host, nor that it is there again.
    if (state === "waiting") return undefined;
    if (last.state !== state && !(last.state === "waiting" && state === "online")) return state === "online" ? "back" : "lost";
    return last.parent !== parent && state === "online" ? "moved" : undefined;
}

/** The places of each host now that something has moved. */
function placesAfter(hosts: TreeHost[], old: Hosts, before: Known | undefined, now: number): Pick<Known, "places" | "leftAt"> {
    const leftAt = new Map(before?.leftAt);
    const placesOf = ({ id, parent, state }: TreeHost): string[] => {
        const last = old.get(id);
        // It has not moved: only now one knows where it was.
        if (state !== "online" && last?.state !== "online") return [parent];
        if (last && last.parent !== parent) leftAt.set(`${id} ${last.parent}`, now);
        const kept = (before?.places.get(id) ?? []).filter((p) => p === parent || now - (leftAt.get(`${id} ${p}`) ?? 0) < KEPT_MS);
        return kept.includes(parent) ? kept : [...kept, parent];
    };
    return { places: new Map(hosts.map((h) => [h.id, placesOf(h)])), leftAt };
}

/** Whether host is behind the other one: it cannot be put behind it too. */
function isBehind(parents: ReadonlyMap<string, string>, host: string, other: string): boolean {
    for (let id: string | undefined = host; id; id = parents.get(id)) if (id === other) return true;
    return false;
}
