// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest";

vi.mock("./auth", () => ({ authFetchOn: vi.fn() }));
const waits: number[] = [];
vi.mock("./retryWait", async (original) => ({
    ...(await original<typeof import("./retryWait")>()),
    wait: (ms: number) => {
        waits.push(ms);
        return Promise.resolve();
    },
}));

import { ApiError } from "./apiError";
import { authFetchOn } from "./auth";
import { DOWNLOAD_TRIES, fileBlob } from "./file-download";
import { downloadOf } from "./upload-senders";

const FILE = "0123456789";
const away = new TypeError("Failed to fetch");
const fetches = vi.mocked(authFetchOn);
const onWait = vi.fn();

/** The file from byte from on; it breaks before byte upTo, if that is there. */
function answer(from: number, upTo?: number): Response {
    const body = new ReadableStream<Uint8Array>({
        start(c) {
            c.enqueue(new TextEncoder().encode(FILE.slice(from, upTo)));
            if (upTo === undefined) c.close();
        },
        // A stream that fails at once drops what was not read yet.
        pull: (c) => c.error(new TypeError("network error")),
    }, { highWaterMark: 0 });
    return new Response(body, { headers: { "X-Transfer-Id": "ft-1", "Content-Length": String(FILE.length - from) } });
}

const refused = (status: number, code: string) => new ApiError(status, JSON.stringify({ error: code, code }));
const read = async () => (await fileBlob("s1", "/file", onWait)).text();
const ranges = () => fetches.mock.calls.map(([, , init]) => new Headers(init?.headers).get("Range"));

beforeEach(() => {
    waits.length = 0;
    fetches.mockReset();
    onWait.mockReset();
});
afterEach(() => vi.restoreAllMocks());

it("goes on with the byte it has not got, once the server and the host are back", async () => {
    fetches
        .mockResolvedValueOnce(answer(0, 4))
        .mockRejectedValueOnce(away)
        .mockRejectedValueOnce(refused(404, "offline"))
        .mockResolvedValueOnce(answer(4, 7))
        .mockResolvedValueOnce(answer(7));
    expect(await read()).toBe(FILE);
    expect(ranges()).toEqual([null, "bytes=4-", "bytes=4-", "bytes=4-", "bytes=7-"]);
    expect(fetches.mock.lastCall).toEqual(["s1", "/file", { headers: { "X-Transfer-Id": "ft-1", Range: "bytes=7-" }, waitMs: Infinity }]);
    expect(waits).toEqual([1_000, 2_000, 4_000, 1_000]); // what arrived begins the waits anew
    expect(onWait.mock.calls.map(([on]) => on as boolean)).toEqual([true, true, true, false, true, false]);
});

it("says what it waits for, until it goes on", async () => {
    const states: unknown[] = [];
    const seen = (r: () => Response) => () => {
        states.push(downloadOf("ft-1")?.state);
        return Promise.resolve().then(r);
    };
    fetches
        .mockImplementationOnce(seen(() => answer(0, 4)))
        .mockImplementationOnce(seen(() => { throw refused(404, "offline"); }))
        .mockImplementationOnce(seen(() => answer(4, 7)))
        .mockImplementationOnce(seen(() => answer(7)));
    await read();
    expect(states).toEqual([undefined, "no-connection", "no-host", "no-connection"]);
    expect(downloadOf("ft-1")).toBeUndefined();
});

it("has the file when only the end of the answer was lost", async () => {
    fetches.mockResolvedValueOnce(answer(0, FILE.length));
    expect(await read()).toBe(FILE);
    expect(fetches).toHaveBeenCalledOnce();
});

it("begins anew when the file has changed, with nothing of the older version", async () => {
    fetches.mockResolvedValueOnce(answer(0, 4)).mockRejectedValueOnce(refused(409, "changed_meanwhile")).mockResolvedValueOnce(answer(0));
    expect(await read()).toBe(FILE);
    expect(ranges()).toEqual([null, "bytes=4-", null]);
});

it("ends with what the server says to a download that was canceled", async () => {
    fetches.mockResolvedValueOnce(answer(0, 4)).mockRejectedValueOnce(refused(409, "conflict"));
    await expect(read()).rejects.toMatchObject({ status: 409 });
    expect(onWait).toHaveBeenLastCalledWith(false);
});

it("does not try again what never began, and gives up in the end", async () => {
    fetches.mockRejectedValueOnce(away);
    await expect(read()).rejects.toBe(away);
    expect(fetches).toHaveBeenCalledOnce();

    fetches.mockReset().mockResolvedValueOnce(answer(0, 4)).mockRejectedValue(away);
    await expect(read()).rejects.toBe(away);
    expect(fetches).toHaveBeenCalledTimes(1 + DOWNLOAD_TRIES);
});
