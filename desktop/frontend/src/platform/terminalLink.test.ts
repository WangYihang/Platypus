// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/apiError";
import { authFetch } from "@/lib/auth";

import { EventsOn } from "./runtime.web";
import { AttachTerminal, LeaveTerminal, OpenTerminal, ResizeTerminal, SendTerminalInput, TakeTerminal } from "./terminalLink";

vi.mock("@/lib/auth", () => ({ getSession: () => ({ serverURL: "http://s", sessionToken: "x" }), authFetch: vi.fn(() => Promise.reject(new TypeError("Failed to fetch"))), authJSON: vi.fn() }));

/** The server's end of each connection. */
class Socket extends EventTarget {
    static readonly CONNECTING = 0;
    static readonly OPEN = 1;
    static all: Socket[] = [];
    readyState = 0;
    sent: string[] = [];
    constructor(readonly url: string) {
        super();
        Socket.all.push(this);
    }
    opens() {
        this.readyState = 1;
        this.dispatchEvent(new Event("open"));
    }
    says(...frames: string[]) {
        for (const f of frames) this.dispatchEvent(new MessageEvent("message", { data: new TextEncoder().encode(f).buffer }));
    }
    ends(code = 1006, reason = "") {
        this.readyState = 3;
        this.dispatchEvent(new CloseEvent("close", { code, reason }));
    }
    send = (data: Uint8Array) => this.sent.push(new TextDecoder().decode(data));
    close = () => (this.readyState = 3);
}

const last = () => Socket.all.at(-1)!;
const query = () => new URL(last().url).searchParams;
let said: string[];
const ids: string[] = [];
const listen = (id: string) => {
    ids.push(id);
    for (const what of ["away", "back", "elsewhere", "closed"]) EventsOn(`terminal:${what}:${id}`, (more?: string) => said.push(more ? `${what} ${more}` : what));
    return id;
};
const passes = (ms: number) => vi.advanceTimersByTimeAsync(ms);

async function opened(): Promise<string> {
    const id = OpenTerminal("p1", "a1");
    last().opens();
    await passes(0);
    await ResizeTerminal(listen(await id), 80, 24);
    last().says("4/bin/bash", '7{"id":"k1"}');
    return id;
}

beforeEach(() => {
    vi.useFakeTimers();
    vi.stubGlobal("WebSocket", Socket);
    sessionStorage.clear();
    Socket.all = [];
    said = [];
});
afterEach(() => {
    for (const id of ids.splice(0)) void LeaveTerminal(id);
    vi.useRealTimers();
});

it("comes back by itself when the connection breaks, first of all with its size", async () => {
    await opened();
    expect(query().get("keep")).toBe("true");
    const page = query().get("page");
    last().ends();
    await passes(1000);
    expect(new URL(last().url).pathname).toBe("/api/v1/projects/p1/terminals/k1/ws");
    expect(query().get("page")).toBe(page);
    expect(query().has("take")).toBe(false);
    last().ends(); // no luck
    await passes(1999);
    expect(Socket.all).toHaveLength(2);
    await passes(1);
    last().opens();
    expect(last().sent).toEqual(['1{"Columns":80,"Rows":24}']);
    last().says("4/bin/bash", "8screen");
    expect(said).toEqual(["away", "away", "back"]);
});

it("asks a connection whether it lives when the page is shown again, and takes silence for a no", async () => {
    const id = await opened();
    document.dispatchEvent(new Event("visibilitychange"));
    expect(last().sent.at(-1)).toBe("9");
    last().says("9");
    await passes(5000);
    expect(said).toEqual([]);

    const dead = last();
    document.dispatchEvent(new Event("visibilitychange"));
    await passes(2000);
    expect(said).toEqual(["away"]);
    await passes(1000);
    expect(last()).not.toBe(dead);
    last().opens();
    last().says("4/bin/bash", "8screen");
    dead.says("0late");
    await SendTerminalInput(id, [0x61]);
    expect(last().sent.at(-1)).toBe("0a");
});

it("leaves a terminal to the page that took it, until the user takes it back", async () => {
    const id = await opened();
    last().ends(4005, "taken_elsewhere");
    await passes(60_000);
    expect(said).toEqual(["elsewhere"]);
    expect(Socket.all).toHaveLength(1);
    TakeTerminal(id);
    await passes(0);
    expect(query().get("take")).toBe("true");
});

it("says how a terminal ended to who comes back", async () => {
    await opened();
    last().ends();
    vi.mocked(authFetch).mockRejectedValueOnce(new ApiError(404));
    await passes(1000);
    last().ends();
    await passes(0);
    expect(said).toEqual(["away", "away", "closed connection_lost"]);

    said = [];
    listen(await AttachTerminal("p1", "k2", true));
    await passes(0);
    last().opens();
    last().ends(1000, "exit:0");
    await passes(0);
    expect(said).toEqual(["closed connection_lost"]);
});

it("leaves the shell running when the page goes, and says nothing more", async () => {
    await LeaveTerminal(await opened());
    expect(last().readyState).toBe(3);
    last().ends();
    await passes(60_000);
    expect(said).toEqual([]);
    expect(Socket.all).toHaveLength(1);
});
