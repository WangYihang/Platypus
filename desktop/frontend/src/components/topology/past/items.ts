import { type Change, type Kind, nextOf } from "./model";

/** Changes of one kind that belong together. */
export interface Item {
    id: string;
    kind: Kind;
    from: number;
    to: number;
    changes: Change[];
    /** The host that the others were, or are, behind. */
    head?: string;
    /** In a large network: that part of it where all of this was. */
    net?: string;
}

/** From one change to the next one of the same entry, at most, in ms. The
 *  clocks of two servers may differ by a second or two. */
const TOGETHER: Record<Kind, number> = { lost: 3_000, back: 5_000, moved: 90_000, new: 60_000, stop: 60_000 };
/** The same in a large network, where all takes longer. */
const TOGETHER_LARGE = 60_000;

const wayOf = ({ kind, before, after }: Change) => (kind === "moved" ? `${before?.via} ${after?.via} ${before?.waits !== undefined}` : "");

/** A stop lasts until the host is back, if that is soon. */
const endOf = ({ kind, at, before, after }: Change) => (kind === "stop" && after && after.from <= before!.waits! ? after.from : at);

/** The entries of the list, the oldest first. netOf is only for a large
 *  network: the hosts of one of its networks are one entry then. */
export function itemsOf(changes: readonly Change[], netOf?: (host: string) => string): Item[] {
    const open = new Map<string, Item>();
    // A host that goes there again came back in between: that is another entry.
    const moved = new Set<string>();
    const isAgain = ({ id }: Item, c: Change) => c.kind === "moved" && !netOf && moved.has(`${id} ${c.host}`);
    const out: Item[] = [];
    for (const c of changes) {
        const net = c.kind === "stop" ? undefined : netOf?.(c.host);
        const key = [c.kind, net ?? wayOf(c)].join("|");
        const last = open.get(key);
        if (last && !isAgain(last, c) && c.at - last.to <= (net === undefined ? TOGETHER[c.kind] : TOGETHER_LARGE)) {
            last.changes.push(c);
            moved.add(`${last.id} ${c.host}`);
            last.to = Math.max(last.to, endOf(c));
            continue;
        }
        const item: Item = { id: `${key} ${c.at} ${c.host}`, kind: c.kind, from: c.at, to: endOf(c), changes: [c], net };
        open.set(key, item);
        moved.add(`${item.id} ${c.host}`);
        out.push(item);
    }
    for (const item of out) item.head = item.net === undefined ? headOf(item) : undefined;
    return out.sort((a, b) => a.from - b.from);
}

/** The one host that all others of an entry were behind. */
function headOf({ kind, changes }: Item): string | undefined {
    if ((kind !== "lost" && kind !== "back") || changes.length < 2) return undefined;
    const names = new Set(changes.map((c) => c.host));
    const first = changes.filter((c) => !names.has(nextOf(c.before)));
    return first.length === 1 ? first[0]!.host : undefined;
}

/** The host that c was behind, if that one was lost at the same time. */
export function lostWith(items: readonly Item[], c: Change): string | undefined {
    const next = nextOf(c.before);
    const lost = items.find((i) => i.kind === "lost" && i.changes.some((x) => x.host === c.host && x.at === c.before?.to));
    return lost?.changes.some((x) => x.host === next) ? next : undefined;
}
