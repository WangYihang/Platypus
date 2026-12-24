import { describe, expect, it } from "vitest";

import kernel from "../../../../internal/hostfacts/packageaudit/kernel.go?raw";
import facts from "../../../../internal/operations/inventory_compare_sections.go?raw";
import seeded from "../../../../internal/storage/migrations/000019_rbac.sql?raw";
import admin from "../../../../internal/storage/migrations/000080_admin_role_description.sql?raw";
import common from "./locales/zh-CN/common.json";
import inventory from "./locales/zh-CN/inventory.json";
import system from "./locales/zh-CN/system.json";

// A later migration describes the admin anew.
const roles = seeded.replace(/'Full access.*\.'/, /SET description = ('.*')/.exec(admin)![1]!);

// Texts that are looked up by the English of the server.
describe("the Chinese of what the server says", () => {
    it.each([
        ["reasons for a restart", system.packageAudit.restart.reason, kernel, /r\.Reason.* = \w+, "([^"]+)"/g],
        ["facts of a host", inventory.compare.fact, facts, /\{"([A-Z][^"]*)", /g],
        ["built-in roles", common.roleDescriptions, roles, /^ {5}'(.+\.)',$/gm],
    ])("has all %s", (_, texts, source, english) => {
        const sent = [...source.matchAll(english)].map((m) => m[1]!);
        expect(sent.length).toBeGreaterThan(2);
        expect(Object.keys(texts).sort()).toEqual(sent.sort());
    });
});
