import { describe, expect, it } from "vitest";

import { formatMode, formatModeDetail } from "./paths";
import { entryTitleText } from "./entryTitle";

const entry = (mode: number | null, over = {}) => ({
    name: "e", size: 0, mode, modTimeUnix: 0, isDir: false, isSymlink: false, ...over,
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
