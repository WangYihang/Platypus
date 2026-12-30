import { describe, expect, it } from "vitest";

import type { Permission } from "@/lib/permissions";
import { accessAs } from "@/testing/access";

import { GLOBAL_NAV, PROJECT_NAV, activePage, allPages, isHostID, mayOpen, sameSectionHref, subTabs } from "./nav";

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

    it("leaves out what the caller may not use", () => {
        const hidden = (role: string | Permission[]) =>
            [...allPages(PROJECT_NAV), ...allPages(GLOBAL_NAV)].filter((p) => !mayOpen(accessAs(role), p)).map((p) => p.label);
        const admins = ["Admin", "Users", "Access control", "Server settings", "Server channels", "Activity", "Plugin publishers", "Protections", "Server status"];
        // They have activity:read, and as members of a project not on the server.
        const toReaders = admins.filter((label) => label !== "Activity");
        const enroll = ["Install commands", "Join keys", "Enrollment tokens"];
        expect(hidden("admin")).toEqual([]);
        expect(hidden("operator")).toEqual([...enroll, "Channels", "Data collection", "Displays", ...toReaders]);
        expect(hidden("viewer")).toEqual([...enroll, "Channels", "Logs", "Tasks", "Scripts", "Data collection", "Displays", ...toReaders]);
        expect(hidden(["hosts:enroll", "admin:users"])).toEqual(["Channels", "Logs", "Tasks", "Scripts", "Data collection", "Displays", ...admins.slice(2)]);
    });

    it("finds the active tab and sub-tab", () => {
        const hosts = PROJECT_NAV.find((p) => p.path === "hosts")!;
        const sub = (path: string) => activePage(subTabs(hosts), path)?.label;
        expect(subTabs(hosts).map((p) => p.label)).toEqual(["Hosts", "Enrollment", "Archived"]);
        expect(sub("hosts")).toBe("Hosts");
        expect(sub("hosts/h1/info")).toBe("Hosts");
        // A view of the hosts, not a sub-tab.
        expect(sub("hosts/topology")).toBe("Hosts");
        expect(sub("hosts/map")).toBe("Hosts");
        expect(sub("hosts/archived")).toBe("Archived");
        expect(sub("hosts/enrollment/tokens")).toBe("Enrollment");
        expect(activePage(PROJECT_NAV, "hosts-x")).toBeUndefined();
    });

    it("keeps the section when the project changes, and drops the item", () => {
        const to = (path: string) => sameSectionHref("b", path);
        expect(to("/projects/a/hosts/h1/files")).toBe("/projects/b/hosts");
        expect(to("/projects/a/hosts/enrollment/tokens")).toBe("/projects/b/hosts/enrollment/tokens");
        expect(to("/projects/a/hosts/topology")).toBe("/projects/b/hosts/topology");
        expect(to("/projects/a/settings/members")).toBe("/projects/b/settings/members");
        expect(to("/projects")).toBe("/projects/b/overview");
    });

    it("tells hosts from the pages beside them", () => {
        expect(["topology", "map", "archived", "enrollment", "", undefined].some(isHostID)).toBe(false);
        expect(isHostID("8f0c")).toBe(true);
    });

    it("finds the channels by webhook", () => {
        const found = allPages(PROJECT_NAV).filter((p) => p.keywords?.includes("webhook"));
        expect(found.map((p) => p.path)).toEqual(["alerts/channels"]);
    });

    it("lists every page once", () => {
        const paths = allPages(PROJECT_NAV).map((p) => p.path);
        expect(new Set(paths).size).toBe(paths.length);
    });
});
