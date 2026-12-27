import { useState } from "react";

import type { News } from "./follow";
import type { Hop } from "./hops";
import { type HostTree, SERVER } from "./hostTree";
import type { Places } from "./places";
import { isSlow } from "./quality";

interface Of {
    tree: Pick<HostTree, "hosts">;
    places: Places;
    news: ReadonlyMap<string, News>;
    hops: ReadonlyMap<string, Hop>;
}

/** The hosts between others and the server whose own line is slow, that come
 *  or go, or that others have just gone to or left. */
export function troubledIn({ tree: { hosts }, places, news, hops }: Of): Set<string> {
    const carriers = new Set(hosts.map((h) => h.parent));
    const out = new Set([...carriers].filter((id) => isSlow(hops.get(id)?.ns) || news.has(id)));
    for (const [id, { kind }] of news) if (kind === "moved") for (const place of places.get(id) ?? []) out.add(place);
    out.delete(SERVER);
    return out;
}

/** The same, and they stay until there are others: the picture then changes anyway. */
export function useTroubled(of: Of): ReadonlySet<string> {
    const now = troubledIn(of);
    const [kept, keep] = useState<ReadonlySet<string>>(now);
    if ([...now].every((id) => kept.has(id))) return kept;
    keep(now);
    return now;
}
