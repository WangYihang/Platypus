import { describe, expect, it } from "vitest";

import type { ContainerLogs } from "@/lib/api";

import { LIVE_LINES, MAX_LINES, addTo } from "./containerLog";

const answer = (lines: [string, string][], more: Partial<ContainerLogs> = {}): ContainerLogs => ({
    lines: lines.map(([time, text]) => ({ time, text })), too_large: false, incomplete: false, masked_values: 0, ...more,
});
const many = (n: number, from = 0) => Array.from({ length: n }, (_, i): [string, string] => [`t${from + i}`, `${from + i}`]);

describe("a live log", () => {
    const first = addTo(undefined, answer([["t1", "a"], ["t2", "b"], ["t2", "c"]]));

    it("has the lines of the last moment once, and the late ones of it", () => {
        const next = addTo(first, answer([["t2", "b"], ["t2", "c"], ["t2", "late"], ["t3", "d"]]));
        expect(next.lines.map((l) => l.text)).toEqual(["a", "b", "c", "late", "d"]);
        // A line keeps its number, by which React knows it.
        expect(next.lines.map((l) => l.no)).toEqual([0, 1, 2, 3, 4]);
        expect(next.skipped).toBe(false);
    });

    it("keeps what was read when the log was emptied", () => {
        expect(addTo(first, answer([])).lines).toEqual(first.lines);
        expect(addTo(first, answer([["t9", "new"]]))).toMatchObject({ skipped: false, lines: [{}, { text: "new" }] });
    });

    it("says that lines are missing in between, and goes on saying it", () => {
        const busy = addTo(first, answer(many(LIVE_LINES, 5)));
        expect(busy.skipped).toBe(true);
        expect(addTo(busy, answer([[busy.lines.at(-1)!.time, "x"]])).skipped).toBe(true);
    });

    it("keeps a limited number of lines", () => {
        const full = addTo(undefined, answer(many(MAX_LINES)));
        const next = addTo(full, answer(many(3, MAX_LINES - 1)));
        expect(next.lines).toHaveLength(MAX_LINES);
        expect(next.lines.at(-1)).toMatchObject({ text: String(MAX_LINES + 1), no: MAX_LINES + 1 });
    });
});
