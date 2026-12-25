import { decompress } from "fzstd";

import { t } from "@/i18n";
import type { KeyEvent } from "@/playback/keys";

// Reads what internal/desktoprec writes: see its format.go.

const HEAD = 16;
const FOOTER = 12;
const SEEK = 1;
const SPARSE = 2;
const GAP = 4;
/** Holds the index of about ten hours. */
const TAIL = 64 << 10;

export interface Block {
    /** Needs no block before it. */
    seek: boolean;
    /** Has only full pictures, as there was too much to record. */
    sparse: boolean;
    /** What came before it could not be written. */
    gap: boolean;
    first: number;
    last: number;
    at: number;
    length: number;
}

/** Where the picture is not complete. */
export interface Stretch {
    first: number;
    last: number;
    why: "thinned" | "gap";
}

export interface Message {
    ms: number;
    data: Uint8Array;
}

/** A part of the file: the last n bytes, or those from one to before another. */
export type Range = { last: number } | { from: number; to: number };
export type Read = (range: Range) => Promise<{ bytes: Uint8Array; size: number }>;

const viewOf = (b: Uint8Array) => new DataView(b.buffer, b.byteOffset, b.byteLength);

export class DesktopRecording {
    private readonly kept = new Map<number, Promise<Message[]>>();

    private constructor(
        private readonly read: Read,
        readonly width: number,
        readonly height: number,
        readonly blocks: Block[],
    ) {}

    static async open(read: Read): Promise<DesktopRecording> {
        const { bytes: tail, size } = await read({ last: TAIL });
        const footer = viewOf(tail.subarray(-FOOTER));
        if (tail.length < FOOTER || new TextDecoder().decode(tail.subarray(-FOOTER, -FOOTER + 4)) !== "PDRX") {
            throw new Error(t("recordings:playback.broken"));
        }
        const line = footer.getUint32(4, true);
        const count = footer.getUint32(8, true);
        const start = size - FOOTER - count * HEAD;
        const index = start >= size - tail.length ? tail.subarray(start - size + tail.length) : (await read({ from: start, to: size - FOOTER })).bytes;
        const head = viewOf(index);
        const blocks: Block[] = [];
        let at = line;
        for (let i = 0; i < count; i++) {
            const n = (field: number) => head.getUint32(i * HEAD + field, true);
            const kind = index[i * HEAD + 1]!;
            blocks.push({ seek: (kind & SEEK) !== 0, sparse: (kind & SPARSE) !== 0, gap: (kind & GAP) !== 0, first: n(4), last: n(8), at: at + HEAD, length: n(12) });
            at += HEAD + n(12);
        }
        const { width, height } = JSON.parse(new TextDecoder().decode((await read({ from: 0, to: line })).bytes)) as { width: number; height: number };
        return new DesktopRecording(read, width, height, blocks);
    }

    /** The messages of a block. A few blocks are kept. */
    messages(block: number): Promise<Message[]> {
        const kept = this.kept.get(block);
        if (kept) return kept;
        const { at, length } = this.blocks[block]!;
        const loading = this.read({ from: at, to: at + length }).then(({ bytes }) => messagesOf(decompress(bytes)));
        loading.catch(() => this.kept.delete(block));
        this.kept.set(block, loading);
        if (this.kept.size > 3) this.kept.delete(this.kept.keys().next().value!);
        return loading;
    }

    stretches(): Stretch[] {
        const out: Stretch[] = [];
        this.blocks.forEach(({ sparse, gap, first, last }, i) => {
            const before = this.blocks[i - 1]?.last ?? 0;
            if (gap) out.push({ first: before, last: first, why: "gap" });
            if (!sparse) return;
            const open = out.at(-1);
            const until = this.blocks[i + 1]?.first ?? last;
            if (open?.why === "thinned" && open.last >= first) open.last = until;
            else out.push({ first: gap ? first : before, last: until, why: "thinned" });
        });
        return out;
    }

    /** The block from which the picture at a time can be made. */
    startFor(ms: number): number {
        return Math.max(0, this.blocks.findLastIndex((b) => b.seek && b.first <= ms));
    }
}

function messagesOf(plain: Uint8Array): Message[] {
    const view = viewOf(plain);
    const out: Message[] = [];
    for (let at = 0; at < plain.length; ) {
        const length = view.getUint32(at + 4, true);
        out.push({ ms: view.getUint32(at, true), data: plain.subarray(at + 8, at + 8 + length) });
        at += 8 + length;
    }
    return out;
}

/** Where the pointer was, and with which buttons as bits. */
export interface PointerEvent {
    ms: number;
    x: number;
    y: number;
    buttons: number;
}

/** What one person did: who opened the desktop, or a guest from when until when. */
export interface Input {
    name?: string;
    from: number;
    until: number;
    pointer: PointerEvent[];
    keys: KeyEvent[];
}

type Line = [ms: number, who: number, kind: string, ...rest: unknown[]];

const person = (from: number, name?: string): Input => ({ name, from, until: Infinity, pointer: [], keys: [] });

/** Reads the lines of internal/desktoprec/input.go, the owner first. One that a crash cut off is left out. */
export function inputOf(text: string): [Input, ...Input[]] {
    const people: [Input, ...Input[]] = [person(0)];
    const buttons = [0, 0];
    for (const line of text.split("\n")) {
        let event: Line;
        try {
            event = JSON.parse(line) as Line;
        } catch {
            continue;
        }
        const [ms, who, kind, a, b, c] = event;
        if (kind === "begin") {
            people.push(person(ms, a as string));
            buttons[1] = 0;
        }
        const input = who ? people.at(-1)! : people[0];
        switch (kind) {
            case "end":
                input.until = ms;
                break;
            case "buttons":
                buttons[who] = c as number;
                input.pointer.push({ ms, x: a as number, y: b as number, buttons: buttons[who]! });
                break;
            case "move":
                input.pointer.push({ ms, x: a as number, y: b as number, buttons: buttons[who]! });
                break;
            case "down":
                input.keys.push({ ms, kind, keysym: a as number, text: b as string | undefined });
                break;
            case "up":
                input.keys.push({ ms, kind, keysym: a as number });
                break;
            case "paste":
                input.keys.push({ ms, kind, text: typeof a === "string" ? a : t("recordings:playback.longPaste", { count: (a as { bytes: number }).bytes }) });
        }
    }
    return people;
}
