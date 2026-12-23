import { describe, expect, it } from "vitest";

import { STATUS_LABEL, STATUS_TONE } from "./status";

// The words and tones of a status: "pending" is blue, as it waits to be used and has not
// gone stale; the others are final.

describe("enrollment status maps", () => {
    it("labels each status with the user-friendly word", () => {
        expect(STATUS_LABEL.pending).toBe("Unused");
        expect(STATUS_LABEL.active).toBe("Active");
        expect(STATUS_LABEL.consumed).toBe("Used");
        expect(STATUS_LABEL.expired).toBe("Expired");
        expect(STATUS_LABEL.revoked).toBe("Revoked");
    });

    it("colours pending and active as info — NOT neutral — so 'ready' reads as ready", () => {
        expect(STATUS_TONE.pending).toBe("info");
        expect(STATUS_TONE.active).toBe("info");
    });

    it("keeps consumed=success, expired=warning, revoked=danger", () => {
        expect(STATUS_TONE.consumed).toBe("success");
        expect(STATUS_TONE.expired).toBe("warning");
        expect(STATUS_TONE.revoked).toBe("danger");
    });
});
