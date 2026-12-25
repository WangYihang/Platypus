// What the keys of a recording look like while it plays, as in KeyCastr:
// letters are joined into words, shortcuts stand alone, repeats are counted.

import { countUntil } from "./search";

/** A key that went down or up, one with its modifiers by name, or a text that was pasted. */
export type KeyEvent =
    | { ms: number; kind: "down"; keysym: number; text?: string }
    | { ms: number; kind: "up"; keysym: number }
    | { ms: number; kind: "press"; name: string }
    | { ms: number; kind: "paste"; text: string };

export interface Caption {
    kind: "word" | "key" | "paste";
    text: string;
    /** How often in a row. */
    count: number;
    from: number;
    /** When its last key went down. */
    last: number;
    /** The words as they grew, to show no letter before it was typed. */
    grown?: { ms: number; length: number }[];
}

/** How long a caption stays after its last key, in ms of the viewer. */
export const STAYS = 2000;
/** The end of that, in which it fades. */
export const FADES = 500;
/** A longer pause begins a new word. */
const PAUSE = 1000;
const LONGEST_WORD = 40;
const LONGEST_PASTE = 60;
const SHOWN = 5;

const RETURN = 0xff0d;
const BACKSPACE = 0xff08;

const NAMES: Record<number, string> = {
    0xff51: "←", 0xff52: "↑", 0xff53: "→", 0xff54: "↓", [BACKSPACE]: "⌫",
    // i18n-ignore: the names on the keys
    0xff09: "Tab ⇥", 0xfe20: "Shift+Tab ⇤", [RETURN]: "Enter ⏎", 0xff8d: "Enter ⏎", 0xff1b: "Esc", 0x20: "Space",
    // i18n-ignore: the names on the keys
    0xffff: "Del ⌦", 0xff63: "Ins", 0xff50: "Home", 0xff57: "End", 0xff55: "PgUp", 0xff56: "PgDn", 0xff67: "Menu",
    // i18n-ignore: the names on the keys
    0xff61: "PrtSc", 0xff13: "Pause", 0xffe5: "Caps Lock", 0xff7f: "Num Lock",
};
/** In the order in which a shortcut has them. */
const MODIFIERS: [string, number[]][] = [
    ["Ctrl", [0xffe3, 0xffe4]], // i18n-ignore: a key
    ["Alt", [0xffe9, 0xffea, 0xffe7, 0xffe8]],
    ["Shift", [0xffe1, 0xffe2]], // i18n-ignore: a key
    ["Super", [0xffeb, 0xffec]],
];
const MODIFIER_KEYS = new Map(MODIFIERS.flatMap(([name, keys]) => keys.map((key) => [key, name] as const)));
const ALT_GR = new Set([0xfe03, 0xff7e]);

const F1 = 0xffbe;

/** The name of a key that writes no text. */
export function nameOf(keysym: number, text?: string): string {
    if (NAMES[keysym]) return NAMES[keysym];
    if (keysym >= F1 && keysym < F1 + 24) return `F${keysym - F1 + 1}`;
    return text?.toUpperCase() ?? `#${keysym.toString(16)}`;
}

/** Adds to the last caption what belongs to it, or begins one. */
function add(captions: Caption[], kind: Caption["kind"], text: string, ms: number) {
    const before = captions.at(-1);
    const near = before?.kind === kind && ms - before.last <= PAUSE;
    if (near && kind === "word" && !before.text.endsWith(" ") && before.text.length < LONGEST_WORD) {
        before.text += text;
        before.last = ms;
        before.grown!.push({ ms, length: before.text.length });
    } else if (near && kind === "key" && before.text === text) {
        before.count++;
        before.last = ms;
    } else {
        captions.push({ kind, text, count: 1, from: ms, last: ms, ...(kind === "word" && { grown: [{ ms, length: text.length }] }) });
    }
}

function shortened(text: string): string {
    const chars = Array.from(text.replace(/\s+/g, " ").trim());
    return chars.length > LONGEST_PASTE ? chars.slice(0, LONGEST_PASTE).join("") + "…" : chars.join("");
}

/** The modifiers that are down, and whether each was used with another key. */
class Modifiers {
    private readonly held = new Map<string, boolean>();

    /** Whether it was pressed alone, which does something only when it is let go. */
    change(name: string, down: boolean): boolean {
        const alone = !down && this.held.get(name) === false && name !== "Shift";
        if (!down) this.held.delete(name);
        else if (!this.held.has(name)) this.held.set(name, false);
        return alone;
    }

    use(): string[] {
        const names = MODIFIERS.map(([name]) => name).filter((name) => this.held.has(name));
        for (const name of names) this.held.set(name, true);
        return names;
    }
}

/** The captions of a whole recording, in the order of their beginning. */
export function captionsOf(events: Iterable<KeyEvent>): Caption[] {
    const captions: Caption[] = [];
    const modifiers = new Modifiers();
    for (const e of events) {
        if (e.kind === "paste") {
            add(captions, "paste", shortened(e.text), e.ms);
            continue;
        }
        if (e.kind === "press") {
            add(captions, "key", e.name, e.ms);
            continue;
        }
        const modifier = MODIFIER_KEYS.get(e.keysym);
        if (modifier) {
            if (modifiers.change(modifier, e.kind === "down")) add(captions, "key", modifier, e.ms);
            continue;
        }
        if (e.kind === "up" || ALT_GR.has(e.keysym)) continue;
        const text = e.text && e.text >= " " && e.text !== "\x7f" ? e.text : undefined;
        const down = modifiers.use();
        // Shift is in the letter already.
        if (text && down.every((name) => name === "Shift")) add(captions, "word", text, e.ms);
        else add(captions, "key", [...down, nameOf(e.keysym, text)].join("+"), e.ms);
    }
    return captions;
}

export interface Shown {
    id: number;
    kind: Caption["kind"];
    text: string;
    count: number;
    /** From 1 to 0. */
    opacity: number;
}

/** What to show at a time of the recording that plays at a speed. */
export function captionsAt(captions: Caption[], ms: number, speed = 1): Shown[] {
    const shown: Shown[] = [];
    for (let id = countUntil(captions, (c) => c.from, ms) - 1; id >= 0 && shown.length < SHOWN; id--) {
        const { kind, text, count, last, grown } = captions[id]!;
        const left = STAYS - (ms - Math.min(last, ms)) / speed;
        if (left <= 0) break;
        shown.unshift({
            id,
            kind,
            text: grown ? text.slice(0, grown.findLast((step) => step.ms <= ms)?.length) : text,
            count: ms >= last ? count : 1,
            opacity: Math.min(1, left / FADES),
        });
    }
    return shown;
}
