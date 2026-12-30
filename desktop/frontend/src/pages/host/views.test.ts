import { describe, expect, it } from "vitest";

import { HOST_VIEWS, VIEW_GROUPS, findView, guidesInstall, hostViews, missingPlugins, viewLimits, viewsNeedingPlugin } from "./views";

const titles = (os: string, may = true) => hostViews({ os, look_only: false }, { can: () => may }).map((v) => v.title);

describe("host views", () => {
    it("are each in one group of the sidebar, once, and no group is empty", () => {
        for (const v of HOST_VIEWS) expect(VIEW_GROUPS, v.key).toContain(v.group);
        for (const g of VIEW_GROUPS) expect(HOST_VIEWS.filter((v) => v.group === g), g).not.toEqual([]);
        expect(new Set(HOST_VIEWS.map((v) => v.key)).size).toBe(HOST_VIEWS.length);
        expect(new Set(HOST_VIEWS.map((v) => v.title)).size).toBe(HOST_VIEWS.length);
        expect(HOST_VIEWS[0]?.key).toBe("info");
    });

    it("leave out what the OS does not have", () => {
        expect(titles("linux")).toHaveLength(HOST_VIEWS.length);
        for (const t of ["SSH", "Logins", "Autostart", "File integrity", "Credential files", "Network security", "Containers", "Hardware", "Disk space", "Developer tools", "Repositories", "File capabilities"]) {
            expect(titles("windows")).not.toContain(t);
            expect(titles("darwin")).not.toContain(t);
        }
        expect(titles("windows")).toContain("Scheduled tasks");
        expect(titles("windows")).toContain("Updates & trust");
        expect(titles("windows")).toContain("Findings");
        expect(titles("windows")).not.toContain("Config audit");
        expect(titles("darwin")).not.toContain("Updates & trust");
        expect(titles("windows")).not.toContain("Mounts");
        expect(titles("darwin")).not.toContain("Scheduled tasks");
        // Nobody knows yet: rather too many than hidden.
        expect(titles("")).toHaveLength(HOST_VIEWS.length);
    });

    it("leave out what someone may not use", () => {
        expect(titles("linux", false)).toEqual(titles("linux").filter((t) => !["Files", "Disk space", "Reachability", "Port forwarding", "Remote desktop", "SSH tools"].includes(t)));
    });

    it("leave out what a look-only host refuses", () => {
        const keys = (os: string) => hostViews({ os, look_only: true }, { can: () => true }).map((v) => v.key);
        for (const key of ["files", "environment", "history", "mounts", "file-integrity"]) expect(keys("linux"), key).not.toContain(key);
        for (const key of ["info", "services", "packages", "users", "logs", "security"]) expect(keys("linux"), key).toContain(key);
        // What takes PowerShell is not there yet.
        expect(keys("windows")).toEqual(["info", "timeline", "usage", "reports", "plugins"]);
    });

    it("know which plugins are missing, per OS", () => {
        const processes = findView("processes").view!;
        const installed = new Set(["com.platypus.sys-process"]);
        expect(missingPlugins(processes, { os: "darwin", look_only: false }, installed)).toEqual(["com.platypus.sys-procs-darwin"]);
        expect(missingPlugins(processes, { os: "linux", look_only: false }, installed)).toEqual(["com.platypus.sys-procs-linux"]);
        expect(missingPlugins(processes, { os: "linux", look_only: false }, null)).toEqual([]);
        expect(viewsNeedingPlugin("com.platypus.sys-files-write")).toEqual(["Files"]);
        expect(viewsNeedingPlugin("com.platypus.unknown")).toEqual([]);
    });

    it("offer to install what is not there by default", () => {
        for (const key of ["environment", "history"]) {
            const view = findView(key).view!;
            expect([guidesInstall(view, "linux"), guidesInstall(view, "darwin"), guidesInstall(view, "windows")]).toEqual([false, true, true]);
            expect(viewLimits(view, "linux")).toBeUndefined();
            expect(viewLimits(view, "windows")).toBeTruthy();
        }
        expect(guidesInstall(findView("disks").view!, "linux")).toBe(true);
        expect(guidesInstall(findView("logs").view!, "darwin")).toBe(true);
    });

    it("keep their old addresses", () => {
        for (const key of ["files", "info", "timeline", "processes", "security", "config", "environment", "history", "plugins"]) {
            expect(findView(key)).toMatchObject({ view: { key }, moved: false });
        }
        const old = {
            "sys-systemd-linux": "services",
            "sys-services-windows": "services",
            "sys-disk-darwin": "disks",
            "sys-net-linux": "network",
            "sys-pkg-windows": "packages",
            "sys-log-darwin": "logs",
            "sys-journald-linux": "logs",
            "sys-firewall-linux": "firewall",
            "sys-users-linux": "users",
            "sys-mounts-linux": "mounts",
            "sys-cron-linux": "tasks",
            "sys-tasks-windows": "tasks",
            "sys-file-caps-linux": "file-caps",
        };
        for (const [plugin, key] of Object.entries(old)) {
            expect(findView(`plugin:com.platypus.${plugin}`)).toMatchObject({ view: { key }, moved: true });
        }
        expect(findView("changes")).toMatchObject({ view: { key: "timeline" }, moved: true, source: "changes" });
        expect(findView("sessions")).toMatchObject({ view: { key: "timeline" }, moved: true, source: "connections" });
        expect(findView("constructor").view).toBeUndefined();
        expect(findView("nonsense").view).toBeUndefined();
        expect(findView("plugin:com.example.x").view).toBeUndefined();
    });
});
