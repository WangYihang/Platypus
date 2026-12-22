import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import OSStep from "./OSStep";

describe("<OSStep>", () => {
    it("says why the platforms of the release are missing", () => {
        const step = (limited?: string) => (
            <OSStep
                platforms={{ status: "ready", platforms: [{ os: "linux", arch: "amd64" }], channel: "stable", limited }}
                osList={["linux"]}
                value=""
                onChange={() => {}}
            />
        );
        const { rerender } = render(step());
        expect(screen.queryByText(/server's image/)).not.toBeInTheDocument();
        rerender(step("release downloads are off (--release-url)"));
        expect(screen.getByText(/server's image are offered: release downloads are off/)).toBeInTheDocument();
    });
});
