import { describe, expect, it } from "vitest";

import {
    FLEET_POLL_PENDING_MS,
    FLEET_POLL_PUSHED_MS,
    FLEET_POLL_UNPUSHED_MS,
    fleetHasPending,
    fleetPollInterval,
} from "./fleetPolling";

describe("fleetPollInterval", () => {
    it("polls fast while something is pending, slowly otherwise", () => {
        expect(fleetPollInterval({ pending: true, pushed: true })).toBe(FLEET_POLL_PENDING_MS);
        expect(fleetPollInterval({ pending: true, pushed: false })).toBe(FLEET_POLL_PENDING_MS);
        expect(fleetPollInterval({ pending: false, pushed: true })).toBe(FLEET_POLL_PUSHED_MS);
        expect(fleetPollInterval({ pending: false, pushed: false })).toBe(FLEET_POLL_UNPUSHED_MS);
        expect(FLEET_POLL_UNPUSHED_MS).toBeGreaterThanOrEqual(15_000);
        expect(FLEET_POLL_PUSHED_MS).toBeLessThanOrEqual(30_000);
    });
});

describe("fleetHasPending", () => {
    it("counts unconsumed pending installs and hosts awaiting approval", () => {
        expect(fleetHasPending(undefined, undefined)).toBe(false);
        expect(fleetHasPending([{ approval_status: "approved" }], [{ status: "pending", consumed_at: "x" }])).toBe(false);
        expect(fleetHasPending([], [{ status: "pending" }])).toBe(true);
        expect(fleetHasPending([{ approval_status: "pending" }], [])).toBe(true);
    });
});
