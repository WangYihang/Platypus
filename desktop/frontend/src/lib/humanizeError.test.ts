// @vitest-environment jsdom
import { setLanguage } from "@/i18n";
import { ApiError } from "@/lib/apiError";
import { describe, expect, it } from "vitest";
import { humanizeError } from "./humanizeError";

describe("humanizeError — plugin_not_installed", () => {
    // The agent emits "plugin_not_installed: <plugin_id>" whenever a
    // stream type lands at the dispatcher with no claim — typically
    // because the operator's enroll-time baseline allowlist didn't
    // include the wasm plugin that owns the capability. Map that to
    // a one-line action prompt so users don't have to grep for the
    // server log.
    it("maps the bare error to an actionable hint", () => {
        const out = humanizeError(
            new Error("plugin_not_installed: com.platypus.sys-file-read"),
        );
        expect(out).toBe(
            'This action needs the "sys-file-read" plugin. Install it from the Plugins tab.',
        );
    });

    // The marker survives wrapping the agent error in the REST layer
    // ("502: ...") so the parser must look anywhere inside the message.
    it("matches inside an HTTP-shaped error", () => {
        const out = humanizeError(
            new ApiError(502, '{"error":"plugin_not_installed: com.platypus.sys-process-open"}'),
        );
        expect(out).toBe(
            'This action needs the "sys-process-open" plugin. Install it from the Plugins tab.',
        );
    });

    // Non-com.platypus.* publisher should round-trip the full id so
    // the user can find the plugin in the marketplace under the
    // exact name. Today we don't have third-party stream-claiming
    // plugins, but the format is stable.
    it("preserves the full id when the prefix isn't com.platypus.", () => {
        const out = humanizeError(
            new Error("plugin_not_installed: org.example.cool-tool"),
        );
        expect(out).toBe(
            'This action needs the "org.example.cool-tool" plugin. Install it from the Plugins tab.',
        );
    });

    // The mapping is precedence-checked before the generic HTTP path —
    // a plain 502 with this body must NOT fall through to the
    // "Server error (502) — try again in a moment." branch, which
    // would tell the operator to retry an action that can never
    // succeed without first installing a plugin.
    it("wins over the 5xx generic message", () => {
        const out = humanizeError(
            new ApiError(502, '{"error":"plugin_not_installed: com.platypus.sys-tunnel-pull"}'),
        );
        expect(out).not.toMatch(/Server error/i);
    });

    // Sanity: an unrelated error still falls through to the
    // existing handlers. Otherwise a future regression in the parser
    // could swallow real network errors.
    it("ignores unrelated errors", () => {
        expect(humanizeError(new TypeError("Failed to fetch"))).toBe(
            "Cannot reach the server. Check your connection.",
        );
    });
});

// The fallback path used to end in String(e), so anything arriving as
// a plain object — a parsed JSON error body, a rejected non-Error —
// reached the user's toast as the literal "[object Object]". That is
// worse than the raw message this module was written to replace.
describe("humanizeError — offline host", () => {
    it("says the host is offline, not that it no longer exists", () => {
        expect(humanizeError(new ApiError(404, '{"error":"agent a1 not connected","code":"offline"}'))).toMatch(/offline/);
        expect(humanizeError(new ApiError(404, '{"error":"host not found"}'))).toMatch(/no longer exists/);
        expect(humanizeError(new ApiError(429, '{"error":"rpc rate limit exceeded","code":"rate_limited"}', 3))).toBe("Too many requests. Try again in 3s.");
    });
});

describe("humanizeError on non-Error throws", () => {
    it("never renders [object Object]", () => {
        for (const thrown of [
            { error: "insufficient role" },
            { message: "boom" },
            { detail: "nope" },
            { status: 500 },
            {},
            [1, 2, 3],
        ]) {
            expect(humanizeError(thrown)).not.toMatch(/\[object Object\]/);
        }
    });

    it("prefers a message-shaped field over raw JSON", () => {
        expect(humanizeError({ error: "insufficient role" })).toMatch(/insufficient role/i);
        expect(humanizeError({ message: "disk full" })).toMatch(/disk full/i);
    });

    it("falls back to something actionable when the object carries nothing", () => {
        const out = humanizeError({});
        expect(out.trim()).not.toBe("");
        expect(out).not.toMatch(/\[object Object\]/);
    });

    it("handles null, undefined and circular objects without throwing", () => {
        const circular: Record<string, unknown> = {};
        circular.self = circular;
        for (const thrown of [null, undefined, circular]) {
            expect(() => humanizeError(thrown)).not.toThrow();
            expect(humanizeError(thrown).trim()).not.toBe("");
        }
    });

    // plugin_not_installed detection reads the same text. An object-
    // shaped error used to stringify to "[object Object]" before the
    // regex ran, so the marker could never match and the operator got
    // a generic message instead of "install this plugin".
    it("still detects plugin_not_installed inside an object-shaped error", () => {
        const out = humanizeError({ error: "plugin_not_installed: sys-file-read" });
        expect(out).toMatch(/sys-file-read/i);
    });
});

describe("humanizeError — by the server's code", () => {
    const full = () => new ApiError(409, '{"error":"a file scan is running already (job 7)","code":"already_running"}');

    it("keeps the server's own text in English", () => {
        expect(humanizeError(full())).toBe("Conflict: a file scan is running already (job 7).");
    });

    it("does not capitalise an address", () => {
        expect(humanizeError(new ApiError(400, '{"error":"http:// is not allowed","code":"invalid_argument"}'))).toBe("http:// is not allowed");
    });

    it("says it in Chinese by the code, and keeps a text without one", async () => {
        await setLanguage("zh-CN");
        try {
            expect(humanizeError(full())).toBe("已经有一个这样的任务在运行。");
            expect(humanizeError(new ApiError(400, '{"error":"name: at most 64 characters","code":"invalid_argument"}'))).toBe("Name: at most 64 characters");
            expect(humanizeError(new ApiError(400, '{"error":"the URL must not contain a # part","code":"invalid_argument"}'))).toBe("URL 不能包含 # 部分");
        } finally {
            await setLanguage("en-US");
        }
    });
});

it.each(["Failed to fetch", "network error", "Error in input stream", "Load failed"])("says in the user's language that the connection broke: %s", (sent) => {
    expect(humanizeError(new TypeError(sent))).toBe("Cannot reach the server. Check your connection.");
    // What a host says about its own network stays.
    expect(humanizeError(new ApiError(400, '{"error":"network error"}'))).toBe("Network error");
});
