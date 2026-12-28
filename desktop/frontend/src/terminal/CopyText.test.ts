import { Terminal } from "@xterm/xterm";
import { expect, it } from "vitest";

import { textOf } from "./CopyText";

const shown = async (written: string) => {
    const term = new Terminal({ cols: 10, rows: 3, allowProposedApi: true });
    await new Promise<void>((done) => term.write(written, done));
    return textOf(term);
};

it("has the lines above, and what was wrapped as one line", async () => {
    expect(await shown("one\r\ntwo\r\na long line of 中文中文\r\n\r\n$ ")).toBe("one\ntwo\na long line of 中文中文\n\n$\n");
});

it("has only the screen of a full-screen program", async () => {
    expect(await shown("before\r\n\x1b[?1049h\x1b[Hvim\r\n~")).toBe("vim\n~\n");
});
