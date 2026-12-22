import { describe, expect, it } from "vitest";

import { formatTag } from "./hostTags";

describe("formatTag", () => {
    it("formats bare keys and key=value tags", () => {
        expect(formatTag({ key: "do-not-reboot" })).toBe("do-not-reboot");
        expect(formatTag({ key: "do-not-reboot", value: "" })).toBe("do-not-reboot");
        expect(formatTag({ key: "env", value: "prod" })).toBe("env=prod");
    });
});
