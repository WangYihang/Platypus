import { describe, expect, it } from "vitest";

import { osMark, osName } from "./os";

describe("osName", () => {
    it("is what the agent reported", () => {
        expect(osName({ os: "linux", platform: "ubuntu", platform_version: "24.04" })).toBe("Ubuntu 24.04");
        expect(osName({ os: "linux" })).toBe("Linux");
        expect(osName({})).toBe("Unknown OS");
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
            "sles", "amazon", "kali", "raspbian", "android",
        ].map((p) => mark(p));
        expect(own).not.toContain(undefined);
        expect(own).not.toContain(linux);
        expect(new Set(own).size).toBe(own.length);
        expect(mark("rhel")).toBe(mark("redhat"));
        expect(mark("amzn")).toBe(mark("amazon"));
    });

    it("goes by the kernel where the distribution has no icon", () => {
        expect(linux).toBeDefined();
        expect(mark("gentoo")).toBe(linux);
        expect(mark("Microsoft Windows 11 Pro", "windows")).toBe(osMark({ os: "windows" }));
        expect(mark("darwin", "darwin")).toBe(osMark({ os: "darwin" }));
        expect(mark("freebsd", "freebsd")).toBeDefined();
    });

    it("has none for a system it does not know", () => {
        expect(mark("plan9", "plan9")).toBeUndefined();
        expect(osMark({})).toBeUndefined();
    });
});
