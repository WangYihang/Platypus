import { expect, it } from "vitest";

import { type KeyEvent, STAYS, captionsAt, captionsOf } from "./keys";

const CTRL = 0xffe3;
const SHIFT = 0xffe1;
const SUPER = 0xffeb;
const ENTER = 0xff0d;

const down = (ms: number, keysym: number, text?: string): KeyEvent => ({ ms, kind: "down", keysym, text });
const up = (ms: number, keysym: number): KeyEvent => ({ ms, kind: "up", keysym });
const typed = (ms: number, text: string) => Array.from(text).map((c, i) => down(ms + i * 100, c.charCodeAt(0), c));
const texts = (events: KeyEvent[]) => captionsOf(events).map(({ text, count }) => (count > 1 ? `${text} ×${count}` : text));

it("joins letters into words, and ends a word at a space and at a pause", () => {
    expect(texts([...typed(0, "ls -la"), ...typed(5000, "pwd")])).toEqual(["ls ", "-la", "pwd"]);
});

it("counts what is repeated", () => {
    expect(texts([down(0, 0xff08, "\b"), down(100, 0xff08, "\b"), down(200, 0xff08, "\b"), down(300, ENTER, "\n"), down(3000, ENTER, "\n")])).toEqual([
        "⌫ ×3", "Enter ⏎", "Enter ⏎",
    ]);
});

it("shows a shortcut as one, and Shift only where it is not in the letter", () => {
    expect(
        texts([
            down(0, SHIFT), down(10, 0x41, "A"), up(20, SHIFT),
            down(30, SHIFT), down(40, CTRL), down(50, 0x74, "t"), up(60, CTRL), up(70, SHIFT),
            down(80, SHIFT), down(90, 0xff51), up(95, SHIFT),
            down(100, 0xffc2),
        ]),
    ).toEqual(["A", "Ctrl+Shift+T", "Shift+←", "F5"]);
});

it("shows a modifier that was pressed alone", () => {
    expect(texts([down(0, SUPER), up(50, SUPER), down(60, SHIFT), up(70, SHIFT), down(80, 0xfe03), down(90, 0x40, "@")])).toEqual(["Super", "@"]);
});

it("shortens a pasted text", () => {
    expect(texts([{ ms: 0, kind: "paste", text: "two\n  lines" }, { ms: 5000, kind: "paste", text: "x".repeat(100) }])).toEqual([
        "two lines", "x".repeat(60) + "…",
    ]);
});

it("shows letters when they were typed, and takes them away again", () => {
    const captions = captionsOf([...typed(1000, "abc"), down(1300, ENTER, "\n")]);
    const at = (ms: number, speed?: number) => captionsAt(captions, ms, speed).map((c) => c.text);
    expect(at(999)).toEqual([]);
    expect(at(1100)).toEqual(["ab"]);
    expect(at(1300)).toEqual(["abc", "Enter ⏎"]);
    expect(at(1200 + STAYS)).toEqual(["Enter ⏎"]);
    expect(at(1300 + STAYS)).toEqual([]);
    // As long for who looks at it, however fast it plays.
    expect(at(1300 + STAYS, 4)).toEqual(["abc", "Enter ⏎"]);
    const [fading] = captionsAt(captions, 1300 + STAYS - 100).slice(-1);
    expect(fading!.opacity).toBeCloseTo(0.2);
});
