import { describe, expect, it } from "vitest";

import { compareVersions, updateKey } from "./pluginVersions";

describe("compareVersions", () => {
    it("compares as semver, not as text", () => {
        expect(compareVersions("1.10.0", "1.9.0")).toBeGreaterThan(0);
        expect(compareVersions("1.9.0", "1.10.0")).toBeLessThan(0);
        expect(compareVersions("v2.0.0", "2.0.0")).toBe(0);
        expect(compareVersions("2.0.0-rc.1", "2.0.0")).toBeLessThan(0);
        expect(compareVersions("2.0.0", "2.0.0-rc.1")).toBeGreaterThan(0);
        expect(compareVersions("1.0", "1.0.0")).toBe(0);
    });
});

describe("updateKey", () => {
    it("ignores the case of the key id", () => {
        expect(updateKey("x", "ABCD")).toBe(updateKey("x", "abcd"));
    });
});
