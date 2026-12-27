import { expect, it, vi } from "vitest";

import { getInventoryStatus } from "./hosts";

const authJSON = vi.hoisted(() => vi.fn());
vi.mock("../auth", async (orig) => ({ ...(await orig<typeof import("../auth")>()), authJSON }));

it("takes the status of a server before v2.9.0, which names no readings and actions", async () => {
    authJSON.mockResolvedValue({ kinds: [] });
    expect(await getInventoryStatus("p1", "h1")).toEqual({ kinds: [], reads: [], actions: [] });
});
