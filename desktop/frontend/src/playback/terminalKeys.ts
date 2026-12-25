import { type KeyEvent, nameOf } from "./keys";

// The keys behind the bytes that a terminal sent to its shell.

// The last byte, or the number before "~", of ESC [ … and ESC O …, as in
// https://invisible-island.net/xterm/ctlseqs/ctlseqs.html#h2-PC-Style-Function-Keys
const LETTERS: Record<string, number> = {
    A: 0xff52, B: 0xff54, C: 0xff53, D: 0xff51, H: 0xff50, F: 0xff57, P: 0xffbe, Q: 0xffbf, R: 0xffc0, S: 0xffc1, Z: 0xfe20,
};
const NUMBERS: Record<string, number> = {
    1: 0xff50, 2: 0xff63, 3: 0xffff, 4: 0xff57, 5: 0xff55, 6: 0xff56, 15: 0xffc2, 17: 0xffc3, 18: 0xffc4, 19: 0xffc5, 20: 0xffc6, 21: 0xffc7, 23: 0xffc8, 24: 0xffc9,
};
const CONTROLS: Record<string, number> = { "\r": 0xff0d, "\n": 0xff0d, "\t": 0xff09, "\x7f": 0xff08, "\b": 0xff08, "\x1b": 0xff1b };

const PASTE_BEGINS = "\x1b[200~";
const PASTE_ENDS = "\x1b[201~";
/** More at once was not typed, also where the shell does not mark a paste. */
const LONGEST_TYPED = 20;

// ESC [ with parameters, ESC O, the answers of the terminal (OSC, DCS), Alt with a key.
// oxlint-disable-next-line no-control-regex
const SEQUENCE = /^\x1b(?:\[M[^]{3}|\[([\x30-\x3f]*)[\x20-\x2f]*([\x40-\x7e])|O([\x40-\x7e])|[\]P][^\x07\x1b]*(?:\x07|\x1b\\)|([^\x1b]))/;

/** Ctrl, Alt and Shift of the second parameter, one more than their bits. */
function modifiers(parameter = "1"): string[] {
    const bits = Number(parameter) - 1;
    // i18n-ignore: the names on the keys
    return [bits & 4 && "Ctrl", bits & 2 && "Alt", bits & 1 && "Shift"].filter((name) => typeof name === "string");
}

export interface Typist {
    seconds: number;
    name: string;
}

const TYPING = "typing: ";

/** The marks that the server puts in a cast (internal/recording/cast.go): the seconds
 *  where something is missing, and who types from when on. Before the first typist it is
 *  who opened the terminal. */
export function terminalMarks(cast: string): { gaps: number[]; typists: Typist[] } {
    const gaps: number[] = [];
    const typists: Typist[] = [];
    for (const [line] of cast.matchAll(/^\[[\d.e+-]+,\s*"m".*$/gm)) {
        const [seconds, , what] = JSON.parse(line) as [number, string, string];
        if (what.startsWith(TYPING)) typists.push({ seconds, name: what.slice(TYPING.length) });
        else gaps.push(seconds);
    }
    return { gaps, typists };
}

/** The keys of the input events of an asciicast, version 2. */
export function terminalKeys(cast: string): KeyEvent[] {
    const events: KeyEvent[] = [];
    let pasted: string | null = null; // may go over several events
    for (const line of cast.split("\n")) {
        if (!/^\[[\d.e+-]+,\s*"i"/.test(line)) continue;
        const [seconds, , data] = JSON.parse(line) as [number, string, string];
        const ms = Math.round(seconds * 1000);
        for (let rest = data; rest; ) {
            if (pasted !== null) {
                const end = rest.indexOf(PASTE_ENDS);
                pasted += end < 0 ? rest : rest.slice(0, end);
                if (end < 0) break;
                events.push({ ms, kind: "paste", text: pasted });
                pasted = null;
                rest = rest.slice(end + PASTE_ENDS.length);
            } else if (rest.startsWith(PASTE_BEGINS)) {
                pasted = "";
                rest = rest.slice(PASTE_BEGINS.length);
            } else {
                rest = rest.slice(next(rest, ms, events));
            }
        }
    }
    return events;
}

/** Adds what the text begins with, and returns its length. */
function next(text: string, ms: number, events: KeyEvent[]): number {
    const sequence = SEQUENCE.exec(text);
    if (sequence) {
        const name = sequenceName(sequence);
        if (name) events.push({ ms, kind: "press", name });
        return sequence[0].length;
    }
    const first = String.fromCodePoint(text.codePointAt(0)!);
    if (CONTROLS[first]) {
        events.push({ ms, kind: "press", name: nameOf(CONTROLS[first]) });
        return 1;
    }
    if (first < " ") {
        events.push({ ms, kind: "press", name: `Ctrl+${String.fromCharCode(first.charCodeAt(0) + 64)}` });
        return 1;
    }
    // oxlint-disable-next-line no-control-regex
    const plain = /^[^\x00-\x1f\x7f]+/.exec(text)![0];
    if (plain.length > LONGEST_TYPED) events.push({ ms, kind: "paste", text: plain });
    else for (const char of plain) events.push({ ms, kind: "down", keysym: 0, text: char });
    return plain.length;
}

/** Nothing for what the terminal says by itself, such as where the mouse is. */
function sequenceName([, parameters = "", final, afterO, withAlt]: RegExpExecArray): string | undefined {
    // i18n-ignore: a key
    if (withAlt) return `Alt+${CONTROLS[withAlt] ? nameOf(CONTROLS[withAlt]) : withAlt.toUpperCase()}`;
    const [number, modifier] = parameters.split(";");
    const keysym = final === "~" ? NUMBERS[number!] : LETTERS[afterO ?? final ?? ""];
    // ESC [ 5 ; 7 R is where the cursor is, and no F3.
    if (!keysym || /[<>?]/.test(parameters) || (final === "R" && number !== "1")) return undefined;
    return [...modifiers(modifier), nameOf(keysym)].join("+");
}
