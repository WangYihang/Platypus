import { beforeEach, expect, it } from "vitest";

import { type Held, useTouchKeys, withHeld } from "./touchKeys";

beforeEach(() => useTouchKeys.getState().letGo());

it.each<[string, Held[], string, string]>([
    ["Ctrl+C", ["ctrl"], "c", "\x03"],
    ["Ctrl+[", ["ctrl"], "[", "\x1b"],
    ["Ctrl with a digit", ["ctrl"], "1", "1"],
    ["Alt+B", ["alt"], "b", "\x1bb"],
    ["Ctrl+Alt+D", ["ctrl", "alt"], "d", "\x1b\x04"],
    ["Shift+Tab", ["shift"], "\t", "\x1b[Z"],
    ["Shift+A", ["shift"], "a", "A"],
    ["Ctrl+Left", ["ctrl"], "\x1b[D", "\x1b[1;5D"],
    ["Shift+Up in a full-screen program", ["shift"], "\x1bOA", "\x1b[1;2A"],
])("%s", (_, held, typed, sent) => {
    held.forEach(useTouchKeys.getState().toggle);
    expect(withHeld(typed)).toBe(sent);
    expect(withHeld(typed)).toBe(typed); // they hold for one key
});

it("holds on through what is not a key", () => {
    useTouchKeys.getState().toggle("ctrl");
    expect(withHeld("\x1b[?1;2c")).toBe("\x1b[?1;2c"); // an answer of the terminal
    expect(withHeld("pasted")).toBe("pasted");
    expect(withHeld("c")).toBe("\x03");
});
