import { describe, expect, it } from "vitest";

import { HOST_VIEWS, VIEW_GROUPS, findView, guidesInstall, hostViews, missingPlugins, viewLimits, viewsNeedingPlugin } from "./views";

const titles = (os: string, may = true) => hostViews(os, { can: () => may }).map((v) => v.title);

describe("host views", () => {
    it("come in the order of the sidebar", () => {
        expect(VIEW_GROUPS.map((g) => HOST_VIEWS.filter((v) => v.group === g).map((v) => v.title))).toEqual([
            ["Info", "Timeline", "Usage", "Reports"],
            ["Files", "Processes"],
            ["Services", "Packages", "Updates & trust", "Scheduled tasks", "Users", "Disks", "Disk space", "Backups", "Mounts", "Containers", "Hardware", "Developer tools", "Repositories", "Environment"],
            ["Findings", "SSH", "Logins", "Autostart", "File integrity", "Credential files", "Network security", "Neighbours", "Network", "Reachability", "Port forwarding", "Firewall", "File capabilities", "Config audit"],
            ["Logs", "Command history", "Plugins"],
        ]);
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
        expect(titles("linux", false)).toEqual(titles("linux").filter((t) => !["Files", "Disk space", "Reachability", "Port forwarding"].includes(t)));
    });

    it("know which plugins are missing, per OS", () => {
        const processes = findView("processes").view!;
        const installed = new Set(["com.platypus.sys-process"]);
        expect(missingPlugins(processes, "darwin", installed)).toEqual(["com.platypus.sys-procs-darwin"]);
        expect(missingPlugins(processes, "linux", installed)).toEqual(["com.platypus.sys-procs-linux"]);
        expect(missingPlugins(processes, "linux", null)).toEqual([]);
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
        expect(guidesInstall(findView("logs").view!, "darwin")).toBe(false);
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
