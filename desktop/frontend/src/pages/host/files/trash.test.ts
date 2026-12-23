import { describe, expect, it } from "vitest";

import { trashRootFor, trashTargetPath } from "./trash";

describe("trash", () => {
    it("is under /tmp", () => {
        expect(trashRootFor("/etc")).toBe("/tmp/.platypus-trash");
        expect(trashTargetPath("/etc", "hosts", 5)).toBe("/tmp/.platypus-trash/5-hosts");
    });

    it("stays on the drive on Windows", () => {
        expect(trashRootFor("E:\\data")).toBe("E:\\.platypus-trash");
        expect(trashTargetPath("E:\\data", "a b.txt", 5)).toBe("E:\\.platypus-trash\\5-a b.txt");
    });
});
