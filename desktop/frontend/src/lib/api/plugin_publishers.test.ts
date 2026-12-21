import { describe, expect, it } from "vitest";

import { publisherKeyID } from "./plugin_publishers";

// A key from agentplugin.GenerateKeyPair; HumanKeyID printed c5eea69eb5a9a8a0.
const PUB = "untrusted comment: minisign public key C5EEA69EB5A9A8A0\nRWTF7qaetamooN2dBV21sRsESKXr2LeGIVNziI8hD0M91PQB3qmlIc3I\n";

describe("publisherKeyID", () => {
    it("reads the key id the server prints from a .pub file or its key line", () => {
        expect(publisherKeyID(PUB)).toBe("c5eea69eb5a9a8a0");
        expect(publisherKeyID("RWTF7qaetamooN2dBV21sRsESKXr2LeGIVNziI8hD0M91PQB3qmlIc3I")).toBe("c5eea69eb5a9a8a0");
    });

    it("refuses text that is not a public key", () => {
        expect(publisherKeyID("")).toBeNull();
        expect(publisherKeyID("not base64 !!")).toBeNull();
        expect(publisherKeyID(btoa("Ed short"))).toBeNull();
    });
});
