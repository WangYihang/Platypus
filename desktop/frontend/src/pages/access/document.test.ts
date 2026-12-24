import { describe, expect, it } from "vitest";

import { NEW_ROLE, NEW_TOKEN, patternsIn, readDocument, writeDocument } from "./document";
import { allPermissions, choices, chosen, given, toggled, withRow } from "./levels";
import { LEVELS } from "./testLevels";
import { nth } from "@/lib/list";

const ALL = allPermissions(LEVELS);
const everything = new Set(ALL);

const token = (fields: object) => JSON.stringify({ version: 1, kind: "token", name: "ci", projects: "all", permissions: [], ...fields });

describe("a document in the form", () => {
    it("is the same after reading and writing it", () => {
        for (const doc of [
            NEW_TOKEN,
            NEW_ROLE,
            { ...NEW_TOKEN, name: "ci", projects: ["shop", "web"], permissions: ["files:read", "hosts:exec"], $schema: "x" },
            { ...NEW_ROLE, slug: "a", name: "A", description: "d", is_global: true, permissions: ["admin:users", "enrollment:issue"] },
        ]) {
            const text = writeDocument(doc);
            expect(readDocument(text, doc.kind, ALL)).toEqual(doc);
            expect(writeDocument(readDocument(text, doc.kind, ALL)!)).toBe(text);
        }
    });

    it("has files:* written out", () => {
        const doc = readDocument(token({ permissions: ["hosts:read", "files:*", "files:read"] }), "token", ALL);
        expect(doc?.permissions).toEqual(["files:delete", "files:read", "files:write", "hosts:read"]);
        expect(patternsIn(token({ permissions: ["files:*", "hosts:read"] }))).toEqual(["files:*"]);
        expect(patternsIn("{")).toEqual([]);
    });

    it("is not shown if the form would lose something", () => {
        for (const text of [
            "",
            "[]",
            "null",
            token({ hosts: { tags: ["role=web"] } }),
            token({ is_global: true }),
            token({ Projects: ["web"] }),
            token({ projects: ["web", 1] }),
            token({ projects: "web" }),
            token({ version: 2 }),
            token({ kind: "role" }),
            token({ permissions: ["hosts:raed"] }),
            token({ permissions: ["*"] }),
            token({ toString: 1 }),
        ]) {
            expect(readDocument(text, "token", ALL), text).toBeNull();
        }
    });
});

describe("the levels", () => {
    it("are found again for every set of permissions of a row", () => {
        const level = nth(LEVELS.levels, 0);
        const row = [...level.view, ...level.change];
        const found = Array.from({ length: 2 ** row.length }, (_, bits) => row.filter((_p, i) => bits & (1 << i)));
        expect(found.map((on) => [on.join(" "), chosen(level, [...on, "files:read"], everything)])).toEqual([
            ["", "none"],
            ["hosts:read", "view"],
            ["hosts:annotate", "custom"],
            ["hosts:read hosts:annotate", "custom"],
            ["hosts:manage", "custom"],
            ["hosts:read hosts:manage", "custom"],
            ["hosts:annotate hosts:manage", "custom"],
            ["hosts:read hosts:annotate hosts:manage", "change"],
        ]);
    });

    it("give only what the caller holds", () => {
        const hosts = nth(LEVELS.levels, 0);
        const held = new Set(["hosts:read", "hosts:annotate"]);
        expect(given(hosts, "change", held)).toEqual(["hosts:read", "hosts:annotate"]);
        expect(chosen(hosts, given(hosts, "change", held), held)).toBe("change");
        expect(choices(hosts, new Set(["hosts:read"]))).toEqual([
            { choice: "view", possible: true },
            { choice: "change", possible: false },
        ]);
        expect(choices(hosts, new Set())).toEqual([
            { choice: "view", possible: false },
            { choice: "change", possible: false },
        ]);
    });

    it("have no choice that would give nothing", () => {
        expect(choices(nth(LEVELS.levels, 2), everything)).toEqual([{ choice: "change", possible: true }]);
        expect(choices(nth(LEVELS.levels, 3), everything)).toEqual([{ choice: "view", possible: true }]);
    });

    it("leave the other rows alone", () => {
        const now = ["files:read", "hosts:exec", "hosts:read"];
        expect(withRow(nth(LEVELS.levels, 0), now, [])).toEqual(["files:read", "hosts:exec"]);
        expect(toggled(now, "hosts:exec", false)).toEqual(["files:read", "hosts:read"]);
        expect(toggled(now, "hosts:exec", true)).toEqual(now);
    });
});
