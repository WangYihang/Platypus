import { describe, expect, it } from "vitest";

import { headOf, remoteText, upstreamText } from "./repositories";

describe("repositories", () => {
    it("say what is checked out", () => {
        expect(headOf({ branch: "main", commit: "0123456789abcdef" })).toBe("main");
        expect(headOf({ branch: "", commit: "0123456789abcdef" })).toBe("0123456789 (no branch)");
        expect(headOf({ branch: "", commit: "" })).toBe("Nothing yet");
    });

    it("claim to match the upstream only when that is known", () => {
        expect(upstreamText({ upstream: "origin/main", in_sync: true })).toBe("origin/main, the same at the last fetch");
        expect(upstreamText({ upstream: "origin/main", in_sync: false })).toBe("origin/main, different at the last fetch");
        expect(upstreamText({ upstream: "origin/main" })).toBe("origin/main");
        expect(upstreamText({})).toBeUndefined();
    });

    it("say that a credential was left out", () => {
        expect(remoteText({ name: "origin", url: "https://example.com/a", credential: true })).toBe("origin https://example.com/a (a credential was left out)");
    });
});
