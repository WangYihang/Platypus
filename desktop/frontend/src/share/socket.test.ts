// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/apiError";

const authFetch = vi.fn();
vi.mock("@/lib/auth", () => ({ authFetch: (path: string): unknown => authFetch(path), getSession: () => ({ serverURL: window.location.origin, sessionToken: "s" }) }));

import { type Ended, stayConnected } from "./socket";

class Socket extends EventTarget {
    static all: Socket[] = [];
    static readonly CONNECTING = 0;
    static readonly OPEN = 1;
    readyState = 1;
    close = vi.fn();
    constructor(readonly url: string) {
        super();
        Socket.all.push(this);
    }
    ends(code: number, reason = "") {
        this.dispatchEvent(Object.assign(new Event("close"), { code, reason }));
    }
}

let ended: Ended[];
let stop: () => void;
const settle = (ms = 0) => vi.advanceTimersByTimeAsync(ms);

beforeEach(() => {
    vi.useFakeTimers();
    vi.stubGlobal("WebSocket", Socket);
    Socket.all = [];
    ended = [];
    authFetch.mockReset();
    stop = stayConnected("/x", { onMessage: () => {}, onEnd: (why) => ended.push(why) });
});
afterEach(() => {
    stop();
    vi.unstubAllGlobals();
    vi.useRealTimers();
});

it("comes back after a break and after it was too slow, and stays away when it is over", async () => {
    for (const [i, end] of ([[1006, ""], [4010, "behind"], [1012, "connection_moved"]] as const).entries()) {
        expect(Socket.all).toHaveLength(i + 1);
        Socket.all[i]!.dispatchEvent(new Event("open"));
        Socket.all[i]!.ends(end[0], end[1]);
        await settle(1000);
    }
    expect(ended).toEqual([]);
    Socket.all[3]!.ends(4010, "unshared");
    await settle(60_000);
    expect(ended).toEqual([{ reason: "unshared" }]);
    expect(Socket.all).toHaveLength(4);
});

it("asks why there was no WebSocket, and gives up if the server refuses", async () => {
    authFetch.mockRejectedValueOnce(new ApiError(400)).mockRejectedValueOnce(new TypeError("no network")).mockRejectedValueOnce(new ApiError(404));
    for (let i = 0; i < 3; i++) {
        Socket.all[i]!.ends(1006);
        await settle(5000);
    }
    expect(ended).toEqual([{ error: expect.objectContaining({ status: 404 }) as unknown }]);
    expect(Socket.all).toHaveLength(3);
});

it("says nothing after it was stopped", async () => {
    stop();
    expect(Socket.all[0]!.close).toHaveBeenCalled();
    Socket.all[0]!.ends(1000);
    await settle(60_000);
    expect(ended).toEqual([]);
    expect(Socket.all).toHaveLength(1);
});

it("waits for the connection before it closes one", () => {
    const [ws] = Socket.all;
    ws!.readyState = Socket.CONNECTING;
    stop();
    expect(ws!.close).not.toHaveBeenCalled();
    ws!.readyState = Socket.OPEN;
    ws!.dispatchEvent(new Event("open"));
    expect(ws!.close).toHaveBeenCalledWith(1000);
});
