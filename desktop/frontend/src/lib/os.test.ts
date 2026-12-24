import { describe, expect, it } from "vitest";

import { osMark, osName } from "./os";

describe("osName", () => {
    it("is what the agent reported", () => {
        expect(osName({ os: "linux", platform: "ubuntu", platform_version: "24.04" })).toBe("Ubuntu 24.04");
        expect(osName({ os: "linux" })).toBe("Linux");
        expect(osName({})).toBe("Unknown OS");
    });

    it("writes a name as its maker does", () => {
        const name = (platform: string, platform_version: string) => osName({ os: "linux", platform, platform_version });
        expect(name("openeuler", "24.03")).toBe("openEuler 24.03");
        expect(name("openEuler", "24.03")).toBe("openEuler 24.03");
        expect(name("anolis", "8.8")).toBe("Anolis OS 8.8");
        expect(name("opencloudos", "9.0")).toBe("OpenCloudOS 9.0");
        expect(name("openkylin", "3.0")).toBe("openKylin 3.0");
        expect(name("almalinux", "9.6")).toBe("AlmaLinux 9.6");
        expect(name("opensuse-leap", "15.6")).toBe("openSUSE Leap 15.6");
    });

    it("calls a Mac by the system its version is of", () => {
        expect(osName({ os: "darwin", platform: "darwin", platform_version: "27.4" })).toBe("macOS 27.4");
    });
});

describe("osMark", () => {
    const mark = (platform: string, os = "linux") => osMark({ platform, os });
    const linux = osMark({ os: "linux" });

    it("knows the systems agents report", () => {
        const own = [
            "ubuntu", "debian", "fedora", "centos", "redhat", "rocky", "almalinux", "alpine", "arch", "opensuse-leap",
            "sles", "kali", "raspbian", "android",
        ].map((p) => mark(p));
        expect(own).not.toContain(undefined);
        expect(own).not.toContain(linux);
        expect(new Set(own).size).toBe(own.length);
        expect(mark("rhel")).toBe(mark("redhat"));
    });

    it("goes by the kernel where the distribution has no icon", () => {
        expect(linux).toBeDefined();
        expect(mark("gentoo")).toBe(linux);
        expect(mark("amazon")).toBe(linux);
        expect(mark("darwin", "darwin")).toBe(osMark({ os: "darwin" }));
        expect(mark("freebsd", "freebsd")).toBeDefined();
    });

    it("has none for a system it does not know", () => {
        expect(mark("plan9", "plan9")).toBeUndefined();
        expect(mark("Microsoft Windows 11 Pro", "windows")).toBeUndefined();
        expect(osMark({})).toBeUndefined();
    });
});
