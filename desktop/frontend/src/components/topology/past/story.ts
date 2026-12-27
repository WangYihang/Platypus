import type { Item } from "./items";
import { type Change, inNs, type Links } from "./model";

/** What an agent says when its last connection failed. All other reasons are
 *  that there was a better way. */
const FAILED: ReadonlySet<string | undefined> = new Set(["started", "ended", "silent"]);

/** The hosts that are where they are because their connection before failed. */
export const failedIn = (links: Links): Set<string> => new Set([...links].flatMap(([host, list]) => (FAILED.has(list.at(-1)!.why) ? [host] : [])));

/** How slow the way was, in ns, that each host left for a better one. */
export const slownessLeft = (links: Links): Map<string, number> =>
    new Map([...links].flatMap(([host, list]) => {
        const { better } = list.at(-1)!;
        return better ? [[host, inNs(better.was_rtt_ms)] as const] : [];
    }));

/** The entry that says why it is as it is now: the last one or, if that only
 *  tells how hosts came back, the one that tells of the loss. */
export function latestOf(items: readonly Item[]): Item | undefined {
    const last = items.at(-1);
    if (!last || (last.kind !== "back" && last.kind !== "moved")) return last;
    return items.findLast((i) => i.kind === "lost" && last.changes.every((c) => hasLoss(i, c))) ?? withItsHead(items, last);
}

const SOON = 90_000;
/** For what a host behind another one leaves when that one's way is slow. */
const isWith = (head: Change, c: Change) => c.before?.via === head.host && (c.after?.why === "slow" || c.after?.why === "follow");

/** A host whose way had become slow, and those behind it, which left for that too. */
function withItsHead(items: readonly Item[], last: Item): Item {
    const near = items.filter((i) => i.kind === "moved" && last.from - i.to <= SOON);
    const all = near.flatMap((i) => i.changes);
    const head = all.find((c) => c.after?.why === "slow" && all.some((x) => isWith(c, x)) && last.changes.some((x) => x === c || isWith(c, x)));
    if (!head) return last;
    const changes = [head, ...all.filter((c) => isWith(head, c))];
    const at = changes.map((c) => c.at);
    return { ...near.find((i) => i.changes.includes(head))!, head: head.host, changes, from: Math.min(...at), to: Math.max(...at) };
}

const hasLoss = ({ changes }: Item, { host, before }: Change) => before !== undefined && changes.some((x) => x.host === host && x.before === before);
