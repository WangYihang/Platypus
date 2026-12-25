import { expect, it } from "vitest";

import { captionsOf } from "./keys";
import { terminalKeys, terminalMarks } from "./terminalKeys";

const texts = (...inputs: string[]) => {
    const lines = ['{"version":2,"width":80,"height":24}', '[0.1, "o", "not typed"]', ...inputs.map((data, i) => JSON.stringify([i / 10, "i", data]))];
    return captionsOf(terminalKeys(lines.join("\n"))).map(({ kind, text, count }) => (kind === "paste" ? `[${text}]` : text) + (count > 1 ? ` ×${count}` : ""));
};

it("shows what was typed into a shell", () => {
    expect(texts("l", "s", " ", "-", "l", "\r", "你好", "\x7f", "\x7f")).toEqual(["ls ", "-l", "Enter ⏎", "你好", "⌫ ×2"]);
});

it("knows the keys that send a sequence", () => {
    expect(texts("\x03", "\x1b[A", "\x1b[A", "\x1bOA", "\x1b[1;5C", "\x1b[3~", "\x1b[15~", "\x1bOP", "\x1b[Z", "\x1b", "\x1bb", "\t")).toEqual([
        "Ctrl+C", "↑ ×3", "Ctrl+→", "Del ⌦", "F5", "F1", "Shift+Tab ⇤", "Esc", "Alt+B", "Tab ⇥",
    ]);
});

it("shows a paste as one, over several events too", () => {
    expect(texts("\x1b[200~first ", "second\x1b[201~\r", "a long line that nobody types at once")).toEqual([
        "[first second]", "Enter ⏎", "[a long line that nobody types at once]",
    ]);
});

it("leaves out what the terminal says by itself", () => {
    expect(texts("\x1b[?1;2c", "\x1b[5;7R", "\x1b[<0;10;5M", "\x1b[M !!", "\x1b[I", "\x1b]11;rgb:0/0/0\x1b\\", "\x1bP1$r0m\x1b\\", "x")).toEqual(["x"]);
});

it("finds where the server could not write, and who types", () => {
    const cast = '{"version":2}\n[0.1, "o", "[9, \\"m\\", "]\n[1.2, "m", "typing: missing here"]\n[2.500000, "m", "missing here: 1 event"]\n[3, "o", "x"]';
    expect(terminalMarks(cast)).toEqual({ gaps: [2.5], typists: [{ seconds: 1.2, name: "missing here" }] });
});

it("is not slowed down by sequences that do not end", () => {
    expect(texts("\x1b]".repeat(200_000))).toEqual(["Alt+] ×200000"]);
});
