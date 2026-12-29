import { expect, it, vi } from "vitest";

import { fetchRecordingCastBlob } from "./recordings";

const { authFetch } = vi.hoisted(() => ({ authFetch: vi.fn() }));
vi.mock("../auth", async (original) => ({ ...(await original<object>()), authFetch }));

it("asks past the browser's cache when it has an empty recording", async () => {
    authFetch.mockResolvedValueOnce(new Response("")).mockResolvedValueOnce(new Response("{}"));
    expect(await (await fetchRecordingCastBlob("p", "r")).text()).toBe("{}");
    expect(authFetch.mock.calls).toEqual([
        ["/api/v1/projects/p/recordings/r/cast", { cache: undefined }],
        ["/api/v1/projects/p/recordings/r/cast", { cache: "reload" }],
    ]);
});
