import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { expect, it } from "vitest";

import { usePagedList } from "./paged";

// A list of three pages with a row each. A read is answered by answer(), so
// that a test decides what happens in between.
function setup() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const reads: string[] = [];
    const waiting: ((fail?: boolean) => void)[] = [];
    const read = (list: string) => (cursor = "1") => {
        reads.push(list + cursor);
        return new Promise<{ items: string[]; next_cursor?: string }>((resolve, reject) => {
            waiting.push((fail) =>
                fail
                    ? reject(new Error("no answer"))
                    : resolve({ items: [list + cursor], next_cursor: cursor === "3" ? undefined : String(Number(cursor) + 1) }),
            );
        });
    };
    const answer = async (fail?: boolean) => {
        await waitFor(() => expect(waiting).not.toHaveLength(0));
        await act(async () => waiting.shift()!(fail));
    };
    const { result, rerender } = renderHook(({ list }) => usePagedList(["rows", list], read(list)), {
        initialProps: { list: "a" },
        wrapper: ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
    });
    const settled = () => waitFor(() => expect([result.current.isFetching, result.current.loadingMore]).toEqual([false, false]));
    const first = async () => {
        await answer();
        await settled();
    };
    const refresh = () => act(async () => void client.invalidateQueries({ queryKey: ["rows"] }));
    const more = () => act(async () => result.current.loadMore());
    return { answer, first, more, reads, refresh, rerender, result, settled, waiting };
}

it("loads the next page also when a refresh comes in between", async () => {
    const { answer, first, more, reads, refresh, result, settled, waiting } = setup();
    await first();
    await more();
    await refresh(); // while page 2 is on its way
    waiting.shift()!();
    await answer();
    expect(result.current.loadingMore).toBe(true);
    await answer();
    await settled();
    expect(result.current.items).toEqual(["a1", "a2"]);
    expect(reads).toEqual(["a1", "a2", "a1", "a2"]);
});

it("lets a refresh end before it loads the next page", async () => {
    const { answer, first, more, reads, refresh, result, settled } = setup();
    await first();
    await more();
    await answer();
    await settled();
    await refresh();
    await more();
    expect(result.current.loadingMore).toBe(true);
    for (let i = 0; i < 3; i++) await answer();
    await settled();
    expect(result.current.items).toEqual(["a1", "a2", "a3"]);
    expect(reads).toEqual(["a1", "a2", "a1", "a2", "a3"]);
});

it("does not ask again for a page that failed", async () => {
    const { answer, first, more, reads, result, settled } = setup();
    await first();
    await more();
    await answer(true);
    await settled();
    expect(reads).toEqual(["a1", "a2"]);
    await more();
    await answer();
    await settled();
    expect(result.current.items).toEqual(["a1", "a2"]);
});

it("does not load more of another list than the one it was asked for", async () => {
    const { answer, first, more, reads, refresh, rerender, result, settled, waiting } = setup();
    await first();
    await refresh();
    await more();
    rerender({ list: "b" });
    await waitFor(() => expect(waiting).toHaveLength(2));
    const refreshed = waiting.shift()!;
    await answer();
    await settled();
    await act(async () => refreshed());
    await settled();
    expect(result.current.items).toEqual(["b1"]);
    expect(reads).toEqual(["a1", "a1", "b1"]);
});
