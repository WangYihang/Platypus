import { expect, it } from "vitest";

import { allPermissions } from "@/pages/access/levels";
import { LEVELS } from "@/pages/access/testLevels";

import { TEMPLATES, wanted } from "./templates";
import { documentFromLink, tokenLink } from "./tokenLink";

const ALL = allPermissions(LEVELS);
const SERVER = LEVELS.server;
const doc = {
    version: 1 as const,
    kind: "token" as const,
    name: "部署 #1 & 100%",
    description: 'a "test"?',
    permissions: ["files:read", "hosts:exec"],
    addresses: ["203.0.113.0/24"],
    expires_in_days: 7,
};
const hash = (value: unknown) => `#${encodeURIComponent(typeof value === "string" ? value : JSON.stringify(value))}`;

it("brings a document into the form, but no projects", () => {
    for (const projects of [undefined, "all" as const, ["web"]]) {
        const link = tokenLink("https://p.example", { ...doc, projects });
        expect(link).toMatch(/^https:\/\/p\.example\/account\/tokens\/new#[^#\s"]+$/);
        expect(link).not.toContain("projects");
        expect(documentFromLink(new URL(link).hash, ALL, SERVER)).toEqual({ doc, left: [] });
        // One made by hand may name them.
        expect(documentFromLink(hash({ ...doc, projects }), ALL, SERVER)).toEqual({ doc, left: [] });
    }
});

it("may leave out what has a default", () => {
    const read = documentFromLink(hash({ version: 1, kind: "token", permissions: ["files:*"] }), ALL, SERVER);
    expect(read?.doc).toEqual({ version: 1, kind: "token", name: "", permissions: ["files:delete", "files:read", "files:write"], expires_in_days: 90 });
});

it("leaves out permissions for the whole server, and says which", () => {
    for (const asked of ["admin:users", "admin:*"]) {
        const read = documentFromLink(hash({ ...doc, permissions: [asked, "hosts:exec"] }), ALL, SERVER);
        expect(read).toEqual({ doc: { ...doc, permissions: ["hosts:exec"] }, left: ["admin:users"] });
    }
});

it("is refused as a whole if the form does not know all of it", () => {
    for (const bad of [
        "",
        "tokens",
        "#%",
        hash("{"),
        hash({ ...doc, kind: "role" }),
        hash({ ...doc, version: 2 }),
        hash({ ...doc, hosts: { tags: ["web"] } }),
        hash({ ...doc, projects: 1 }),
        hash({ ...doc, permissions: ["hosts:future"] }),
        hash({ ...doc, permissions: ["*"] }),
    ]) {
        expect(documentFromLink(bad, ALL, SERVER), bad).toBeNull();
    }
});

it("has templates without a dangerous permission", () => {
    const list = TEMPLATES.map((id) => [id, wanted(id, LEVELS).join(" ")]);
    expect(list).toEqual([
        ["read", "activity:read files:read hosts:read"],
        ["monitor", "hosts:read"],
        ["deployFiles", "files:delete files:read files:write hosts:read"],
        ["empty", ""],
    ]);
});
