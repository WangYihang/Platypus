import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { type ConnectionState, onConnectionStateChange, onNotify } from "@/lib/notify";

import { useLiveQueries } from "./live";

vi.mock("@/lib/notify", async (real) => ({
    ...(await real<typeof import("@/lib/notify")>()),
    onNotify: vi.fn(() => () => {}),
    onConnectionStateChange: vi.fn(() => () => {}),
}));
vi.mock("@/lib/servers", async (real) => ({ ...(await real<typeof import("@/lib/servers")>()), getActiveServerId: () => "s1" }));

afterEach(() => vi.restoreAllMocks());

function live() {
    const ends: (() => void)[] = [];
    const reload = vi.fn(() => new Promise<void>((end) => ends.push(end)));
    const view = renderHook(() => useLiveQueries("changed", "p1", reload), {
        wrapper: ({ children }) => <QueryClientProvider client={new QueryClient()}>{children}</QueryClientProvider>,
    });
    const push = vi.mocked(onNotify).mock.lastCall![1];
    return { reload, push, unmount: view.unmount, end: () => act(async () => ends.shift()!()) };
}

it("asks once more after a round, however many events came during it", async () => {
    const { reload, push, end } = live();
    push({ project_id: "p2" });
    expect(reload).not.toHaveBeenCalled();
    for (let i = 0; i < 5; i++) push({ project_id: "p1" });
    expect(reload).toHaveBeenCalledTimes(1);
    await end();
    expect(reload).toHaveBeenCalledTimes(2);
    await end();
    expect(reload).toHaveBeenCalledTimes(2);
    push({ project_id: "p1" });
    expect(reload).toHaveBeenCalledTimes(3);
});

it("waits while the tab is hidden, and ends with the page", async () => {
    const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true);
    const { reload, push, unmount, end } = live();
    push({ project_id: "p1" });
    push({ project_id: "p1" });
    expect(reload).not.toHaveBeenCalled();
    hidden.mockReturnValue(false);
    document.dispatchEvent(new Event("visibilitychange"));
    expect(reload).toHaveBeenCalledTimes(1);
    push({ project_id: "p1" });
    unmount();
    await end();
    expect(reload).toHaveBeenCalledTimes(1);
});

it("reads again when the connection is back, not when it is first there", () => {
    const { reload } = live();
    const turn = vi.mocked(onConnectionStateChange).mock.lastCall![0];
    const to = (...states: ConnectionState[]) => states.forEach((state) => turn("s1", state));
    to("connecting", "errored", "connecting", "connected");
    expect(reload).not.toHaveBeenCalled();
    to("closed", "connecting");
    turn("s2", "connected");
    expect(reload).not.toHaveBeenCalled();
    to("connected");
    expect(reload).toHaveBeenCalledTimes(1);
});
