// @vitest-environment jsdom
import { describe, expect, it, vi, beforeEach, afterEach } from "vitest";

// The download of an archive goes to disk through showSaveFilePicker where that exists,
// else through a blob URL, and reports its progress.

vi.mock("./auth", () => ({
    authFetch: vi.fn(),
    getSession: () => ({ serverURL: "https://example.test", sessionToken: "tok" }),
}));

vi.mock("./transfers", () => ({ listTransfers: vi.fn() }));
vi.mock("./retryWait", async (original) => ({ ...(await original<object>()), wait: () => Promise.resolve() }));

import { authFetch } from "./auth";
import { listTransfers } from "./transfers";
import { downloadArchive } from "./archive-download";
import { nth } from "@/lib/list";

const authFetchMock = vi.mocked(authFetch);

beforeEach(() => {
    authFetchMock.mockReset();
});

// streamFromChunks builds a fake fetch Response whose body is a
// ReadableStream that emits the supplied chunks in order.
function streamFromChunks(
    chunks: Uint8Array[],
    headers: Record<string, string> = {},
): Response {
    const stream = new ReadableStream<Uint8Array>({
        async start(controller) {
            for (const ch of chunks) {
                controller.enqueue(ch);
            }
            controller.close();
        },
    });
    const headersObj = new Headers({
        "Content-Type": "application/gzip",
        ...headers,
    });
    return new Response(stream, { status: 200, headers: headersObj });
}

afterEach(() => {
    // Strip any lingering anchors created by the blob-URL fallback so
    // successive tests don't accumulate them in the DOM.
    document
        .querySelectorAll("a[data-test-archive-download]")
        .forEach((el) => el.remove());
});

describe("downloadArchive", () => {
    it("POSTs paths + format to the project-scoped /fs/archive endpoint", async () => {
        authFetchMock.mockResolvedValueOnce(
            streamFromChunks([new Uint8Array([1, 2, 3])], {
                "X-Transfer-Id": "ft-1",
                "X-Total-Bytes": "3",
            }),
        );
        await downloadArchive({
            projectId: "p1",
            agentId: "a1",
            paths: ["/etc/hosts"],
            format: "tar.gz",
            filename: "etc.tar.gz",
        });
        expect(authFetchMock).toHaveBeenCalledTimes(1);
        const [path, init] = nth(authFetchMock.mock.calls, 0);
        expect(path).toBe("/api/v1/projects/p1/agents/a1/fs/archive");
        expect(init?.method).toBe("POST");
        const body = JSON.parse(init?.body as string);
        expect(body).toEqual({ paths: ["/etc/hosts"], format: "tar.gz" });
    });

    it("passes through follow_symlinks and compression_level when provided", async () => {
        authFetchMock.mockResolvedValueOnce(
            streamFromChunks([new Uint8Array([0])], {}),
        );
        await downloadArchive({
            projectId: "p1",
            agentId: "a1",
            paths: ["/x"],
            format: "tar",
            filename: "x.tar",
            followSymlinks: true,
            compressionLevel: 9,
        });
        const body = JSON.parse(
            (nth(authFetchMock.mock.calls, 0)[1] as RequestInit).body as string,
        );
        expect(body.follow_symlinks).toBe(true);
        expect(body.compression_level).toBe(9);
    });

    it("reports progress as bytes flow through", async () => {
        const chunkA = new Uint8Array(1024);
        const chunkB = new Uint8Array(512);
        authFetchMock.mockResolvedValueOnce(
            streamFromChunks([chunkA, chunkB], {
                "X-Total-Bytes": "1536",
            }),
        );
        const progress: Array<{ received: number; total: number }> = [];
        await downloadArchive({
            projectId: "p1",
            agentId: "a1",
            paths: ["/x"],
            format: "tar",
            filename: "x.tar",
            onProgress: (received, total) => {
                progress.push({ received, total });
            },
        });
        expect(progress.length).toBeGreaterThanOrEqual(2);
        // Final progress reports the full total.
        expect(progress.at(-1)).toEqual({ received: 1536, total: 1536 });
    });

    it("returns the transfer id from the response header", async () => {
        authFetchMock.mockResolvedValueOnce(
            streamFromChunks([new Uint8Array([1])], { "X-Transfer-Id": "ft-zoo" }),
        );
        const out = await downloadArchive({
            projectId: "p1",
            agentId: "a1",
            paths: ["/x"],
            format: "tar",
            filename: "x.tar",
        });
        expect(out.transferId).toBe("ft-zoo");
    });

    it("aborts the fetch when the AbortSignal fires", async () => {
        const abortSpy = vi.fn();
        authFetchMock.mockImplementationOnce(async (_path, init) => {
            const sig = (init as RequestInit).signal as AbortSignal | undefined;
            sig?.addEventListener("abort", abortSpy);
            // Return a response whose stream stalls forever so we
            // know the abort itself unwinds.
            const stream = new ReadableStream<Uint8Array>({
                async start() {
                    /* never closes */
                },
            });
            return new Response(stream, { status: 200 });
        });
        const ctrl = new AbortController();
        const promise = downloadArchive({
            projectId: "p1",
            agentId: "a1",
            paths: ["/x"],
            format: "tar",
            filename: "x.tar",
            signal: ctrl.signal,
        });
        ctrl.abort();
        await expect(promise).rejects.toBeDefined();
        expect(abortSpy).toHaveBeenCalled();
    });

    it("uses the File System Access API when available", async () => {
        const writes: Uint8Array[] = [];
        const writable = {
            write: vi.fn(async (chunk: Uint8Array) => {
                writes.push(chunk);
            }),
            close: vi.fn(async () => {}),
            abort: vi.fn(async () => {}),
        };
        const handle = {
            createWritable: vi.fn(async () => writable),
        };
        const showSaveFilePicker = vi.fn(async () => handle);
        // Inject the File System Access API for the duration of the test.
        const orig = (window as unknown as { showSaveFilePicker?: unknown })
            .showSaveFilePicker;
        (window as unknown as { showSaveFilePicker?: unknown }).showSaveFilePicker =
            showSaveFilePicker;
        try {
            authFetchMock.mockResolvedValueOnce(
                streamFromChunks([new Uint8Array([1, 2]), new Uint8Array([3, 4])]),
            );
            await downloadArchive({
                projectId: "p1",
                agentId: "a1",
                paths: ["/x"],
                format: "tar",
                filename: "x.tar",
            });
            expect(showSaveFilePicker).toHaveBeenCalled();
            expect(writes.length).toBe(2);
            expect(writable.close).toHaveBeenCalled();
        } finally {
            (window as unknown as { showSaveFilePicker?: unknown }).showSaveFilePicker =
                orig;
        }
    });

    it("falls back to a blob URL <a download> when FS Access API is missing", async () => {
        delete (window as unknown as { showSaveFilePicker?: unknown }).showSaveFilePicker;
        // Track URL.createObjectURL / revokeObjectURL.
        const created: Blob[] = [];
        // Stashed to restore in the finally below, never invoked as
        // methods — URL.createObjectURL / revokeObjectURL are statics
        // that don't read `this`.
        // oxlint-disable-next-line typescript/unbound-method
        const origCreate = URL.createObjectURL;
        // oxlint-disable-next-line typescript/unbound-method
        const origRevoke = URL.revokeObjectURL;
        URL.createObjectURL = vi.fn((b: Blob) => {
            created.push(b);
            return "blob:fake";
        }) as typeof URL.createObjectURL;
        URL.revokeObjectURL = vi.fn();
        try {
            authFetchMock.mockResolvedValueOnce(
                streamFromChunks([new Uint8Array([1, 2, 3])]),
            );
            await downloadArchive({
                projectId: "p1",
                agentId: "a1",
                paths: ["/x"],
                format: "tar",
                filename: "x.tar",
            });
            expect(created.length).toBe(1);
        } finally {
            URL.createObjectURL = origCreate;
            URL.revokeObjectURL = origRevoke;
        }
    });

    describe("after a broken connection", () => {
        const opts = { projectId: "p1", agentId: "a1", paths: ["/x"], format: "tar" as const, filename: "x.tar" };
        const broken = (id: string) =>
            new Response(
                new ReadableStream<Uint8Array>({
                    start: (c) => c.enqueue(new Uint8Array([9, 9])),
                    pull: (c) => c.error(new TypeError("network error")),
                }, { highWaterMark: 0 }),
                { headers: { "X-Transfer-Id": id } },
            );
        const listed = (status: string, error_message: string) =>
            vi.mocked(listTransfers).mockResolvedValue({ items: [{ id: "ft-1", status, error_message }] } as Awaited<ReturnType<typeof listTransfers>>);

        it("starts again from the beginning, with nothing of the first try", async () => {
            const saved = vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:x");
            URL.revokeObjectURL = vi.fn();
            listed("canceled", "the client disconnected before the transfer was complete");
            authFetchMock
                .mockResolvedValueOnce(broken("ft-1"))
                .mockRejectedValueOnce(new TypeError("Failed to fetch"))
                .mockResolvedValueOnce(streamFromChunks([new Uint8Array([1, 2, 3])], { "X-Transfer-Id": "ft-2" }));
            const onWait = vi.fn();
            expect(await downloadArchive({ ...opts, onWait })).toEqual({ transferId: "ft-2", bytesWritten: 3 });
            expect((nth(saved.mock.calls, 0)[0] as Blob).size).toBe(3);
            expect(onWait.mock.calls).toEqual([[true], [false]]);
        });

        it("does not when somebody canceled it", async () => {
            listed("canceled", "canceled");
            authFetchMock.mockResolvedValueOnce(broken("ft-1"));
            await expect(downloadArchive(opts)).rejects.toThrow("The download was canceled.");
            expect(authFetchMock).toHaveBeenCalledOnce();
        });

        it("gives up after some tries", async () => {
            listed("failed", "the server stopped");
            authFetchMock.mockImplementation(() => Promise.resolve(broken("ft-1")));
            await expect(downloadArchive(opts)).rejects.toThrow("network error");
            expect(authFetchMock).toHaveBeenCalledTimes(4);
        });
    });
});
