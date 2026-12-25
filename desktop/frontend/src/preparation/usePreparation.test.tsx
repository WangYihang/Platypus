import { act, renderHook } from "@testing-library/react";
import { QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { type Host, type Preparation, getPreparation, retryPreparation } from "@/lib/api";
import { newQueryClient } from "@/lib/queries/client";

import { plugin, preparation, round } from "./testing";
import { usePhase } from "./usePhase";
import { usePreparation, useRetryPreparation } from "./usePreparation";

vi.mock("@/lib/api", () => ({ getPreparation: vi.fn(), retryPreparation: vi.fn(() => Promise.resolve()) }));

const says = (p: Preparation) => vi.mocked(getPreparation).mockResolvedValue(p);
const wait = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));
const asked = () => vi.mocked(getPreparation).mock.calls.length;
const preparing = { kind: "first", state: "running", total: 31, done: 1, failed: 0 } as const;
const host = (id: string, over: Partial<Host> = {}) => ({ id, project_id: "p1", ...over }) as Host;

beforeEach(() => {
    vi.useFakeTimers();
    vi.mocked(getPreparation).mockReset();
});
afterEach(() => vi.useRealTimers());

function hook<P, R>(use: (props: P) => R, initialProps: P) {
    const client = newQueryClient();
    return renderHook(use, {
        initialProps,
        wrapper: ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
    });
}

describe("usePreparation", () => {
    it("asks nothing of a host that is ready", async () => {
        hook(usePreparation, host("h1"));
        await wait(5000);
        expect(asked()).toBe(0);
    });

    it("reads once a second what changed, until the end", async () => {
        says(preparation({ next: 3, plugins: [plugin("a")] }));
        const { result, rerender } = hook(usePreparation, host("h2", { preparing }));
        await wait(0);
        await wait(1000);
        expect(getPreparation).toHaveBeenLastCalledWith("p1", "h2", 3);
        says(preparation({ state: "done", next: 5, plugins: [plugin("b")] }));
        rerender(host("h2")); // the row of the host was faster
        await wait(1100);
        expect(result.current.data?.plugins).toHaveLength(2);
        const n = asked();
        await wait(5000);
        expect(asked()).toBe(n);
    });

    it("goes on asking after a retry, until the server has begun", async () => {
        says(preparation({ state: "failed" }));
        const failed = host("h3", { preparing: { ...preparing, state: "failed" } });
        const { result } = hook((h: Host) => ({ p: usePreparation(h), retry: useRetryPreparation("p1", "h3") }), failed);
        await wait(3000);
        expect(asked()).toBe(1);
        act(() => result.current.retry.mutate());
        await wait(2000);
        expect(retryPreparation).toHaveBeenCalledWith("p1", "h3");
        expect(asked()).toBeGreaterThan(2);
        says(preparation({ state: "done" }));
        await wait(10_000);
        const n = asked();
        await wait(5000);
        expect(asked()).toBe(n);
    });
});

describe("usePhase", () => {
    const running = (elapsed_ms: number) => preparation({ round: round({ elapsed_ms }) });
    const done = preparation({ state: "done" });

    it("shows nothing for a host that is ready within a second", async () => {
        const { result, rerender } = hook(usePhase, running(200) as Preparation | undefined);
        await wait(700);
        expect(result.current).toBeUndefined();
        rerender(done);
        await wait(10_000);
        expect(result.current).toBeUndefined();
    });

    it("shows a longer one, and for a moment that it is ready", async () => {
        const { result, rerender } = hook(usePhase, running(200) as Preparation | undefined);
        await wait(800);
        expect(result.current).toBe("running");
        rerender(done);
        expect(result.current).toBe("ready");
        await wait(4900);
        expect(result.current).toBe("ready");
        await wait(200);
        expect(result.current).toBeUndefined();
    });

    it("keeps a failure", () => {
        expect(hook(usePhase, preparation({ state: "failed" }) as Preparation | undefined).result.current).toBe("failed");
    });
});
