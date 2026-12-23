// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest";

const m = vi.hoisted(() => ({ ticket: vi.fn(), session: true, sessionChange: () => {} }));
vi.mock("./auth", () => ({
    authFetchOn: m.ticket,
    getSession: () => (m.session ? {} : null),
    listLiveSessionIds: () => [],
    onActiveChange: () => {},
    onSessionChange: (fn: () => void) => (m.sessionChange = fn),
}));
vi.mock("./servers", () => ({
    getActiveServerId: () => "s1",
    getServer: () => ({ url: "https://s1" }),
    onServersChange: () => {},
}));

import { connectionState, onNotify } from "./notify";
import { nth } from "@/lib/list";

class Socket extends EventTarget {
    static all: Socket[] = [];
    static OPEN = 1;
    readyState = 0;
    static answer = "open";
    constructor() {
        super();
        Socket.all.push(this);
        queueMicrotask(() => this.dispatchEvent(new Event(Socket.answer)));
    }
    close() {
        this.dispatchEvent(new Event("close"));
    }
}

beforeEach(() => {
    vi.useFakeTimers();
    vi.stubGlobal("WebSocket", Socket);
});
afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
});

it("connects again after a break, waiting longer each time, until signed out", async () => {
    m.ticket.mockImplementation(async () => new Response('{"ticket":"t"}'));
    const got = vi.fn();
    onNotify("x", got, { serverId: "s1" });
    await vi.advanceTimersByTimeAsync(0);
    expect(Socket.all).toHaveLength(1);

    m.ticket.mockRejectedValueOnce(new TypeError("Failed to fetch"));
    nth(Socket.all, 0).close();
    await vi.advanceTimersByTimeAsync(1_000); // refused
    await vi.advanceTimersByTimeAsync(1_999);
    expect(Socket.all).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(1);
    expect(Socket.all).toHaveLength(2);
    nth(Socket.all, 1).dispatchEvent(new MessageEvent("message", { data: '{"type":"x","data":7}' }));
    expect(got).toHaveBeenCalledWith(7);

    // The next break starts from 1 s again, with one series of tries
    // however many listeners there are.
    m.ticket.mockRejectedValue(new TypeError("Failed to fetch"));
    nth(Socket.all, 1).close();
    for (const type of ["y", "z"]) onNotify(type, got, { serverId: "s1" });
    await vi.advanceTimersByTimeAsync(0);
    m.ticket.mockClear();
    await vi.advanceTimersByTimeAsync(2_999);
    expect(m.ticket).toHaveBeenCalledTimes(1); // after 1 s, then after 2 s more
    await vi.advanceTimersByTimeAsync(1);
    expect(m.ticket).toHaveBeenCalledTimes(2);
    m.ticket.mockImplementation(async () => new Response('{"ticket":"t"}'));
    await vi.advanceTimersByTimeAsync(4_000);
    expect(Socket.all).toHaveLength(3);
    nth(Socket.all, 1).dispatchEvent(new Event("close")); // late, of the old one
    await vi.advanceTimersByTimeAsync(60_000);
    expect(Socket.all).toHaveLength(3);

    nth(Socket.all, 2).close();
    await vi.advanceTimersByTimeAsync(1_000);
    expect(Socket.all).toHaveLength(4);

    m.session = false;
    m.sessionChange();
    await vi.advanceTimersByTimeAsync(60_000);
    expect(Socket.all).toHaveLength(4);
});

it("does not try again when the server refuses a page that is not its own", async () => {
    m.session = true;
    m.ticket.mockImplementation(async () => new Response('{"ticket":"t"}'));
    Socket.answer = "error";
    const before = Socket.all.length;
    onNotify("x", vi.fn(), { serverId: "s2" });
    await vi.advanceTimersByTimeAsync(120_000);
    expect(Socket.all).toHaveLength(before + 1);
    expect(connectionState("s2")).toBe("errored");
});
