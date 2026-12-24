import { describe, expect, it } from "vitest";

import { ApiError } from "./apiError";
import { codeRefused, codeRefusedText } from "./codeRefused";
import { humanizeError } from "./humanizeError";

const refusal = (body: object, retryAfter?: number) =>
    new ApiError(401, JSON.stringify({ error: "wrong code", code: "second_factor_required", methods: [], ...body }), retryAfter);

describe("a refused code", () => {
    it("is told from other errors", () => {
        expect(codeRefused(refusal({ reason: "missing" }))).toBe(true);
        expect(codeRefused(new ApiError(401, `{"error":"invalid credentials","code":"unauthenticated"}`))).toBe(false);
        expect(codeRefused(new Error("x"))).toBe(false);
    });

    it.each([
        [{ reason: "used" }, undefined, "This code was used already. Wait for the next one."],
        [{ reason: "locked" }, 90, "Too many wrong codes. Wait 1m 30s, or use a recovery code."],
        [{ reason: "locked" }, undefined, "Too many wrong codes. Wait, or use a recovery code."],
        [{ reason: "new_code_wrong" }, undefined, "Wrong code. Is it from the entry you just added?"],
        [{ reason: "new_code_wrong", clock_difference_seconds: -240 }, undefined, /differ by about 4m\./],
        [{ reason: "wrong", server_time: "2026-12-24T14:03:20Z" }, undefined, /clock says \d\d:03:20/],
    ])("says why: %o", (body, retryAfter, text) => {
        expect(codeRefusedText(refusal(body, retryAfter))).toMatch(text);
        expect(humanizeError(refusal(body, retryAfter))).toMatch(text);
    });
});
