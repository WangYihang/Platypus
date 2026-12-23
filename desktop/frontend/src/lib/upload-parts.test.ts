// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { FakeUploadServer, lost, refuse } from "../test/fakeUploadServer";

let server: FakeUploadServer;
vi.mock("./auth", () => ({
    authFetchOn: (id: string, path: string, init?: RequestInit) => server.fetch(id, path, init),
}));

import { senderOf } from "./upload-senders";
import { type UploadContext, chainOf, continueUpload, uploadInParts } from "./upload-parts";
import { nth } from "@/lib/list";

const PART = 100;
const data = (n: number, seed = 7) => Uint8Array.from({ length: n }, (_, i) => (i * seed) % 251);
const file = (b: Uint8Array<ArrayBuffer>) => new File([b], "f.bin");
const ctx = (over: Partial<UploadContext> = {}): UploadContext => ({
    serverId: "s1",
    projectId: "p",
    agentId: "a",
    path: "/d/f.bin",
    file: file(data(250)),
    ...over,
});

beforeEach(() => {
    vi.useFakeTimers();
    server = new FakeUploadServer(PART);
});
afterEach(() => vi.useRealTimers());

/** Runs p to its end with the time it wants. */
async function through<T>(p: Promise<T>): Promise<T> {
    let settled = false;
    p.then(() => (settled = true), () => (settled = true));
    while (!settled) await vi.advanceTimersByTimeAsync(100);
    return p;
}

/** Fails the next n requests that match. */
function failNext(n: number, match: RegExp, error: () => Error, when: "before" | "after" = "before") {
    server[when] = (method, path) => {
        if (n > 0 && match.test(`${method} ${path}`)) {
            n--;
            throw error();
        }
    };
}

describe("uploadInParts", () => {
    it("sends the parts one after another, then finishes", async () => {
        expect(await through(uploadInParts(ctx()))).toBe(true);
        expect(server.files.get("/d/f.bin")).toEqual(data(250));
        expect(server.calls).toEqual([
            "POST /uploads", "PUT /uploads/t1@0", "PUT /uploads/t1@100", "PUT /uploads/t1@200", "POST /uploads/t1/finish", "GET /uploads/t1",
        ]);
    });

    it("goes on after a lost connection, waiting longer each time", async () => {
        const tried: number[] = [];
        server.before = (_, path) => {
            if (server.st?.received !== 100 || !path.startsWith("/uploads/")) return;
            tried.push(Date.now());
            if (tried.length <= 4) throw lost();
            server.before = () => {};
        };
        await through(uploadInParts(ctx()));
        expect(server.files.get("/d/f.bin")).toEqual(data(250));
        expect(tried.slice(1).map((at, i) => at - nth(tried, i))).toEqual([1_000, 2_000, 4_000, 8_000]);
        expect(server.calls.filter((c) => c === "PUT /uploads/t1@0")).toHaveLength(1);
    });

    it("does not send a part again when only the answer was lost", async () => {
        failNext(1, /^PUT/, lost, "after");
        await through(uploadInParts(ctx()));
        expect(server.files.get("/d/f.bin")).toEqual(data(250));
        expect(server.calls.filter((c) => c.startsWith("PUT"))).toHaveLength(3);
    });

    it("goes on at once when the browser is online again", async () => {
        failNext(1, /^PUT/, lost);
        const p = uploadInParts(ctx());
        await vi.advanceTimersByTimeAsync(10);
        expect(server.calls).toHaveLength(2);
        window.dispatchEvent(new Event("online"));
        await vi.advanceTimersByTimeAsync(10);
        expect(server.calls.length).toBeGreaterThan(3);
        await through(p);
    });

    it.each([
        ["the agent is offline", () => refuse(404, "offline")],
        ["a proxy has no server", () => refuse(503)],
        ["an older replica has no such route", () => refuse(404, "not_found", { path: "/x" })],
    ])("waits as long as it takes while %s", async (_, error) => {
        failNext(20, /uploads\/t1$/, error);
        expect(await through(uploadInParts(ctx()))).toBe(true);
    });

    it.each([
        ["access is withdrawn", () => refuse(403, "forbidden")],
        ["the disk is full", () => refuse(507, "no_space")],
        ["the upload is not there", () => refuse(404, "not_found")],
    ])("stops at once when %s", async (_, error) => {
        failNext(1, /^PUT/, error);
        await expect(uploadInParts(ctx())).rejects.toThrow();
        expect(server.calls).toHaveLength(2);
    });

    it("gives up on a fault that stays", async () => {
        failNext(100, /^PUT/, () => refuse(502, "upstream"));
        await expect(through(uploadInParts(ctx()))).rejects.toThrow("upstream");
        expect(server.calls.filter((c) => c.startsWith("PUT"))).toHaveLength(6);
    });

    it("counts only faults in a row", async () => {
        let ok = true;
        server.before = (method) => {
            if (method === "PUT" && (ok = !ok)) throw refuse(502, "upstream");
        };
        await through(uploadInParts(ctx({ file: file(data(850)) })));
        expect(server.files.get("/d/f.bin")).toEqual(data(850));
    });

    it("goes on at once from another position the server names", async () => {
        failNext(1, /^PUT/, () => refuse(409, "upload_position", { upload: server.st }));
        const start = Date.now();
        const p = uploadInParts(ctx());
        await vi.waitFor(() => expect(server.st?.received).toBe(250), { interval: 0 });
        expect(Date.now()).toBe(start);
        await through(p);
    });

    it("stops when access is withdrawn while the server is away", async () => {
        failNext(1, /^PUT/, () => {
            failNext(1, /^GET/, () => refuse(403, "forbidden"));
            return lost();
        });
        await expect(through(uploadInParts(ctx()))).rejects.toThrow("forbidden");
        expect(server.calls).toHaveLength(3);
    });

    it("says when somebody canceled it", async () => {
        server.before = (method) => {
            if (method === "PUT") server.st!.status = "canceled";
        };
        await expect(through(uploadInParts(ctx()))).rejects.toThrow("The upload was canceled.");
    });

    it("says when the file changed on disk, instead of retrying for ever", async () => {
        const f = file(data(250));
        failNext(1, /^PUT/, () => {
            const gone = { arrayBuffer: () => Promise.reject(new DOMException("", "NotReadableError")) } as unknown as Blob;
            vi.spyOn(f, "slice").mockReturnValue(gone);
            return lost();
        });
        await expect(through(uploadInParts(ctx({ file: f })))).rejects.toThrow("changed, moved or deleted");
    });

    it("does not finish a mix of an old and a new file in Firefox, which reads on", async () => {
        vi.spyOn(navigator, "userAgent", "get").mockReturnValue("Mozilla/5.0 Gecko/20100101 Firefox/150.0");
        const f = file(data(250));
        await through(uploadInParts(ctx({ file: f })));
        expect(server.files.get("/d/f.bin")).toEqual(data(250));

        server = new FakeUploadServer(PART);
        const changed = file(data(250).map((b) => b ^ 1));
        let puts = 0;
        server.before = (method) => {
            if (method === "PUT" && ++puts === 2) vi.spyOn(f, "slice").mockImplementation((a, b) => changed.slice(a, b));
        };
        await expect(through(uploadInParts(ctx({ file: f })))).rejects.toThrow("changed, moved or deleted");
        expect(server.files.has("/d/f.bin")).toBe(false);
    });

    it("finishes again after a passing fault, and gives up on one that stays", async () => {
        server.finishErrors = ["link lost"];
        await through(uploadInParts(ctx()));
        expect(server.files.get("/d/f.bin")).toEqual(data(250));

        server = new FakeUploadServer(PART);
        server.finishErrors = Array<string>(9).fill("read-only file system");
        await expect(through(uploadInParts(ctx()))).rejects.toThrow("read-only file system");
        expect(server.calls.filter((c) => c.endsWith("/finish"))).toHaveLength(3);
    });

    it("stops when aborted, also while it waits", async () => {
        const stop = new AbortController();
        failNext(1, /^PUT/, lost);
        const p = uploadInParts(ctx({ signal: stop.signal }));
        const refused = expect(p).rejects.toThrow("pause");
        await vi.advanceTimersByTimeAsync(10);
        stop.abort(new Error("pause"));
        await refused;
        expect(server.calls).toHaveLength(2);
    });

    describe("when the file exists", () => {
        beforeEach(() => server.files.set("/d/f.bin", data(3)));

        it("replaces it where nobody is asked", async () => {
            expect(await through(uploadInParts(ctx()))).toBe(true);
            expect(server.files.get("/d/f.bin")).toEqual(data(250));
        });

        it("asks, and leaves it on no", async () => {
            const confirmReplace = vi.fn().mockResolvedValue(false);
            expect(await uploadInParts(ctx({ confirmReplace }))).toBe(false);
            expect(confirmReplace).toHaveBeenCalledWith({
                path: "/d/f.bin", target: { size: 1, modified_at: "2026-12-01T00:00:00Z" }, changed: false,
            });
            expect(server.files.get("/d/f.bin")).toEqual(data(3));
        });

        it("replaces it on yes", async () => {
            await through(uploadInParts(ctx({ confirmReplace: () => Promise.resolve(true) })));
            expect(server.files.get("/d/f.bin")).toEqual(data(250));
        });

        it.each([true, false])("asks again if it changed meanwhile: %s", async (yes) => {
            server.changed = true;
            const confirmReplace = vi.fn().mockResolvedValueOnce(true).mockResolvedValueOnce(yes);
            expect(await through(uploadInParts(ctx({ confirmReplace })))).toBe(yes);
            expect(confirmReplace).toHaveBeenLastCalledWith(expect.objectContaining({ changed: true }));
            expect(server.files.get("/d/f.bin")).toEqual(data(yes ? 250 : 3));
            expect(server.st!.status).toBe(yes ? "done" : "canceled");
        });
    });
});

describe("the sender of an upload", () => {
    const tick = (ms: number) => vi.advanceTimersByTimeAsync(ms);

    it("pauses after the part under way, and goes on", async () => {
        server.before = (_, path) => {
            if (path === "/uploads/t1" && server.st!.received === 0) senderOf("t1")!.pause();
            if (server.st?.received === 0) expect(senderOf("t1")?.state).toBe(path === "/uploads" ? undefined : "pausing");
        };
        const p = uploadInParts(ctx());
        await vi.waitFor(() => expect(senderOf("t1")?.state).toBe("paused"));
        await tick(30_000);
        expect(server.st!.received).toBe(100);
        expect(server.calls.filter((c) => c.startsWith("PUT"))).toHaveLength(1);
        senderOf("t1")!.resume();
        expect(senderOf("t1")!.state).not.toBe("pausing");
        expect(await through(p)).toBe(true);
        expect(server.files.get("/d/f.bin")).toEqual(data(250));
        expect(senderOf("t1")).toBeUndefined();
    });

    it("notices within a minute that a paused upload was canceled", async () => {
        failNext(1, /^PUT/, () => {
            senderOf("t1")!.pause();
            return refuse(409, "upload_position", { upload: server.st });
        });
        const p = uploadInParts(ctx());
        const refused = expect(p).rejects.toThrow("canceled");
        await vi.waitFor(() => expect(senderOf("t1")?.state).toBe("paused"));
        server.st!.status = "canceled";
        await tick(60_000);
        await refused;
        expect(senderOf("t1")).toBeUndefined();
    });

    it.each([
        ["no-connection", lost],
        ["no-host", () => refuse(404, "offline")],
    ])("shows %s, and tries again at once when asked to", async (state, error) => {
        failNext(100, /uploads\/t1$/, error);
        const p = uploadInParts(ctx());
        await tick(40_000); // now the waits are long
        expect(senderOf("t1")!.state).toBe(state);
        server.before = () => {};
        senderOf("t1")!.resume();
        await tick(0);
        await vi.waitFor(() => expect(server.st!.received).toBe(250), { interval: 0 });
        expect(senderOf("t1")!.state).toBe("sending");
        await through(p);
    });
});

describe("continueUpload", () => {
    beforeEach(async () => {
        server.before = () => {
            if (server.st?.received === 200) throw refuse(403, "forbidden");
        };
        await expect(uploadInParts(ctx())).rejects.toThrow();
        server.before = () => {};
        server.calls.length = 0;
    });

    it("compares what was sent and sends the rest", async () => {
        await through(continueUpload(ctx(), "t1"));
        expect(server.files.get("/d/f.bin")).toEqual(data(250));
        expect(server.calls.filter((c) => c.startsWith("PUT"))).toEqual(["PUT /uploads/t1@200"]);
    });

    it.each([
        ["other bytes", data(250, 5)],
        ["another size", data(251)],
    ])("refuses a file with %s", async (_, other) => {
        await expect(continueUpload(ctx({ file: file(other) }), "t1")).rejects.toThrow("not the same file");
        expect(server.calls).toEqual(["GET /uploads/t1"]);
    });

    it("needs no file when only the finish is missing", async () => {
        await expect(continueUpload(ctx({ file: undefined }), "t1")).rejects.toThrow("Choose the file");
        server.before = (_, path) => {
            if (path.endsWith("/finish")) throw refuse(403, "forbidden");
        };
        await expect(through(continueUpload(ctx(), "t1"))).rejects.toThrow("forbidden");
        server.before = () => {};
        expect(await through(continueUpload(ctx({ file: undefined }), "t1"))).toBe(true);
        expect(server.files.get("/d/f.bin")).toEqual(data(250));
    });

    it("says so without WebCrypto", async () => {
        vi.stubGlobal("crypto", {});
        await expect(continueUpload(ctx(), "t1")).rejects.toThrow("HTTPS");
        // Before the first part there is nothing to compare.
        server.st!.received = 0;
        failNext(1, /^PUT/, () => refuse(403, "forbidden"));
        await expect(continueUpload(ctx(), "t1")).rejects.toThrow("forbidden");
        vi.unstubAllGlobals();
    });
});

it("chainOf gives the server's value", async () => {
    // TestFileUploads_ChainValues in internal/operations has the same ones.
    expect(await chainOf(new Blob([]), 0, 4)).toBe("0".repeat(64));
    expect(await chainOf(new Blob(["abcdefghij"]), 10, 4)).toBe("8257e206ec90e261c85d998c9f1829ee29e9866d53e2bf5986623501b29a4ade");
});
