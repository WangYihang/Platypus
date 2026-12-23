import { describe, expect, it } from "vitest";

import { memberRemovalWarning } from "./memberWarnings";

// The warning before a member is removed: the last member, or an admin of the project; none
// for others.

describe("memberRemovalWarning", () => {
    it("warns when removing the last member", () => {
        const out = memberRemovalWarning({ memberCount: 1, isProjectAdmin: false });
        expect(out).toMatch(/last member/i);
    });

    it("warns when removing a project admin (with others remaining)", () => {
        const out = memberRemovalWarning({ memberCount: 4, isProjectAdmin: true });
        expect(out).toMatch(/admin/i);
    });

    it("returns null for an ordinary operator/viewer removal", () => {
        const out = memberRemovalWarning({ memberCount: 5, isProjectAdmin: false });
        expect(out).toBeNull();
    });

    it("prefers the last-member warning over the admin warning", () => {
        // memberCount of 1 means "this is the only member"; even if
        // they're an admin, the louder fact is that the project will
        // have no members at all.
        const out = memberRemovalWarning({ memberCount: 1, isProjectAdmin: true });
        expect(out).toMatch(/last member/i);
    });
});
