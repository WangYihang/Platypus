// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { NoAnswerError, WAIT, fetchWithin } from "./answer";
import { humanizeError } from "./humanizeError";

const read = (r: Response) => r.json() as Promise<unknown>;

/** A server that never answers, as fetch sees it. */
const silent = (_: unknown, init?: RequestInit) =>
    new Promise<never>((_ok, reject) => init?.signal?.addEventListener("abort", () => reject(init.signal!.reason as Error)));

/** An answer that begins and does not go on. */
const halfway = (_: unknown, init?: RequestInit) =>
    Promise.resolve({ json: () => silent(_, init) } as unknown as Response);

const net = vi.fn<typeof fetch>();
beforeEach(() => {
    vi.useFakeTimers();
    vi.stubGlobal("fetch", net);
    net.mockReset();
});
afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
});

async function ends(asked: Promise<unknown>, afterMs: number): Promise<unknown> {
    let got: unknown;
    asked.then((v) => (got = v), (e: unknown) => (got = e));
    await vi.advanceTimersByTimeAsync(afterMs - 1);
    expect(got).toBeUndefined();
    await vi.advanceTimersByTimeAsync(1);
    return got;
}

describe("fetchWithin", () => {
    it("ends when no answer comes, asks once, and says that a change may have happened", async () => {
        net.mockImplementation(silent);
        const e = await ends(fetchWithin("/x", { method: "POST", body: "{}" }, read), WAIT.normal);
        expect(e).toBeInstanceOf(NoAnswerError);
        expect(humanizeError(e)).toBe("No answer in time. It may still have happened: check before you try again.");
        expect(net).toHaveBeenCalledTimes(1);
    });

    it("says of a read only that nothing answered, and takes another limit", async () => {
        net.mockImplementation(silent);
        const e = await ends(fetchWithin("/x", { waitMs: WAIT.ping }, read), WAIT.ping);
        expect(humanizeError(e)).toBe("The server does not answer. Check your connection, then try again.");
    });

    it("ends when the answer stops halfway", async () => {
        net.mockImplementation(halfway);
        expect(await ends(fetchWithin("/x", {}, read), WAIT.normal)).toBeInstanceOf(NoAnswerError);
    });

    it("has no limit for a file, and none after the answer", async () => {
        net.mockImplementation(silent);
        const sent = vi.fn();
        fetchWithin("/x", { method: "PUT", body: new Blob(["x"]) }, read).then(sent, sent);
        net.mockResolvedValue(new Response("{}"));
        await fetchWithin("/x", {}, read);
        expect(vi.getTimerCount()).toBe(0);
        await vi.advanceTimersByTimeAsync(WAIT.long * 10);
        expect(sent).not.toHaveBeenCalled();
    });

    it("still ends when the caller wants", async () => {
        net.mockImplementation(silent);
        const caller = new AbortController();
        const asked = fetchWithin("/x", { signal: caller.signal }, read);
        caller.abort(new Error("left the page"));
        await expect(asked).rejects.toThrow("left the page");
    });
});
