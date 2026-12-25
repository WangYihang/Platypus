import { describe, expect, it } from "vitest";

import { milestone, plugin, preparation } from "./testing";
import { bar, installedSoFar, merge, waitsFor } from "./state";

const LINUX = [milestone("terminal", 2, 1), milestone("files", 9, 2), milestone("system", 30, 10), milestone("services", 58, 8), milestone("security", 100, 10)];

describe("the state of a preparation", () => {
    it("adds what changed to what there was, and forgets rounds that are gone", () => {
        const before = preparation({ plugins: [plugin("a"), plugin("b", { state: "downloading" }), plugin("z", { round: "r0" })] });
        const next = preparation({ percent: 60, plugins: [plugin("b"), plugin("c")] });
        const got = merge(before, next);
        expect(got.plugins.map((p) => [p.plugin_id, p.state])).toEqual([["a", "installed"], ["b", "installed"], ["c", "installed"]]);
        expect(got.percent).toBe(60);
        expect(installedSoFar(got)).toEqual(["a", "b", "c"]);
    });

    it("waits for the plugins of a group only while they may come", () => {
        const p = (over: object, state: "running" | "failed" = "running") => preparation({ state, milestones: [{ ...milestone("files", 9, 2), ...over }] });
        expect(waitsFor(p({ done: 1 }), "files")).toBe(true);
        expect(waitsFor(p({ done: 2 }), "files")).toBe(false);
        expect(waitsFor(p({ done: 1, failed: 1 }), "files")).toBe(false);
        expect(waitsFor(p({ done: 1 }, "failed"), "files")).toBe(false);
        // An upgrade has no milestones: the pages work all the time.
        expect(waitsFor(preparation({ milestones: [] }), "files")).toBe(false);
        expect(waitsFor(undefined, "files")).toBe(false);
    });

    it("keeps the marks apart and fills the bar between them", () => {
        const none = bar(preparation({ percent: 0, milestones: LINUX }));
        expect(none.marks.map((m) => m.place)).toEqual([0, 15, 30, 45, 60, 100]);
        expect(none.marks.map((m) => m.state)).toEqual(["done", "running", "waiting", "waiting", "waiting", "waiting"]);
        expect(none.filled).toBe(0);
        const [terminal, files, ...rest] = LINUX;
        const some = bar(preparation({ percent: 5, milestones: [{ ...terminal!, done: 1 }, { ...files!, done: 1 }, ...rest] }));
        expect(some.filled).toBeCloseTo(15 + 15 * (3 / 7));
        expect(some.marks[1]!.state).toBe("done");
    });

    it("is full at the end and marks what failed", () => {
        const milestones = LINUX.map((m, i) => (i === 4 ? { ...m, done: 9, failed: 1 } : { ...m, done: m.total }));
        const { filled, marks } = bar(preparation({ state: "failed", percent: 97, milestones }));
        expect(filled).toBe(100);
        expect(marks.map((m) => m.state)).toEqual(["done", "done", "done", "done", "done", "failed"]);
        expect(bar(preparation({ percent: 40, milestones: [] }))).toEqual({ filled: 40, marks: [] });
    });
});
