import { LIT_MS, type News } from "./follow";
import type { HostTree } from "./hostTree";
import type { Parents } from "./stage";

/** A connection that has just failed. */
export interface Broken {
    /** Nothing happened to the host in front, so it was this connection. */
    first: boolean;
    /** Since when, if it is only shown for a moment. */
    at?: number;
}

export interface Seen {
    tree: Pick<HostTree, "hosts">;
    news: ReadonlyMap<string, News>;
    /** The hosts whose last connection failed; the others left theirs for a better one. */
    failed: ReadonlySet<string>;
    /** Those still drawn at the place they have left, and behind whom. */
    held: Parents;
}

/** Whether the connection of a host failed just now. */
const isHit = ({ news, failed }: Seen, id: string) => {
    const kind = news.get(id)?.kind;
    return kind === "lost" || kind === "back" || (kind === "moved" && failed.has(id));
};

/** The lines that are drawn as broken, by host. */
export function brokenOf(seen: Seen, now = Date.now()): Map<string, Broken> {
    const { tree, news, held } = seen;
    return new Map(tree.hosts.flatMap(({ id, parent, state }): [string, Broken][] => {
        const stays = held.get(id);
        const lit = state === "offline" && now - (news.get(id)?.at ?? 0) < LIT_MS;
        if (!isHit(seen, id) || (stays === undefined && !lit)) return [];
        return [[id, { first: !news.has(stays ?? parent), at: stays === undefined ? news.get(id)!.at : undefined }]];
    }));
}

/** Whether a host that goes elsewhere, as its connection failed or was slow, has
 *  others behind it: theirs was too, and they are soon somewhere else. */
export const waitsForMore = (seen: Seen, wasSlow: (id: string) => boolean = () => false) =>
    seen.tree.hosts.some((h) => !seen.held.has(h.id) && seen.held.has(h.parent) && (isHit(seen, h.parent) || wasSlow(h.parent)));
