import { Terminal } from "@xterm/xterm";
import { describe, expect, it, vi } from "vitest";

import "../worlds/shop/open";

import { newFleet } from "../world/world";
import { Session } from "./session";

/** A session at the terminal that the pages use, without its screen. */
function open(columns = 80) {
    const terminal = new Terminal({ cols: columns, rows: 12, allowProposedApi: true });
    const onEnd = vi.fn();
    const session = new Session(newFleet().find((h) => h.facts.name === "files-01")!, columns, (text) => terminal.write(text), onEnd);
    const lines = async () => {
        await new Promise<void>((done) => terminal.write("", done));
        const { active } = terminal.buffer;
        return Array.from({ length: active.length }, (_, i) => active.getLine(i)!.translateToString(true)).filter(Boolean);
    };
    const type = (...keys: string[]) => keys.forEach((k) => session.input(k));
    const ready = () => vi.waitFor(async () => expect((await lines()).at(-1)).toMatch(/# $|#$/), { interval: 5 });
    return { type, lines, ready, onEnd, terminal };
}

const LEFT = "\x1b[D";
const UP = "\x1b[A";

describe("Session", () => {
    it("edits the line and recalls it", async () => {
        const { type, lines, ready } = open();
        type("ecxo hi", LEFT, LEFT, LEFT, LEFT, "\x7f", "h\r");
        await ready();
        type(UP);
        expect((await lines()).slice(-3)).toEqual(["root@files-01:~# echo hi", "hi", "root@files-01:~# echo hi"]);
    });

    it("completes with Tab and lists the choices at the second", async () => {
        const { type, lines } = open();
        type("ls /srv/b\t", "\t", "\t");
        expect((await lines()).slice(-3)).toEqual(["root@files-01:~# ls /srv/backup/", "README.txt  nightly  old", "root@files-01:~# ls /srv/backup/"]);
    });

    it("breaks a long line and goes back in it", async () => {
        const { type, lines, terminal } = open(20);
        type("echo 0123456789", "\x01", "#");
        expect((await lines()).slice(-2)).toEqual(["root@files-01:~# #ec", "ho 0123456789"]);
        expect(terminal.buffer.active.cursorX).toBe(18);
    });

    it("stops a command with Ctrl+C, and keeps what was typed ahead of the next one", async () => {
        const { type, lines, ready, onEnd } = open();
        type("sleep 100\r", "\x03");
        await ready();
        type("sleep 0\r", "echo next\r");
        await vi.waitFor(async () => expect((await lines()).slice(-2)[0]).toBe("next"), { interval: 5 });
        type("\x04");
        expect(onEnd).toHaveBeenCalledOnce();
    });
});
