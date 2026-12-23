import { QueryObserver } from "@tanstack/react-query";
import { expect, it, vi } from "vitest";

import { ApiError } from "@/lib/apiError";
import { qk } from "@/lib/queryKeys";

import { newQueryClient } from "./client";

// A page that has shown host and then gets error for it.
async function poll(error: ApiError) {
    const client = newQueryClient();
    const projects = vi.fn(async () => [] as unknown[]);
    const unwatch = new QueryObserver(client, { queryKey: qk.projects(), queryFn: projects }).subscribe(() => undefined);
    const host = vi.fn(async () => ({ hostname: "web-1" }));
    const page = new QueryObserver(client, { queryKey: qk.host("p1", "h1"), queryFn: host, retry: false });
    const leave = page.subscribe(() => undefined);
    await vi.waitFor(() => expect(page.getCurrentResult().data).toEqual({ hostname: "web-1" }));
    expect(projects).toHaveBeenCalledTimes(1);
    host.mockRejectedValue(error);
    await page.refetch();
    const { data, isLoadingError } = page.getCurrentResult();
    unwatch();
    leave();
    return { data, isLoadingError, projectsRead: projects.mock.calls.length };
}

it("forgets what is not there any more, and asks which projects are left", async () => {
    expect(await poll(new ApiError(404, '{"error":"host not found","code":"not_found"}'))).toEqual({
        data: undefined,
        isLoadingError: true,
        projectsRead: 2,
    });
});

it("keeps what an offline host said last", async () => {
    expect(await poll(new ApiError(404, '{"error":"agent a1 not connected","code":"offline"}'))).toEqual({
        data: { hostname: "web-1" },
        isLoadingError: false,
        projectsRead: 1,
    });
});
