import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { useTableState } from "./useTableState";

// The router draws a new address when it is ready, which can be after the
// table was drawn again: here, when land() is called.
const router = vi.hoisted(() => ({ next: null as URLSearchParams | null, land: () => {} }));
vi.mock("react-router-dom", async () => {
    const { useState } = await import("react");
    return {
        useSearchParams: () => {
            const [params, setParams] = useState(() => new URLSearchParams("host=a&q=web"));
            router.land = () => router.next && setParams(router.next);
            return [params, (next: URLSearchParams) => (router.next = next)];
        },
    };
});

beforeEach(() => void vi.useFakeTimers());
afterEach(() => void vi.useRealTimers());

const FILTERS = ["host"] as const;
const setup = () => renderHook(() => useTableState(FILTERS)).result;
const land = () => act(() => router.land());
const wait = () => act(() => void vi.advanceTimersByTime(1000));

it("clears the search and the filters also when the address comes late", () => {
    const table = setup();
    act(() => table.current.clear());
    wait();
    land();
    expect(table.current).toMatchObject({ text: "", q: "", filters: { host: [] } });
});

it("ends a search that was being typed when it is cleared", () => {
    const table = setup();
    act(() => table.current.setText("web-1"));
    act(() => table.current.clear());
    wait();
    land();
    wait();
    expect(table.current).toMatchObject({ text: "", q: "", filters: { host: [] } });
});

it("keeps a filter set while a search waits for its pause", () => {
    const table = setup();
    act(() => table.current.setText("db"));
    act(() => table.current.setFilter("host", ["b"]));
    wait();
    land();
    expect(table.current).toMatchObject({ text: "db", q: "db", filters: { host: ["b"] } });
});
