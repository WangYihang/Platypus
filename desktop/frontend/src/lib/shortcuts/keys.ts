import { type ShortcutID, keysOf } from "./list";

export const isMac = /Mac/i.test(navigator.platform);

const CAPS: Readonly<Record<string, string>> = {
    ArrowUp: "↑",
    ArrowDown: "↓",
    ArrowLeft: "←",
    ArrowRight: "→",
    Escape: "Esc", // i18n-ignore: a key
    Delete: "Del", // i18n-ignore: a key
    "-": "−",
    "1-9": "1–9",
    // i18n-ignore: keys
    ...(isMac ? { Mod: "⌘", Ctrl: "⌃", Alt: "⌥" } : { Mod: "Ctrl" }),
};
// i18n-ignore: keys
const ARIA: Readonly<Record<string, string>> = { Mod: isMac ? "Meta" : "Control", Ctrl: "Control" };

/** As it is written on the keys: "Ctrl+K", or "⌘K" on a Mac. */
export const keyLabels = (id: ShortcutID): string[] =>
    keysOf(id).map((keys) => keys.split("+").map((k) => CAPS[k] ?? k).filter(Boolean).join(isMac ? "" : "+") || keys);

/** The first of keyLabels, for a title or a menu. */
export const keyLabel = (id: ShortcutID): string => keyLabels(id)[0] ?? "";

/** For aria-keyshortcuts. */
export const ariaKeys = (id: ShortcutID): string =>
    keysOf(id).map((keys) => keys.split("+").map((k) => ARIA[k] ?? k).join("+")).join(" ");

type KeyPress = Pick<KeyboardEvent, "key" | "code" | "ctrlKey" | "altKey" | "metaKey" | "shiftKey" | "getModifierState">;

/** Whether these are the keys of a shortcut. */
export const pressed = (e: KeyPress, id: ShortcutID): boolean => keysOf(id).some((keys) => fits(e, keys));

function fits(e: KeyPress, keys: string): boolean {
    const [key = "", ...held] = keys === "+" ? ["+"] : keys.split("+").reverse();
    const has = (name: string) => held.includes(name);
    const symbol = /^[^A-Z\d]$/i.test(key);
    // Where a symbol needs Shift or AltGr depends on the layout. AltGr counts as Ctrl and Alt.
    const altGr = symbol && e.getModifierState("AltGraph");
    return (
        (altGr || e.ctrlKey === (has("Ctrl") || (has("Mod") && !isMac))) &&
        (altGr || e.altKey === has("Alt")) &&
        e.metaKey === (has("Mod") && isMac) &&
        (symbol || !e.shiftKey) &&
        isKey(e, key, has("Alt"))
    );
}

function isKey(e: KeyPress, key: string, alt: boolean): boolean {
    // Some layouts have the numbers with Shift.
    if (key === "1-9") return /^Digit[1-9]$/.test(e.code);
    // On a Mac, Option with a letter types another character.
    const typed = alt && isMac ? e.code.replace(/^Key(?=.$)/, "") : e.key;
    return typed.toLowerCase() === (key === "Space" ? " " : key.toLowerCase());
}
