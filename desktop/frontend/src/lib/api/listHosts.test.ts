// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { login } from "@/lib/auth";
import { nth } from "@/lib/list";

import { listHosts } from "./hosts";
import { fetchRest, pagePath } from "./paging";

// The host list is paged on the server (#518): listHosts walks every
// page, and an unchanged list costs one 304 on the first page.
describe("listHosts", () => {
    const fetchMock = vi.fn();
    beforeEach(async () => {
        localStorage.clear();
        vi.stubGlobal("fetch", fetchMock);
        fetchMock.mockReset();
        fetchMock.mockResolvedValueOnce(
            new Response(
                JSON.stringify({
                    session_token: "tok",
                    token_id: "t1",
                    expires_at: "2099-01-01T00:00:00Z",
                    idle_expires_at: "2099-01-01T00:00:00Z",
                    user: { id: "u1", username: "admin", role: "admin" },
                }),
                { status: 200 },
            ),
        );
        await login("http://srv.test", "admin", "pw");
    });
    afterEach(() => {
        vi.unstubAllGlobals();
    });

    const url = (call: number) => String(nth(fetchMock.mock.calls, call)[0]);
    const page = (ids: string[], next?: string, etag?: string) =>
        new Response(JSON.stringify({ hosts: ids.map((id) => ({ id })), next_cursor: next }), {
            status: 200,
            headers: etag ? { ETag: etag } : {},
        });

    it("walks every page, then answers an unchanged list from one 304", async () => {
        fetchMock.mockResolvedValueOnce(page(["a", "b"], "c1", '"v1"'));
        fetchMock.mockResolvedValueOnce(page(["b", "c"], "c2"));
        fetchMock.mockResolvedValueOnce(page(["d"]));
        const first = await listHosts("p");
        expect(first.map((h) => h.id)).toEqual(["a", "b", "c", "d"]);
        expect(url(1)).toBe("http://srv.test/api/v1/projects/p/hosts?limit=200");
        expect(url(2)).toBe("http://srv.test/api/v1/projects/p/hosts?limit=200&cursor=c1");
        expect(url(3)).toBe("http://srv.test/api/v1/projects/p/hosts?limit=200&cursor=c2");

        fetchMock.mockResolvedValueOnce(new Response(null, { status: 304, headers: { ETag: '"v1"' } }));
        const second = await listHosts("p");
        expect(fetchMock).toHaveBeenCalledTimes(5);
        expect(second).toBe(first);

        fetchMock.mockResolvedValueOnce(page(["z"], undefined, '"v2"'));
        const third = await listHosts("p");
        expect(third.map((h) => h.id)).toEqual(["z"]);
    });
});

describe("paging helpers", () => {
    it("pagePath adds limit and cursor after any query string", () => {
        expect(pagePath("/x")).toBe("/x");
        expect(pagePath("/x", { limit: 10 })).toBe("/x?limit=10");
        expect(pagePath("/x?a=1", { cursor: "c/+" })).toBe("/x?a=1&cursor=c%2F%2B");
    });

    it("fetchRest follows next_cursor to the end", async () => {
        const fetchPage = vi.fn(async (cursor: string) =>
            cursor === "1" ? { items: [{ id: "b" }], next_cursor: "2" } : { items: [{ id: "c" }] },
        );
        const all = await fetchRest({ items: [{ id: "a" }], next_cursor: "1" }, fetchPage);
        expect(all.map((r) => r.id)).toEqual(["a", "b", "c"]);
        expect(fetchPage).toHaveBeenCalledTimes(2);
    });
});
