import { afterEach, expect, it, vi } from "vitest";

import { watchSilence } from "./silence";

afterEach(() => vi.useRealTimers());

it("tells of a line without messages until one comes", () => {
    vi.useFakeTimers();
    const told: boolean[] = [];
    const { alive, heard, stop } = watchSilence((silent) => told.push(silent));
    heard();
    vi.advanceTimersByTime(60_000); // an older server
    for (let i = 0; i < 4; i++) {
        vi.advanceTimersByTime(5_000);
        alive();
    }
    expect(told).toEqual([]);
    vi.advanceTimersByTime(14_000);
    expect(told).toEqual([true]);
    heard();
    expect(told).toEqual([true, false]);
    stop();
    vi.advanceTimersByTime(60_000);
    expect(told).toEqual([true, false]);
});
