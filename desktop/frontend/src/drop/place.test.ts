import { expect, it, vi } from "vitest";

const authFetch = vi.hoisted(() => vi.fn());
vi.mock("@/lib/auth", () => ({ authFetch }));

import { findPlace } from "./place";

it("does not ask the server about a terminal that still waits for the host", async () => {
    await expect(findPlace("p1", "")).rejects.toThrow("not open yet");
    expect(authFetch).not.toHaveBeenCalled();
});
