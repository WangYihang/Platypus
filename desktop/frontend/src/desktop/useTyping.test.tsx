import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import type { Viewer } from "./viewer";
import { useTyping } from "./useTyping";

beforeEach(() => void vi.useFakeTimers());
afterEach(() => void vi.useRealTimers());

const sent: string[] = [];
const desktop = { type: (text: string) => (sent.push(text), 2 * text.length), focus: () => {} } as Viewer;
const viewer: { current: Viewer | null } = { current: desktop };
const long = "0123456789".repeat(20);
const page = () => {
    sent.length = 0;
    viewer.current = desktop;
    return renderHook(() => useTyping(viewer));
};

it("sends a short text at once, and a long one in portions", () => {
    const { result } = page();
    act(() => result.current.type("short"));
    expect([sent, result.current.progress]).toEqual([["short"], undefined]);
    act(() => result.current.type(long));
    expect([sent.length, result.current.progress]).toEqual([2, 0]);
    act(() => void vi.advanceTimersByTime(2_250));
    expect(result.current.progress).toBeCloseTo(0.5);
    act(() => void vi.advanceTimersByTime(3_000));
    expect([sent.slice(1).join(""), result.current.progress]).toEqual([long, undefined]);
});

it.each(["cancel", "end"])("stops between two characters: %s", (how) => {
    const { result } = page();
    act(() => result.current.type(long));
    if (how === "cancel") act(() => result.current.cancel());
    else viewer.current = null;
    act(() => void vi.advanceTimersByTime(10_000));
    expect([sent, result.current.progress]).toEqual([["0123456789"], undefined]);
});
