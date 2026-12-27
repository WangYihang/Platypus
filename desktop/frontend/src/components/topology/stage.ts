import type { Arranged, Line, Point } from "./arrange";
import type { HostTree } from "./hostTree";

/** How long a card, or the view, is on its way. */
export const GLIDE_MS = 500;
/** So long all stay where they were: one sees what broke, or how slow it was, before anything moves. */
export const HOLD_MS = 1000;
/** Then the others make room, and after that the hosts go, all by the end. */
const ROOM_MS = 300;
export const END_MS = 2600;
/** From one host that goes to the next one, at most. */
const STEP_MS = 250;

/** Behind whom each host is. */
export type Parents = ReadonlyMap<string, string>;
export const parentsOf = ({ hosts }: Pick<HostTree, "hosts">): Parents => new Map(hosts.map((h) => [h.id, h.parent]));

export interface Stage {
    /** The hosts that go elsewhere, and when, in ms. */
    goes: ReadonlyMap<string, number>;
    /** The same for the cards that go with them, being behind them. */
    starts: ReadonlyMap<string, number>;
    /** When all others make room, and the view changes. */
    room: number;
    end: number;
}

/** When what moves on the way from one picture to the next. plain: all at once. */
export function stageOf(from: Arranged, to: Arranged, before: Parents, after: Parents, plain: boolean): Stage {
    const old = new Map(from.cards.map((c) => [c.id, c]));
    const going = plain ? [] : to.cards.filter(({ id }) => old.has(id) && before.has(id) && before.get(id) !== after.get(id)).map((c) => c.id);
    if (going.length === 0) return { goes: new Map(), starts: new Map(), room: 0, end: GLIDE_MS };
    const there = new Set(going);
    const leader = (id: string) => {
        let at: string | undefined = id;
        // Two hosts are never behind each other: hostTree and follow see to it.
        while (at && !there.has(at)) at = after.get(at);
        return at || undefined;
    };
    const roomy = to.width !== from.width || to.height !== from.height || to.cards.some((c) => old.has(c.id) && isElsewhere(old.get(c.id)!, c) && !leader(c.id));
    const first = HOLD_MS + (roomy ? ROOM_MS : 0);
    const step = Math.min(STEP_MS, (END_MS - GLIDE_MS - first) / Math.max(1, going.length - 1));
    const goes = new Map(going.map((id, i) => [id, first + i * step]));
    const starts = new Map(to.cards.flatMap(({ id }) => {
        const by = leader(id);
        return by ? [[id, goes.get(by)!] as const] : [];
    }));
    return { goes, starts, room: HOLD_MS, end: first + (going.length - 1) * step + GLIDE_MS };
}

const isElsewhere = (a: Point, b: Point) => a.x !== b.x || a.y !== b.y;

const ease = (x: number) => (x < 0.5 ? 4 * x ** 3 : 1 - (2 - 2 * x) ** 3 / 2);
const mid = (a: Point, b: Point, x: number) => ({ x: a.x + (b.x - a.x) * x, y: a.y + (b.y - a.y) * x });

/** The points of from on the way to those of to. */
function midWay(from: readonly Point[], to: Point[], x: number): Point[] {
    const [a, b] = [from.at(-1), to.at(-1)];
    if (!a || !b) return to;
    // The shorter one waits at its end.
    return Array.from({ length: Math.max(from.length, to.length) }, (_, i) => mid(from[i] ?? a, to[i] ?? b, x));
}

/** The same line, as one that is alone or not. */
function splitAs(alone: boolean, line: Line): Line {
    const isAlone = line.shared.length === 0;
    if (alone === isAlone) return line;
    return alone ? { ...line, shared: [], own: [...line.shared, ...line.own.slice(1)] } : { ...line, shared: line.own.slice(0, -1), own: line.own.slice(-2) };
}

/** The picture ms after the start. What is only in the second one is there at once. */
export function between(from: Arranged, to: Arranged, { goes, starts, room }: Stage, ms: number): Arranged {
    const cards = new Map(from.cards.map((c) => [c.id, c]));
    const lines = new Map(from.lines.map((l) => [l.to, l]));
    const partOf = (id: string) => ease(Math.min(1, Math.max(0, (ms - (starts.get(id) ?? room)) / GLIDE_MS)));
    const here = to.cards.map((c) => ({ id: c.id, ...mid(cards.get(c.id) ?? c, c, partOf(c.id)) }));
    const at = new Map(here.map((c) => [c.id, c]));
    const end = new Map(to.cards.map((c) => [c.id, c]));
    return {
        ...to,
        ...(ms < room && { width: from.width, height: from.height, card: from.card }),
        cards: here,
        // The place at home is empty once its host has gone, and until it is back.
        left: [...from.left.filter((l) => partOf(l.id) <= 0), ...to.left.filter((l) => partOf(l.id) > 0)],
        lines: to.lines.map((l): Line => {
            const old = lines.get(l.to);
            const x = partOf(l.to);
            if (!old || x >= 1) return l;
            if (x <= 0) return old;
            if (goes.has(l.to)) {
                // From the new place in the tree, with its end at the card.
                const [now, then] = [at.get(l.to)!, end.get(l.to)!];
                const last = l.own.at(-1)!;
                return { ...l, own: [...l.own.slice(0, -1), { x: last.x + now.x - then.x, y: last.y + now.y - then.y }] };
            }
            const same = splitAs(l.shared.length === 0, old);
            return { to: l.to, shared: midWay(same.shared, l.shared, x), own: midWay(same.own, l.own, x) };
        }),
    };
}

/** Whether every card is at the same place in both. */
export const samePlaces = (a: Arranged, b: Arranged) => {
    const at = new Map(a.cards.map((c) => [c.id, c]));
    return b.cards.every((c) => !at.has(c.id) || !isElsewhere(at.get(c.id)!, c));
};

/** Whether many of the cards are of other hosts, as where there is only room
 *  for some: between two such pictures nothing can be followed. */
export const isAnother = (a: Arranged, b: Arranged) => {
    const there = new Set(a.cards.map((c) => c.id));
    return b.cards.filter((c) => !there.has(c.id)).length > b.cards.length / 4;
};
