// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { authJSONRevalidated, login } from "./auth";
import { nth } from "@/lib/list";

// authJSONRevalidated sends the last ETag and hands back the kept body
// on 304, so an unchanged host list costs no body and no re-render.
describe("authJSONRevalidated", () => {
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

    const sentIfNoneMatch = (call: number) =>
        new Headers((nth(fetchMock.mock.calls, call)[1] as RequestInit).headers).get("If-None-Match");

    it("revalidates with the last ETag and reuses the body on 304", async () => {
        fetchMock.mockResolvedValueOnce(
            new Response(JSON.stringify({ hosts: [{ id: "h1" }] }), {
                status: 200,
                headers: { ETag: '"v1"' },
            }),
        );
        const first = await authJSONRevalidated<{ hosts: { id: string }[] }>("/api/v1/projects/p/hosts");
        expect(sentIfNoneMatch(1)).toBeNull();

        fetchMock.mockResolvedValueOnce(new Response(null, { status: 304, headers: { ETag: '"v1"' } }));
        const second = await authJSONRevalidated<{ hosts: { id: string }[] }>("/api/v1/projects/p/hosts");
        expect(sentIfNoneMatch(2)).toBe('"v1"');
        expect(second).toBe(first);

        fetchMock.mockResolvedValueOnce(
            new Response(JSON.stringify({ hosts: [] }), { status: 200, headers: { ETag: '"v2"' } }),
        );
        const third = await authJSONRevalidated<{ hosts: unknown[] }>("/api/v1/projects/p/hosts");
        expect(sentIfNoneMatch(3)).toBe('"v1"');
        expect(third.hosts).toEqual([]);

        // Another path has its own ETag.
        fetchMock.mockResolvedValueOnce(new Response(JSON.stringify({ hosts: [] }), { status: 200 }));
        await authJSONRevalidated("/api/v1/projects/q/hosts");
        expect(sentIfNoneMatch(4)).toBeNull();
    });
});
