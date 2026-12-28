import type { Terminal } from "@xterm/xterm";
import { create } from "zustand";

/** The keys that hold for the next one, as on a keyboard they are held down. */
export type Held = "ctrl" | "alt" | "shift";

interface TouchKeys {
    held: Record<Held, boolean>;
    toggle: (key: Held) => void;
    letGo: () => void;
}

const NONE = { ctrl: false, alt: false, shift: false };

export const useTouchKeys = create<TouchKeys>((set) => ({
    held: NONE,
    toggle: (key) => set(({ held }) => ({ held: { ...held, [key]: !held[key] } })),
    letGo: () => set({ held: NONE }),
}));

/** The open terminals by the ID of their shell. */
export const terminals = new Map<string, Terminal>();

const ARROW = /^\x1b[[O]([A-D])$/; // oxlint-disable-line no-control-regex -- the escape before an arrow
const ONE = /^.$/su;

/** What is sent for a key that was typed while others are held, which it lets go. All
 *  that is not one key, as a pasted text or an answer of the terminal, passes as it is. */
export function withHeld(data: string): string {
    const { held, letGo } = useTouchKeys.getState();
    if (!Object.values(held).includes(true)) return data;
    const arrow = ARROW.exec(data)?.[1];
    if (!arrow && !ONE.test(data)) return data;
    letGo();
    if (arrow) return `\x1b[1;${1 + Number(held.shift) + 2 * Number(held.alt) + 4 * Number(held.ctrl)}${arrow}`;
    const key = held.ctrl ? control(data) : held.shift ? shifted(data) : data;
    return held.alt ? `\x1b${key}` : key;
}

const shifted = (key: string) => (key === "\t" ? "\x1b[Z" : key.toUpperCase());

function control(key: string): string {
    if (key === "?") return "\x7f";
    return /[@-_a-z ]/.test(key) ? String.fromCharCode(key.toUpperCase().charCodeAt(0) & 31) : key;
}

/** Lets the keys type into a terminal, until the returned function is called. send gets
 *  all that is typed there. */
export function connectKeys(id: string, xterm: Terminal, send: (data: string) => void): () => void {
    terminals.set(id, xterm);
    const typed = xterm.onData((data) => send(withHeld(data)));
    // Keyboards that predict words, or write Chinese, give a letter only with its word.
    // After Ctrl it is wanted at once, and begins no word: without the focus the word ends,
    // and xterm drops it.
    const area = xterm.textarea;
    let word = "";
    let dropping = false;
    const composing = ({ data }: CompositionEvent) => {
        const { ctrl, alt } = useTouchKeys.getState().held;
        word = data;
        if (!(ctrl || alt) || !/^[ -~]$/.test(data)) return;
        send(withHeld(data));
        dropping = true;
        area?.blur();
        area?.focus();
        dropping = false;
    };
    // xterm drops a word also when a button takes the focus, and then it was wanted.
    const composed = ({ data }: CompositionEvent) => {
        word = data;
        setTimeout(() => (word = "")); // without a blur xterm sends it by then
    };
    const left = () => {
        if (word && !dropping) send(word);
        word = "";
    };
    area?.addEventListener("compositionupdate", composing);
    area?.addEventListener("compositionend", composed);
    area?.addEventListener("blur", left);
    return () => {
        terminals.delete(id);
        typed.dispose();
        area?.removeEventListener("compositionupdate", composing);
        area?.removeEventListener("compositionend", composed);
        area?.removeEventListener("blur", left);
    };
}
