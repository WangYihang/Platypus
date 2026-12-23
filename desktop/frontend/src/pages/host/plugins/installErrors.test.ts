import { ApiError } from "@/lib/apiError";
import { describe, expect, it } from "vitest";

import { explainBulkInstallRow, explainInstallError } from "@/pages/host/plugins/installErrors";

const refusal = (body: object) => new ApiError(409, JSON.stringify(body));

describe("explainInstallError", () => {
    it("asks for a server admin when the publisher key is not trusted (#475)", () => {
        const msg = explainInstallError(
            refusal({ error: "x", code: "publisher_not_trusted", plugin_id: "p", version: "1", key_id: "0123456789abcdef" }),
        );
        expect(msg).toContain("Ask a server admin to trust key 0123456789abcdef");
    });

    it("explains a key id the server knows with another key", () => {
        const msg = explainInstallError(refusal({ error: "x", code: "publisher_key_conflict", key_id: "abcd" }));
        expect(msg).toContain("already knows key id abcd with a different public key");
    });

    it("says that a plugin signed the old way has to be signed again (#568)", () => {
        const msg = explainInstallError(new ApiError(400, JSON.stringify({ error: "x", code: "manifest_not_signed" })));
        expect(msg).toContain("has to sign it again");
    });

    it("still explains an agent that cannot run the build", () => {
        const msg = explainInstallError(refusal({ error: "x", code: "needs_agent_upgrade", missing: ["host_x"] }));
        expect(msg).toContain("too old for the plugin (missing host_x)");
    });
});

describe("scope changes (#475)", () => {
    const change = {
        plugin_id: "com.example.x",
        from_version: "1.0.0",
        to_version: "2.0.0",
        known: true,
        scopes: [],
        to_key_id: "abcd",
        added_families: ["process"],
        widened: { "fs.read": ["/home"] },
        granted_capabilities: ["fs.read", "process"],
        widens: true,
        digest: "d1",
    };

    it("lists what an install over an installed plugin adds", () => {
        const msg = explainInstallError(
            refusal({ error: "x", code: "scope_change_needs_approval", plugin_id: "p", version: "2.0.0", scope_change: change }),
        );
        expect(msg).toContain("runs com.example.x 1.0.0; installing 2.0.0 over it");
        expect(msg).toContain("new capabilities: process");
        expect(msg).toContain("wider fs.read: /home");
    });

    it("says when the change is unknown", () => {
        const msg = explainInstallError(
            refusal({ code: "scope_change_needs_approval", scope_change: { ...change, known: false, added_families: [], widened: {} } }),
        );
        expect(msg).toContain("an unknown change");
    });

    it("explains the bulk outcomes", () => {
        expect(explainBulkInstallRow({ agent_id: "a", status: "needs_approval", scope_change: change })).toContain(
            "wider fs.read: /home",
        );
        expect(explainBulkInstallRow({ agent_id: "a", status: "up_to_date" })).toBe("The agent already runs this version.");
    });
});
