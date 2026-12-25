// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const authFetch = vi.fn();
vi.mock("../lib/auth", () => ({
    authFetchOn: (_server: string, path: string, init: RequestInit) => authFetch(path, init),
    authJSON: vi.fn(),
    getSession: () => ({ serverURL: "http://x", sessionToken: "t" }),
}));

vi.mock("../lib/servers", () => ({ getActiveServerId: () => "s" }));

vi.mock("../lib/transfers", () => ({ listTransfers: vi.fn() }));

import { PickFileToUpload, UploadFile, WriteFile } from "./App.web";

const reply = (bytes: number) => new Response(JSON.stringify({ bytes_written: bytes }), { status: 200 });

function request(call = 0) {
    const [path, init] = authFetch.mock.calls[call] as [string, RequestInit];
    return { url: new URL(path, "http://x"), init };
}

// More than the 256 KiB pieces these calls once sent, each of which
// overwrote the one before (#567).
const SIZE = 300 * 1024;

beforeEach(() => {
    authFetch.mockReset();
});
afterEach(() => document.body.replaceChildren());

describe("UploadFile", () => {
    async function pick(file: File): Promise<string> {
        const picked = PickFileToUpload();
        const input = document.querySelector("input[type=file]") as HTMLInputElement;
        Object.defineProperty(input, "files", { value: [file] });
        input.dispatchEvent(new Event("change"));
        return picked;
    }

    it("sends the picked file in one upload, unread", async () => {
        const file = new File([new Uint8Array(SIZE)], "big.bin");
        const token = await pick(file);
        // The file browser names the remote file by the token's basename.
        expect(token.split("/").pop()).toBe("big.bin");

        authFetch.mockRejectedValueOnce(new Error("no such file")).mockResolvedValueOnce(reply(SIZE));
        expect(await UploadFile("p", "a", "/tmp/big.bin", token)).toBe(true);
        expect(authFetch).toHaveBeenCalledTimes(2);
        expect(request().url.pathname).toBe("/api/v1/projects/p/agents/a/fs/stat");
        const { url, init } = request(1);
        expect(url.pathname).toBe("/api/v1/projects/p/agents/a/fs/upload");
        expect(url.searchParams.get("path")).toBe("/tmp/big.bin");
        expect(url.searchParams.has("append")).toBe(false);
        expect(init.body).toBe(file);
    });
});

describe("WriteFile", () => {
    it("sends everything in one request", async () => {
        authFetch.mockResolvedValueOnce(reply(SIZE));
        await WriteFile("p", "a", "/tmp/f", new Uint8Array(SIZE));
        expect(authFetch).toHaveBeenCalledTimes(1);
        const { url, init } = request();
        expect(url.pathname).toBe("/api/v1/projects/p/agents/a/fs/upload");
        expect(url.searchParams.has("append")).toBe(false);
        expect((init.body as File).size).toBe(SIZE);
    });

    it("fails when the host wrote less", async () => {
        authFetch.mockResolvedValueOnce(reply(5));
        await expect(WriteFile("p", "a", "/tmp/f", new Uint8Array(6))).rejects.toThrow(/5 of 6 bytes/);
    });
});
