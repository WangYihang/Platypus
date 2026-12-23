import { describe, expect, it } from "vitest";

// The agent decides which capabilities exist.
import manifest from "../../../../internal/pluginbundle/manifest.go?raw";
import { CAPABILITY_COLLECTIONS, capabilityMeta } from "./capabilities";
import { nth } from "@/lib/list";

const families = [...manifest.matchAll(/CapabilityID = "([^"]+)"/g)].map((m) => nth(m, 1));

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
