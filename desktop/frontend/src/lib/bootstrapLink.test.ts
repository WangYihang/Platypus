// @vitest-environment jsdom
import { describe, expect, it } from "vitest";
import { bootstrapSecretFromHash, readBootstrapSecret } from "./bootstrapLink";

describe("bootstrapSecretFromHash", () => {
    it("reads the secret from the fragment", () => {
        expect(bootstrapSecretFromHash("#bootstrap=abc123")).toBe("abc123");
        expect(bootstrapSecretFromHash("bootstrap=abc123")).toBe("abc123");
    });
    it("ignores other fragments and junk", () => {
        expect(bootstrapSecretFromHash("")).toBeNull();
        expect(bootstrapSecretFromHash("#section")).toBeNull();
        expect(bootstrapSecretFromHash("#bootstrap=")).toBeNull();
        expect(bootstrapSecretFromHash("#bootstrap=<script>")).toBeNull();
    });
});

describe("readBootstrapSecret", () => {
    it("strips the fragment after reading it", () => {
        window.history.replaceState(null, "", "/login?x=1#bootstrap=s3cret");
        expect(readBootstrapSecret()).toBe("s3cret");
        expect(window.location.hash).toBe("");
        expect(window.location.search).toBe("?x=1");
    });
});
