import { describe, expect, it } from "vitest";

import { ApiError, deniedPermission, isForbidden, statusOf } from "./apiError";
import { humanizeError } from "./humanizeError";

const refused = (status: number, body: object) => new ApiError(status, JSON.stringify(body));

describe("ApiError", () => {
    it("carries the status, the code, its fields and the text for people", () => {
        const e = refused(403, { error: "insufficient role", code: "forbidden", permission: "admin:users" });
        expect(e).toMatchObject({ status: 403, code: "forbidden", message: "insufficient role" });
        expect(isForbidden(e)).toBe(true);
        expect(deniedPermission(e)).toBe("admin:users");
    });

    it("has a status to go by when the body is no JSON", () => {
        expect(new ApiError(502, "agent: no such file").message).toBe("agent: no such file");
        for (const body of ["", "<html><body>Bad gateway</body></html>", "null"]) {
            const e = new ApiError(502, body);
            expect(e.code).toBeUndefined();
            expect(humanizeError(e)).toBe("Server error (502) — try again in a moment.");
        }
        expect(statusOf(new Error("404: not one of ours"))).toBeUndefined();
    });
});

describe("humanizeError by code", () => {
    it("does not ask to retry what the server is not set up for", () => {
        const text = humanizeError(refused(503, { error: "recording disabled", code: "not_configured" }));
        expect(text).toBe("This server is not set up for that: recording disabled.");
    });

    it("shows what the agent said, also when it reads like a network error", () => {
        expect(humanizeError(refused(502, { error: "permission denied", code: "upstream" }))).toBe("Permission denied");
        expect(humanizeError(refused(502, { error: "dial: ECONNREFUSED", code: "upstream" }))).toBe("Dial: ECONNREFUSED");
    });

    it("keeps to the status for a code it does not know", () => {
        expect(humanizeError(refused(409, { error: "taken", code: "from_the_future" }))).toBe("Conflict: taken.");
        expect(humanizeError(refused(500, { error: "internal server error", code: "internal" }))).toMatch(/^Server error \(500\)/);
    });
});
