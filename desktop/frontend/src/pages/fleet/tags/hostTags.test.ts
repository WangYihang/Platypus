import { describe, expect, it } from "vitest";

import type { Host } from "@/lib/api";

import { formatTag, hostMatchesTags, tagOptions } from "./hostTags";

const host = (tags: Host["tags"]): Host =>
    ({ id: "h", project_id: "p", fingerprint: "f", fingerprint_fallback: false, tags }) as Host;

describe("host tag filters", () => {
    it("formats bare keys and key=value tags", () => {
        expect(formatTag({ key: "do-not-reboot" })).toBe("do-not-reboot");
        expect(formatTag({ key: "do-not-reboot", value: "" })).toBe("do-not-reboot");
        expect(formatTag({ key: "env", value: "prod" })).toBe("env=prod");
    });

    it("matches like the server: key = any value, key=value exact, all filters", () => {
        const h = host([
            { key: "env", value: "prod" },
            { key: "role", value: "a=b" },
            { key: "pinned" },
        ]);
        expect(hostMatchesTags(h, [])).toBe(true);
        expect(hostMatchesTags(h, ["env"])).toBe(true);
        expect(hostMatchesTags(h, ["env=prod"])).toBe(true);
        expect(hostMatchesTags(h, ["env="])).toBe(true);
        expect(hostMatchesTags(h, ["env=PROD"])).toBe(false);
        expect(hostMatchesTags(h, ["Env"])).toBe(false);
        expect(hostMatchesTags(h, ["role=a=b"])).toBe(true);
        expect(hostMatchesTags(h, ["pinned"])).toBe(true);
        expect(hostMatchesTags(h, ["env=prod", "pinned"])).toBe(true);
        expect(hostMatchesTags(h, ["env=prod", "missing"])).toBe(false);
        expect(hostMatchesTags(host(undefined), ["env"])).toBe(false);
    });

    it("lists the distinct tags in use, sorted", () => {
        expect(
            tagOptions([
                host([{ key: "env", value: "prod" }, { key: "pinned" }]),
                host([{ key: "env", value: "dev" }, { key: "env", value: "prod" }]),
                host(undefined),
            ]),
        ).toEqual(["env=dev", "env=prod", "pinned"]);
    });
});
