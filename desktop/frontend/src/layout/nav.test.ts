import { describe, expect, it } from "vitest";

import { PROJECT_NAV, activePage, allPages, isHostID, sameSectionHref } from "./nav";

describe("navigation", () => {
    it("has the seven project tabs", () => {
        expect(PROJECT_NAV.map((p) => p.label)).toEqual([
            "Overview",
            "Hosts",
            "Alerts",
            "Activity",
            "Security",
            "Inventory",
            "Settings",
        ]);
    });

    it("finds the active tab and sub-tab", () => {
        const hosts = PROJECT_NAV.find((p) => p.path === "hosts")!;
        const sub = (path: string) => activePage(hosts.children!, path)?.label;
        expect(sub("hosts")).toBe("Hosts");
        expect(sub("hosts/h1/info")).toBe("Hosts");
        expect(sub("hosts/topology")).toBe("Topology");
        expect(sub("hosts/enrollment/tokens")).toBe("Enrollment");
        expect(activePage(PROJECT_NAV, "hosts-x")).toBeUndefined();
    });

    it("keeps the section when the project changes, and drops the item", () => {
        const to = (path: string) => sameSectionHref("b", path);
        expect(to("/projects/a/hosts/h1/files")).toBe("/projects/b/hosts");
        expect(to("/projects/a/hosts/enrollment/tokens")).toBe("/projects/b/hosts/enrollment/tokens");
        expect(to("/projects/a/settings/members")).toBe("/projects/b/settings/members");
        expect(to("/projects")).toBe("/projects/b/overview");
    });

    it("tells hosts from the sub-tabs beside them", () => {
        expect(["topology", "archived", "enrollment", "", undefined].some(isHostID)).toBe(false);
        expect(isHostID("8f0c")).toBe(true);
    });

    it("lists every page once", () => {
        const paths = allPages(PROJECT_NAV).map((p) => p.path);
        expect(new Set(paths).size).toBe(paths.length);
    });
});
