// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from "vitest";

import { FakeUploadServer, refuse } from "../test/fakeUploadServer";

let server: FakeUploadServer;
let active = "s1";
vi.mock("./auth", () => ({
    authFetchOn: (id: string, path: string, init?: RequestInit) => server.fetch(id, path, init),
}));
vi.mock("./servers", () => ({ getActiveServerId: () => active }));

import { uploadFile } from "./file-upload";

const MiB = 1024 * 1024;
const file = (size: number) => new File([new Uint8Array(size).fill(1)], "f.bin");
const opts = (size: number) => ({ projectId: "p 1", agentId: "a", path: "/d/a +b.bin", file: file(size) });

beforeEach(() => {
    active = "s1";
    server = new FakeUploadServer(8 * MiB);
});

describe("uploadFile", () => {
    it("sends a small file in one request", async () => {
        expect(await uploadFile(opts(8 * MiB))).toBe(true);
        expect(server.calls).toEqual(["PUT /upload"]);
        expect(server.files.get("/d/a +b.bin")).toHaveLength(8 * MiB);
    });

    it("sends a larger one in parts, to the server it started on", async () => {
        server.before = (method) => {
            if (method === "PUT") active = "s2"; // the user looks at another one
        };
        expect(await uploadFile(opts(8 * MiB + 1))).toBe(true);
        expect(server.calls.filter((c) => c.startsWith("PUT"))).toEqual(["PUT /uploads/t1@0", `PUT /uploads/t1@${8 * MiB}`]);
        expect([...server.servers]).toEqual(["s1"]);
    });

    it.each([
        ["agent", () => refuse(409, "needs_agent_upgrade")],
        ["server", () => refuse(404, "not_found", { path: "/x" })],
    ])("falls back to one request for an older %s", async (_, error) => {
        server.before = (_method, path) => {
            if (path === "/uploads") throw error();
        };
        expect(await uploadFile(opts(9 * MiB))).toBe(true);
        expect(server.calls).toEqual(["POST /uploads", "PUT /upload"]);
    });

    it("does not fall back when the upload is refused", async () => {
        server.before = () => {
            throw refuse(404, "not_found");
        };
        await expect(uploadFile(opts(9 * MiB))).rejects.toThrow();
        expect(server.calls).toEqual(["POST /uploads"]);
    });

    it("asks before a small file replaces one", async () => {
        server.files.set("/d/a +b.bin", new Uint8Array(3));
        const confirmReplace = vi.fn().mockResolvedValue(false);
        expect(await uploadFile({ ...opts(5), confirmReplace })).toBe(false);
        expect(confirmReplace).toHaveBeenCalledWith({
            path: "/d/a +b.bin", target: { size: 3, modified_at: new Date(1.7e12).toISOString() }, changed: false,
        });
        expect(server.files.get("/d/a +b.bin")).toHaveLength(3);
        confirmReplace.mockResolvedValue(true);
        expect(await uploadFile({ ...opts(5), confirmReplace })).toBe(true);
        expect(server.files.get("/d/a +b.bin")).toHaveLength(5);
    });

    it.each([5, 9 * MiB])("says which file a link leads to, for %i bytes", async (size) => {
        server.links.set("/d/a +b.bin", "/etc/real");
        server.files.set("/etc/real", new Uint8Array(3));
        const confirmReplace = vi.fn().mockResolvedValue(true);
        expect(await uploadFile({ ...opts(size), confirmReplace })).toBe(true);
        expect(confirmReplace).toHaveBeenCalledTimes(1);
        expect(confirmReplace.mock.calls[0]?.[0]).toMatchObject({ path: "/d/a +b.bin", target: { link_to: "/etc/real" } });
        expect(server.files.get("/etc/real")).toHaveLength(size);
    });

    it.each([5, 9 * MiB])("fails without a question when a link leads to no file, for %i bytes", async (size) => {
        server.links.set("/d/a +b.bin", "/etc/gone");
        const confirmReplace = vi.fn();
        await expect(uploadFile({ ...opts(size), confirmReplace })).rejects.toThrow();
        expect(confirmReplace).not.toHaveBeenCalled();
        expect(server.files.size).toBe(0);
    });

    it("does not ask when nothing is there", async () => {
        const confirmReplace = vi.fn();
        await uploadFile({ ...opts(5), confirmReplace });
        expect(confirmReplace).not.toHaveBeenCalled();
    });

    it("fails when the host confirms fewer bytes", async () => {
        const real = server.fetch;
        server.fetch = async (...a) => {
            await real(...a);
            return new Response(JSON.stringify({ bytes_written: 4 }));
        };
        await expect(uploadFile(opts(5))).rejects.toThrow(/4 of 5 bytes/);
    });
});
