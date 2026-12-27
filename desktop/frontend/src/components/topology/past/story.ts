import type { Item } from "./items";
import type { Change, Links } from "./model";

/** What an agent says when its last connection failed. All other reasons are
 *  that there was a better way. */
const FAILED: ReadonlySet<string | undefined> = new Set(["started", "ended", "silent"]);

/** The hosts that are where they are because their connection before failed. */
export const failedIn = (links: Links): Set<string> => new Set([...links].flatMap(([host, list]) => (FAILED.has(list.at(-1)!.why) ? [host] : [])));

/** The entry that says why it is as it is now: the last one or, if that only
 *  tells how hosts came back, the one that tells of the loss. */
export function latestOf(items: readonly Item[]): Item | undefined {
    const last = items.at(-1);
    if (!last || (last.kind !== "back" && last.kind !== "moved")) return last;
    return items.findLast((i) => i.kind === "lost" && last.changes.every((c) => hasLoss(i, c))) ?? last;
}

const hasLoss = ({ changes }: Item, { host, before }: Change) => before !== undefined && changes.some((x) => x.host === host && x.before === before);
