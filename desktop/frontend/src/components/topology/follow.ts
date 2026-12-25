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
}

/** For how long the place that a host has left stays free. */
const KEPT_MS = 60 * 60_000;
/** For how long one sees that something happened. */
export const LIT_MS = 4_000;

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
    const parents = new Map(tree.hosts.map((h) => [h.id, h.parent]));
    const stays = (h: TreeHost) => {
        if (h.link || h.state === "online") return h.parent;
        const last = old.get(h.id);
        return last?.state === "online" ? last.parent : (was.get(h.id) ?? last?.parent ?? SERVER);
    };
    const hosts = tree.hosts.map((h) => {
        const parent = stays(h);
        if (parent === h.parent || !parents.has(parent) || isBehind(parents, parent, h.id)) return h;
        parents.set(h.id, parent);
        return { ...h, parent };
    });

    const changed = !before || hosts.some((h) => old.get(h.id)?.parent !== h.parent) || old.size !== hosts.length;
    const leftAt = new Map(before?.leftAt);
    const places = new Map(before?.places);
    const news = new Map([...(before?.news ?? [])].filter(([, n]) => now - n.at < LIT_MS));
    for (const { id, parent, state } of hosts) {
        const last = old.get(id);
        if (last && last.state !== state && state !== "pending") news.set(id, { kind: state === "online" ? "back" : "lost", at: now });
        else if (last && last.parent !== parent && state === "online") news.set(id, { kind: "moved", at: now });
        // Rooms are given up only when something moves anyway.
        if (!changed) continue;
        // It has not moved: only now one knows where it was.
        if (state !== "online" && last?.state !== "online") {
            places.set(id, [parent]);
            continue;
        }
        if (last && last.parent !== parent) leftAt.set(`${id} ${last.parent}`, now);
        const kept = (places.get(id) ?? []).filter((p) => p === parent || now - (leftAt.get(`${id} ${p}`) ?? 0) < KEPT_MS);
        places.set(id, kept.includes(parent) ? kept : [...kept, parent]);
    }
    return { tree: { ...tree, hosts }, places: changed ? places : before.places, news, leftAt };
}

/** Whether host is behind the other one: it cannot be put behind it too. */
function isBehind(parents: ReadonlyMap<string, string>, host: string, other: string): boolean {
    for (let id: string | undefined = host; id; id = parents.get(id)) if (id === other) return true;
    return false;
}
