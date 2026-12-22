import { describe, expect, it } from "vitest";

import { toAccess } from "./permissions";

const access = toAccess([
    { slug: "hosts:exec", description: "Run shell commands and interactive sessions on hosts.", held: true },
    { slug: "files:delete", description: "Delete files and directories on managed hosts.", held: false },
]);

describe("access", () => {
    it("is what the server says is held", () => {
        expect(access.can("hosts:exec")).toBe(true);
        expect(access.can("files:delete")).toBe(false);
        expect(access.can("files:delete", "hosts:exec")).toBe(true);
        expect(access.can("rpc:invoke")).toBe(false);
    });

    it("words what is missing as the permissions table does", () => {
        expect(access.need("files:delete")).toBe("You need permission to delete files and directories on managed hosts");
        expect(access.need("rpc:invoke")).toBe("You need the rpc:invoke permission");
    });

    it("offers nothing while unknown", () => {
        const unknown = toAccess(undefined, { error: new Error("500") });
        expect(unknown.can("hosts:exec")).toBe(false);
        expect(unknown.known).toBe(false);
        expect(unknown.need("hosts:exec")).toBe("Checking what you may do…");
    });
});
