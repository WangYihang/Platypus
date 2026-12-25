import { beforeEach, describe, expect, it, vi } from "vitest";

// Every /fs/list request goes through authJSON; replace it with a fake
// server that pages a directory by cursor.
const authJSON = vi.fn();
vi.mock("../lib/auth", () => ({
    authJSON: (path: string) => authJSON(path),
    authFetch: vi.fn(),
    getSession: () => null,
}));

vi.mock("../lib/transfers", () => ({ listTransfers: vi.fn() }));

import { LIST_DIR_AGENT_PAGE_MAX, ListDirAll, ListDirBrowse, ListDirPage } from "./App.web";
import { nth } from "@/lib/list";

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
        expect([...query(nth(authJSON.mock.calls, 0)[0]).keys()]).toEqual(["path"]);
        expect(first).toMatchObject({ nextCursor: "c1", complete: false, paged: true });
        expect(first.entries).toHaveLength(2);

        authJSON.mockResolvedValueOnce({ entries: names(1), complete: true, paged: true });
        const last = await ListDirPage("p", "a", "/big", "c1", 500);
        const q = query(nth(authJSON.mock.calls, 1)[0]);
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

    it("walks a browse snapshot by offset when the agent has one", async () => {
        const max = LIST_DIR_AGENT_PAGE_MAX;
        authJSON
            .mockResolvedValueOnce({ entries: names(3), browse: true, snapshot: "s1", total: 7, has_more: true, paged: true })
            .mockResolvedValueOnce({ entries: names(3, 3), browse: true, snapshot: "s1", total: 7, offset: max, has_more: true })
            .mockResolvedValueOnce({ entries: names(1, 6), browse: true, snapshot: "s1", total: 7, offset: 2 * max });
        const all = await ListDirAll("p", "a", "/big");
        expect(all.map((e) => e.name)).toEqual(names(7).map((e) => e.name));
        const qs = authJSON.mock.calls.map((c) => query(c[0]));
        expect(qs.map((q) => q.get("snapshot"))).toEqual([null, "s1", "s1"]);
        expect(qs.map((q) => q.get("offset"))).toEqual([null, String(max), String(2 * max)]);
        expect(qs.every((q) => q.get("browse") === "1" && q.get("limit") === String(max))).toBe(true);
    });

    it("restarts when the snapshot is rebuilt mid-walk, and gives up rather than truncate", async () => {
        authJSON
            .mockResolvedValueOnce({ entries: names(2), browse: true, snapshot: "s1", total: 3, has_more: true })
            .mockResolvedValueOnce({ entries: names(1, 2), browse: true, snapshot: "s2", total: 3 })
            .mockResolvedValueOnce({ entries: names(3), browse: true, snapshot: "s3", total: 3 });
        expect((await ListDirAll("p", "a", "/d")).map((e) => e.name)).toEqual(names(3).map((e) => e.name));

        authJSON.mockReset();
        authJSON.mockImplementation(async (path: string) => {
            const q = query(path);
            return q.get("snapshot")
                ? { entries: [], browse: true, snapshot: "other", total: 3 }
                : { entries: names(2), browse: true, snapshot: "mine", total: 3, has_more: true };
        });
        await expect(ListDirAll("p", "a", "/d")).rejects.toThrow(/kept changing/);
    });

    it("walks a directory too large to snapshot with name cursors", async () => {
        authJSON
            .mockResolvedValueOnce({ entries: names(2), browse: true, too_large: true, has_more: true })
            .mockResolvedValueOnce({ entries: names(2), next_cursor: "c1", complete: false, paged: true })
            .mockResolvedValueOnce({ entries: names(2, 2), complete: true, paged: true });
        const all = await ListDirAll("p", "a", "/huge");
        expect(all.map((e) => e.name)).toEqual(names(4).map((e) => e.name));
        const qs = authJSON.mock.calls.map((c) => query(c[0]));
        expect(nth(qs, 1).get("browse")).toBeNull();
        expect(nth(qs, 2).get("cursor")).toBe("c1");
    });
});

describe("ListDirBrowse", () => {
    it("sends only the options that are set and maps the snapshot fields", async () => {
        authJSON.mockResolvedValueOnce({
            entries: names(2),
            browse: true,
            snapshot: "s1",
            total: 289113,
            dir_total: 289200,
            offset: 200,
            has_more: true,
            taken_at: "2026-12-16T10:11:12Z",
            paged: true,
            complete: false,
        });
        const page = await ListDirBrowse("p", "a", "/big", {
            snapshot: "s1",
            offset: 200,
            limit: 100,
            sort: "size",
            desc: true,
            dirsFirst: true,
            hideHidden: false,
            q: "log",
        });
        const q = query(nth(authJSON.mock.calls, 0)[0]);
        expect(Object.fromEntries(q)).toEqual({
            path: "/big",
            browse: "1",
            snapshot: "s1",
            offset: "200",
            limit: "100",
            sort: "size",
            desc: "1",
            dirs_first: "1",
            q: "log",
        });
        expect(page).toMatchObject({
            browse: true,
            snapshot: "s1",
            total: 289113,
            dirTotal: 289200,
            offset: 200,
            hasMore: true,
            takenAt: Date.UTC(2026, 11, 16, 10, 11, 12),
            tooLarge: false,
        });
    });

    it("maps a reply from an agent without snapshots", async () => {
        authJSON.mockResolvedValueOnce({ entries: names(1), next_cursor: "c1", paged: true, complete: false });
        const page = await ListDirBrowse("p", "a", "/", { sort: "name" });
        expect(query(nth(authJSON.mock.calls, 0)[0]).get("sort")).toBeNull();
        expect(page).toMatchObject({ browse: false, total: null, takenAt: null, nextCursor: "c1", paged: true });
    });
});
