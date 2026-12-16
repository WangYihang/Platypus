import { beforeEach, describe, expect, it, vi } from "vitest";

// Every /fs/list request goes through authJSON; replace it with a fake
// server that pages a directory by cursor.
const authJSON = vi.fn();
vi.mock("../lib/auth", () => ({
    authJSON: (path: string) => authJSON(path),
    authFetch: vi.fn(),
    getSession: () => null,
}));

import { LIST_DIR_AGENT_PAGE_MAX, ListDirAll, ListDirPage } from "./App.web";

function names(n: number, from = 0) {
    return Array.from({ length: n }, (_, i) => ({
        name: `f${String(from + i).padStart(5, "0")}`,
        mode: 0o644,
        size: 1,
        mtime_unix_nano: 0,
    }));
}

function query(path: string) {
    return new URL(path, "http://x").searchParams;
}

beforeEach(() => authJSON.mockReset());

describe("ListDirPage", () => {
    it("sends cursor and limit only when set and maps the paging fields", async () => {
        authJSON.mockResolvedValueOnce({ entries: names(2), next_cursor: "c1", complete: false, paged: true });
        const first = await ListDirPage("p", "a", "/big");
        expect([...query(authJSON.mock.calls[0][0]).keys()]).toEqual(["path"]);
        expect(first).toMatchObject({ nextCursor: "c1", complete: false, paged: true });
        expect(first.entries).toHaveLength(2);

        authJSON.mockResolvedValueOnce({ entries: names(1), complete: true, paged: true });
        const last = await ListDirPage("p", "a", "/big", "c1", 500);
        const q = query(authJSON.mock.calls[1][0]);
        expect(q.get("cursor")).toBe("c1");
        expect(q.get("limit")).toBe("500");
        expect(last).toMatchObject({ nextCursor: "", complete: true });
    });

    it("treats a server without paging fields as complete unless it hit the cap", async () => {
        authJSON.mockResolvedValueOnce({ entries: names(3) });
        expect((await ListDirPage("p", "a", "/")).complete).toBe(true);
        authJSON.mockResolvedValueOnce({ entries: names(LIST_DIR_AGENT_PAGE_MAX) });
        const cut = await ListDirPage("p", "a", "/");
        expect(cut.complete).toBe(false);
        expect(cut.paged).toBe(false);
    });
});

describe("ListDirAll", () => {
    it("follows next_cursor to the end", async () => {
        authJSON
            .mockResolvedValueOnce({ entries: names(3), next_cursor: "c1", complete: false, paged: true })
            .mockResolvedValueOnce({ entries: names(3, 3), next_cursor: "c2", complete: false, paged: true })
            .mockResolvedValueOnce({ entries: names(1, 6), complete: true, paged: true });
        const all = await ListDirAll("p", "a", "/big");
        expect(all.map((e) => e.name)).toEqual(names(7).map((e) => e.name));
        expect(authJSON.mock.calls.map((c) => query(c[0]).get("cursor"))).toEqual([null, "c1", "c2"]);
    });

    it("refuses a listing an agent cut and cannot continue", async () => {
        authJSON.mockResolvedValueOnce({ entries: names(4), complete: false, paged: false });
        await expect(ListDirAll("p", "a", "/big")).rejects.toThrow(/cannot list the rest/);
    });
});
