import { SERVER } from "./hostTree";

export interface Point {
    x: number;
    y: number;
}
export interface Size {
    width: number;
    height: number;
}
/** What is put behind another: id behind parent. */
export interface Item {
    id: string;
    parent: string;
    /** It has no card, only the room for one: the host has left it, or may
     *  come (places.ts). */
    room?: { left: string } | "kept";
}

/** A line from a card to the one behind it. */
export interface Line {
    to: string;
    /** From the card in front to where the line of this one alone begins;
     *  empty if it is the only one. */
    shared: Point[];
    own: Point[];
}

export interface Arranged extends Size {
    /** The server first, then each host in front of those behind it. */
    cards: ({ id: string } & Point)[];
    lines: Line[];
    card: Size;
    /** Where a host was before, by its id. */
    left: ({ id: string } & Point)[];
    /** The height of the columns, in cards. */
    rows: number;
}

/** A card, and a narrower one where there is little room, as on a phone. */
const WIDTH = 204;
/** With room for three percentages. */
const USAGE_WIDTH = 216;
export const SMALL_WIDTH = 156;
const NARROW = 480;
/** Of the server's card, and of all if they do not say what is used. */
export const LOW = 56;
const HIGH = 80;

/** Between two cards above each other. */
const ROW_GAP = 14;
/** Between a line down a column and its cards, which is the line of one host, and
 *  between that line and the column before. The number of a line is on its last
 *  corner: there is room for four digits to both sides (label.ts). */
const STUB = 36;
const SMALL_STUB = 24;
/** Where the line down from a host to those behind it begins. */
const SPINE = 12;
/** Below the server; more on a small picture, whose first row is beside the
 *  zoom buttons. */
const SERVER_GAP = 52;
const SMALL_GAP = 66;
/** How much smaller the picture may be for nothing to move. */
const NEARLY = 0.85;

/** The cards in a room. usage: they have room for what a host uses. */
export const cardIn = (room: Size, usage: boolean): Size => ({ width: room.width < NARROW ? SMALL_WIDTH : usage ? USAGE_WIDTH : WIDTH, height: usage ? HIGH : LOW });
/** In the past nothing is known of the usage, and the list is beside it. */
export const PAST_CARD: Size = { width: 160, height: 44 };

/**
 * arrange puts the server at the top and the hosts below it in columns from
 * top to bottom, in the order of items. Those behind another host are below
 * and to the right of it. Of all heights of the columns it takes the one
 * that makes the picture largest in the room there is, or the one of last if
 * that is nearly as good, and not smaller than least: every other height
 * moves nearly every card.
 */
export function arrange(items: readonly Item[], room: Size, card: Size, last?: Pick<Arranged, "rows" | "card">, least = 0): Arranged {
    const behind = behindOf(items);
    const pictureOf = (rows: number) => arrangeIn(items, rows, card, behind);
    let best: Arranged | undefined;
    for (let rows = 1; rows <= Math.max(1, items.length); rows++) {
        const next = pictureOf(rows);
        // The fewest rows that are as good.
        if (!best || scaleOf(next, room) > scaleOf(best, room) + 0.001) best = next;
        // From here on it only grows taller.
        else if (next.height > next.width && next.height > best.height * 2) break;
    }
    if (last && last.rows !== best!.rows && last.card.width === card.width && last.card.height === card.height) {
        const same = pictureOf(last.rows);
        if (scaleOf(same, room) >= Math.max(least, scaleOf(best!, room) * NEARLY)) return same;
    }
    return best!;
}

function behindOf(items: readonly Item[]): Map<string, string[]> {
    const behind = new Map<string, string[]>();
    for (const { id, parent } of items) {
        const known = behind.get(parent);
        if (known) known.push(id);
        else behind.set(parent, [id]);
    }
    return behind;
}

/** arrange in columns of a given height. */
export const arrangeIn = (items: readonly Item[], rows: number, card: Size, behind: ReadonlyMap<string, string[]> = behindOf(items)): Arranged =>
    withoutRooms(withRows(behind, rows, card), items, rows);

/** The rooms without a card are no cards, and no line goes there. */
function withoutRooms(all: Drawn, items: readonly Item[], rows: number): Arranged {
    const rooms = new Map(items.flatMap(({ id, room }) => (room ? [[id, room] as const] : [])));
    if (rooms.size === 0) return { ...all, rows, left: [] };
    const left = all.cards.flatMap(({ id, x, y }) => {
        const room = rooms.get(id);
        return typeof room === "object" ? [{ id: room.left, x, y }] : [];
    });
    return { ...all, rows, left, cards: all.cards.filter((c) => !rooms.has(c.id)), lines: all.lines.filter((l) => !rooms.has(l.to)) };
}

type Drawn = Omit<Arranged, "left" | "rows">;

const stubOf = (card: Size) => (card.width === SMALL_WIDTH ? SMALL_STUB : STUB);

/** By how much a picture has to be made smaller to fit; never larger. */
export const scaleOf = (picture: Size, room: Size) => Math.min(1, room.width / picture.width, room.height / picture.height);

interface Block extends Size {
    id: string;
    cards: Arranged["cards"];
    lines: Line[];
}

function withRows(behind: ReadonlyMap<string, string[]>, rows: number, card: Size): Drawn {
    const columns = inColumns(blocksOf(behind, SERVER, rows, card), rows, card);
    const gap = card.width === SMALL_WIDTH ? SMALL_GAP : SERVER_GAP;
    const top = LOW + gap;
    const bus = LOW + SERVER_GAP / 2;
    // In a single row the lines come from above, else from the side.
    const single = columns.every((c) => c.length === 1);
    const cards: Arranged["cards"] = [];
    const lines: Line[] = [];
    const starts: ((from: number) => void)[] = [];
    let x = single || card.width === SMALL_WIDTH ? 0 : SPINE;
    let height = LOW;
    const alone = columns.flat().length === 1;
    for (const column of columns) {
        const left = x + (single ? 0 : stubOf(card));
        const spine = x;
        let y = top;
        for (const block of column) {
            const at = { x: left, y };
            put(block, at, cards, lines);
            const to = block.id;
            starts.push((from) => {
                const middle = at.x + card.width / 2;
                const corner = single ? { x: middle, y: bus } : { x: spine, y: at.y + card.height / 2 };
                const way = [{ x: from, y: LOW }, { x: from, y: bus }, ...(single ? [] : [{ x: spine, y: bus }]), corner];
                lines.push(lineTo(to, way, single ? { x: middle, y: at.y } : { x: at.x, y: corner.y }, alone));
            });
            y += block.height + ROW_GAP;
        }
        height = Math.max(height, y - ROW_GAP);
        x = left + Math.max(...column.map((b) => b.width)) + stubOf(card);
    }
    const width = Math.max(card.width, x - stubOf(card));
    for (const start of starts) start(width / 2);
    return { width, height, card, lines, cards: [{ id: SERVER, x: (width - card.width) / 2, y: 0 }, ...cards] };
}

const blocksOf = (behind: ReadonlyMap<string, string[]>, id: string, rows: number, card: Size) =>
    (behind.get(id) ?? []).map((next) => blockOf(behind, next, rows, card));

/** A host and all behind it. */
function blockOf(behind: ReadonlyMap<string, string[]>, id: string, rows: number, card: Size): Block {
    const block: Block = { ...card, id, cards: [{ id, x: 0, y: 0 }], lines: [] };
    const spine = SPINE;
    const stub = stubOf(card);
    const below = card.height + ROW_GAP;
    let x = spine + stub;
    const columns = inColumns(blocksOf(behind, id, rows - 1, card), rows - 1, card);
    const alone = columns.flat().length === 1;
    for (const column of columns) {
        let y = below;
        for (const inner of column) {
            put(inner, { x, y }, block.cards, block.lines);
            const middle = y + card.height / 2;
            const down = x - stub;
            const bus = card.height + ROW_GAP / 2;
            const way = [
                { x: spine, y: card.height },
                ...(down === spine ? [] : [{ x: spine, y: bus }, { x: down, y: bus }]),
                { x: down, y: middle },
            ];
            block.lines.push(lineTo(inner.id, way, { x, y: middle }, alone));
            y += inner.height + ROW_GAP;
        }
        block.height = Math.max(block.height, y - ROW_GAP);
        const width = Math.max(...column.map((b) => b.width));
        block.width = Math.max(block.width, x + width);
        x += width + 2 * stub;
    }
    return block;
}

/** The line along way, whose last point is where it turns to the card. From
 *  there it is its own, or all of it if it is alone. */
function lineTo(to: string, way: Point[], end: Point, alone: boolean): Line {
    return alone ? { to, shared: [], own: [...way, end] } : { to, shared: way, own: [way.at(-1)!, end] };
}

/** Fills one column after the other, each to the height of rows cards. */
function inColumns(blocks: Block[], rows: number, card: Size): Block[][] {
    const most = rows * (card.height + ROW_GAP) - ROW_GAP;
    const columns: Block[][] = [];
    let height = Infinity;
    for (const block of blocks) {
        if (height + ROW_GAP + block.height > most) {
            columns.push([]);
            height = -ROW_GAP;
        }
        columns.at(-1)!.push(block);
        height += ROW_GAP + block.height;
    }
    return columns;
}

function put(block: Block, by: Point, cards: Arranged["cards"], lines: Line[]) {
    const moved = (p: Point) => ({ x: p.x + by.x, y: p.y + by.y });
    for (const c of block.cards) cards.push({ id: c.id, ...moved(c) });
    for (const l of block.lines) lines.push({ to: l.to, shared: l.shared.map(moved), own: l.own.map(moved) });
}
