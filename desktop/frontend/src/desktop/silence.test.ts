import { afterEach, expect, it, vi } from "vitest";

import { watchSilence } from "./silence";

afterEach(() => vi.useRealTimers());

it("tells of a line without messages until one comes, and keeps its own to itself", () => {
    vi.useFakeTimers();
    const socket = new EventTarget();
    const [told, pictures]: [boolean[], unknown[]] = [[], []];
    watchSilence(socket as WebSocket, (silent) => told.push(silent));
    socket.addEventListener("message", (e) => pictures.push((e as MessageEvent).data));
    const comes = (data: unknown) => socket.dispatchEvent(new MessageEvent("message", { data }));
    comes("a picture".length);
    vi.advanceTimersByTime(60_000); // an older server
    for (let i = 0; i < 4; i++) {
        vi.advanceTimersByTime(5_000);
        comes("alive");
    }
    expect(told).toEqual([]);
    vi.advanceTimersByTime(14_000);
    expect(told).toEqual([true]);
    comes(new ArrayBuffer(1));
    expect(told).toEqual([true, false]);
    socket.dispatchEvent(new Event("close"));
    vi.advanceTimersByTime(60_000);
    expect(told).toEqual([true, false]);
    expect(pictures).toHaveLength(2);
});
