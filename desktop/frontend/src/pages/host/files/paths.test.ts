import { describe, expect, it } from "vitest";

import {
    basePath, formatMode, formatModeDetail, isAbsolute, isRoot, joinPath, normalizePath, parentPath, splitCrumbs,
} from "./paths";
import { entryTitleText } from "./entryTitle";

const entry = (mode: number | null, over = {}) => ({
    name: "e", size: 0, mode, modTimeUnix: 0, isDir: false, isSymlink: false, ...over,
});

describe("paths", () => {
    it.each([
        // dir, name, joined
        ["/", "etc", "/etc"],
        ["/etc", "hosts", "/etc/hosts"],
        ["/etc/", "hosts", "/etc/hosts"],
        ["C:\\", "Users", "C:\\Users"],
        ["C:", "Users", "C:\\Users"],
        ["C:\\Users", "张三 1", "C:\\Users\\张三 1"],
        ["D:/data", "a", "D:\\data\\a"],
        // A backslash is part of a name outside Windows.
        ["/tmp/a\\b", "c", "/tmp/a\\b/c"],
    ])("%s with %s below it", (dir, name, want) => {
        expect(joinPath(dir, name)).toBe(want);
        expect(basePath(want)).toBe(name);
        expect(joinPath(parentPath(want), name)).toBe(want);
    });

    it("stops at the root, of a drive too", () => {
        for (const p of ["/", "C:\\", "C:", "d:/"]) expect(isRoot(p)).toBe(true);
        for (const p of ["/etc", "C:\\Users"]) expect(isRoot(p)).toBe(false);
        expect(parentPath("/etc")).toBe("/");
        expect(parentPath("C:\\Users")).toBe("C:\\");
        expect(isAbsolute("Users")).toBe(false);
    });

    it("gives every crumb a path that exists", () => {
        expect(splitCrumbs("/etc/nginx").map((c) => c.path)).toEqual(["/", "/etc", "/etc/nginx"]);
        expect(splitCrumbs("C:\\Users\\a").map((c) => c.path)).toEqual(["C:\\", "C:\\Users", "C:\\Users\\a"]);
    });

    it("tidies what someone typed", () => {
        expect(normalizePath("/etc//nginx/")).toBe("/etc/nginx");
        expect(normalizePath("/")).toBe("/");
        // "C:" alone would be the agent's folder on that drive.
        expect(normalizePath("C:")).toBe("C:\\");
        expect(normalizePath("C:/Users/")).toBe("C:\\Users");
    });
});

describe("formatMode", () => {
    it.each([
        [entry(0o644), "-rw-r--r--"],
        [entry(0), "----------"],
        [entry(0o4755), "-rwsr-xr-x"],
        [entry(0o4644), "-rwSr--r--"],
        [entry(0o2755), "-rwxr-sr-x"],
        [entry(0o1777, { isDir: true }), "drwxrwxrwt"],
        [entry(0o1770, { isDir: true }), "drwxrwx--T"],
        [entry(0o777, { isSymlink: true }), "lrwxrwxrwx"],
        [entry(null, { isDir: true }), "—"],
    ])("%o like ls -l", (e, want) => {
        expect(formatMode(e)).toBe(want);
    });

    it("adds the octal form in the details, but not to unknown permissions", () => {
        expect(formatModeDetail(entry(0o4755))).toBe("-rwsr-xr-x (4755)");
        expect(entryTitleText(entry(null), "/e")).toContain("Mode: —");
        expect(entryTitleText(entry(null), "/e")).not.toContain("000");
    });
});
