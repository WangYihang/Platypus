import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/apiError";

import { useDesktop } from "./useDesktop";
import type { Events } from "./viewer";

const { opened, authFetch } = vi.hoisted(() => ({ opened: [] as Events[], authFetch: vi.fn() }));
vi.mock("./vnc", () => ({
    openVNC: (_: unknown, __: unknown, ___: unknown, on: Events) => {
        opened.push(on);
        return Promise.resolve({ close: () => {}, focus: () => {} });
    },
}));
vi.mock("@/lib/auth", async (actual) => ({ ...(await actual<object>()), authFetch }));
vi.mock("@/hosttabs/useKeepWorking", () => ({ useKeepWorking: () => {} }));

const settle = (ms = 0) => act(() => vi.advanceTimersByTimeAsync(ms));

beforeEach(() => {
    vi.useFakeTimers();
    opened.length = 0;
    authFetch.mockReset();
});
afterEach(() => vi.useRealTimers());

async function openOne() {
    const screen = { current: document.createElement("div") };
    const { result } = renderHook(() => useDesktop(screen, "balanced"));
    act(() => void result.current.start({ projectID: "p", agentID: "a", protocol: "vnc", port: "5900", recorded: true }));
    await vi.dynamicImportSettled();
    await settle();
    act(() => opened[0]!.onOpen());
    expect(result.current.state.at).toBe("open");
    return result;
}

it("connects again after a lost connection, and asks for the password", async () => {
    const desktop = await openOne();
    act(() => opened[0]!.onEnd("", true));
    await settle();
    expect(desktop.current.state.at).toBe("away");
    await settle(1_000);
    act(() => opened[1]!.onSignIn(["password"], () => {}));
    expect(desktop.current.state).toMatchObject({ at: "signIn", again: true });
    act(() => opened[1]!.onOpen());
    expect(desktop.current.state.at).toBe("open");
});

it("says why it cannot come back, and stops when the user does not want it", async () => {
    const desktop = await openOne();
    act(() => opened[0]!.onEnd("", true));
    await settle(1_000);
    authFetch.mockRejectedValue(new ApiError(403));
    act(() => opened[1]!.onEnd("", true));
    await settle();
    expect(desktop.current.state).toMatchObject({ at: "idle", message: expect.any(String) as string });

    opened.length = 0;
    const other = await openOne();
    act(() => opened[0]!.onEnd("", true));
    await settle();
    act(() => other.current.stop());
    await settle(60_000);
    expect(opened).toHaveLength(1);
    expect(other.current.state.at).toBe("idle");
});

it("ends when the server ends it", async () => {
    const desktop = await openOne();
    act(() => opened[0]!.onEnd("turned_off", false));
    await settle(60_000);
    expect(desktop.current.state.at).toBe("idle");
    expect(opened).toHaveLength(1);
});
