import { describe, expect, it } from "vitest";

import { explainInstallError } from "@/pages/host/plugins/installErrors";

const refusal = (body: object) => new Error(`409: ${JSON.stringify(body)}`);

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

    it("still explains an agent that cannot run the build", () => {
        const msg = explainInstallError(refusal({ error: "x", code: "needs_agent_upgrade", missing: ["host_x"] }));
        expect(msg).toContain("too old for the plugin (missing host_x)");
    });
});
