import { expect, it } from "vitest";
import { render } from "@testing-library/react";

import { NEW_ROLE } from "./document";
import { allPermissions } from "./levels";
import Summary from "./Summary";
import { LEVELS } from "./testLevels";

// Somebody else's document is judged by its summary.
it("tells of every permission that allows something", () => {
    const levels = { ...LEVELS, one_by_one: ["hosts:exec", "projects:secrets"] };
    const text = (permissions: string[]) => {
        const { container, unmount } = render(
            <Summary doc={{ ...NEW_ROLE, permissions }} levels={levels} held={new Set()} describe={(p) => `about ${p}`} projectNames={new Map()} from={undefined} />,
        );
        const said = container.textContent;
        unmount();
        return said;
    };
    // An unused permission allows nothing and says nothing.
    const without = text(["enrollment:issue"]);
    for (const p of allPermissions(levels).filter((p) => !levels.unused.includes(p))) {
        expect(text([p, "enrollment:issue"]), p).not.toBe(without);
    }
    expect(text(["admin:users"])).toContain("about admin:users (admin:users)");
});
