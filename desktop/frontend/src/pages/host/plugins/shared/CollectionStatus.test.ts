// @vitest-environment jsdom
import { describe, expect, it } from "vitest";

import type { InventoryKindStatus } from "../../../../lib/api";
import { statusParts } from "./CollectionStatus";

function status(over: Partial<InventoryKindStatus>): InventoryKindStatus {
    return {
        kind: "environment",
        plugin_id: "",
        interval_seconds: 86400,
        auto_collect: true,
        last_attempt_unix: 0,
        last_success_unix: 0,
        consecutive_failures: 0,
        next_run_unix: 0,
        ...over,
    };
}

describe("statusParts", () => {
    const now = Math.floor(Date.now() / 1000);

    it("describes a host never collected", () => {
        expect(statusParts(status({ next_run_unix: now }), 86400, true)).toEqual([
            "Not collected yet",
            "next collection due now",
        ]);
    });

    it("names the trigger of the last success", () => {
        const parts = statusParts(
            status({ last_attempt_unix: now - 120, last_success_unix: now - 120, last_trigger: "connect" }),
            86400,
            true,
        );
        expect(parts[0]).toBe("Last collected 2 minutes ago on connect");
    });

    it("explains why nothing is scheduled", () => {
        expect(statusParts(status({ auto_collect: false }), 86400, true)).toContain(
            "automatic collection is off for this host",
        );
        expect(statusParts(status({}), 0, true)).toContain("scheduled collection is off");
        expect(statusParts(status({ next_run_unix: now + 60 }), 86400, false)).toContain(
            "next collection when the host is online",
        );
    });
});
