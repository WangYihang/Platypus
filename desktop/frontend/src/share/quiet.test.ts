import { Terminal } from "@xterm/xterm";
import { expect, it } from "vitest";

import { screenOf } from "@/terminal/snapshot";

import { keepQuiet } from "./quiet";

const QUESTIONS = [
    "\x1b[c", "\x1b[0c", "\x1b[>c", "\x1b[>0c", "\x1b[=c", "\x1b[5n", "\x1b[6n", "\x1b[?6n", "\x1b[4$p", "\x1b[?25$p", "\x1b[?2026$p",
    "\x1bP$qm\x1b\\", "\x1bP$q q\x1b\\", "\x1b]4;1;?\x07", "\x1b]10;?\x07", "\x1b]11;?\x1b\\", "\x1b]12;?\x07", "\x1b[14t", "\x1b[16t", "\x1b[18t",
];

async function answers(quiet: boolean): Promise<string[]> {
    const term = new Terminal({ allowProposedApi: true });
    if (quiet) keepQuiet(term);
    const said: string[] = [];
    term.onData((data) => said.push(data));
    await new Promise<void>((done) => term.write(QUESTIONS.join("") + "\x1b]10;#ffffff\x07text", done));
    expect(await screenOf(term)).toContain("text");
    return said;
}

it("a guest's terminal answers none of the host's questions", async () => {
    expect((await answers(false)).length).toBeGreaterThan(10); // else this tests nothing
    expect(await answers(true)).toEqual([]);
});
