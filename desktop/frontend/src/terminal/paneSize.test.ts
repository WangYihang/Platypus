import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { type Size, tellPaneSize } from "./paneSize";

beforeEach(() => void vi.useFakeTimers());
afterEach(() => void vi.useRealTimers());

function pane(start?: Size) {
    const at = { size: start };
    const told: string[] = [];
    const size = tellPaneSize(() => at.size, ({ cols, rows }) => told.push(`${cols}x${rows}`));
    return { at, told, size };
}

it("tells the real size of a low and narrow pane, at first and when it changes", () => {
    const { at, told, size } = pane({ cols: 150, rows: 7 });
    expect(told).toEqual(["150x7"]);
    at.size = { cols: 38, rows: 7 };
    size.changed();
    vi.advanceTimersByTime(100);
    expect(told).toEqual(["150x7", "38x7"]);
});

it("passes over the sizes on the way to the last one", () => {
    const { at, told, size } = pane({ cols: 150, rows: 30 });
    for (const rows of [7, 1, 12, 20]) {
        at.size = { cols: 9, rows };
        size.changed();
        vi.advanceTimersByTime(50);
    }
    at.size = { cols: 120, rows: 20 };
    size.changed();
    vi.advanceTimersByTime(100);
    expect(told).toEqual(["150x30", "120x20"]);
});

it("does not tell the same size twice", () => {
    const { told, size } = pane({ cols: 80, rows: 24 });
    size.changed();
    vi.advanceTimersByTime(100);
    expect(told).toEqual(["80x24"]);
});

it("starts a hidden pane at 80x24, and keeps what was told while it is hidden", () => {
    const { at, told, size } = pane();
    expect(told).toEqual(["80x24"]);
    at.size = { cols: 100, rows: 8 };
    size.changed();
    vi.advanceTimersByTime(100);
    at.size = undefined;
    size.changed();
    vi.advanceTimersByTime(100);
    expect(told).toEqual(["80x24", "100x8"]);
});

it("tells nothing after it was stopped", () => {
    const { at, told, size } = pane({ cols: 80, rows: 24 });
    at.size = { cols: 100, rows: 24 };
    size.changed();
    size.stop();
    vi.advanceTimersByTime(100);
    expect(told).toEqual(["80x24"]);
});
