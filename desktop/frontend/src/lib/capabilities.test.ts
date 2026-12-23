import { readFileSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";

import { CAPABILITY_COLLECTIONS, capabilityMeta } from "./capabilities";

// The agent decides which capabilities exist.
const manifest = readFileSync(path.resolve(import.meta.dirname, "../../../../internal/pluginbundle/manifest.go"), "utf8");
const families = [...manifest.matchAll(/CapabilityID = "([^"]+)"/g)].map((m) => m[1]);

describe("capabilities", () => {
    it("finds the agent's list", () => {
        expect(families).toContain("fs.read");
    });

    it.each(families)("describes %s", (family) => {
        expect(capabilityMeta(family).label).not.toBe(family);
    });

    it("grants all of them with full access", () => {
        const full = CAPABILITY_COLLECTIONS.find((c) => c.id === "full")!;
        expect([...full.families].sort()).toEqual([...families].sort());
    });
});
