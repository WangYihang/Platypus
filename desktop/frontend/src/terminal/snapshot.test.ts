import { Terminal } from "@xterm/xterm";
import { expect, it } from "vitest";

import { screenOf } from "./snapshot";

const terminal = () => new Terminal({ cols: 20, rows: 3, allowProposedApi: true });
const shows = (term: Terminal) => Array.from({ length: term.rows }, (_, y) => term.buffer.active.getLine(term.buffer.active.viewportY + y)?.translateToString(true));

it("draws the screen again, without the lines above it", async () => {
    const term = terminal();
    term.write("secret above\r\none\r\n\x1b[31mtwo\x1b[0m\r\n$ ls");
    const screen = await screenOf(term);
    expect(screen).not.toContain("secret");
    const guest = terminal();
    await new Promise<void>((done) => guest.write(screen, done));
    expect(shows(guest)).toEqual(["one", "two", "$ ls"]);
    expect([guest.buffer.active.cursorX, guest.buffer.active.cursorY]).toEqual([4, 2]);
    expect(guest.buffer.active.getLine(1)?.getCell(0)?.getFgColor()).toBe(1);
});
