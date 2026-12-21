import { describe, expect, it } from "vitest";

import { addPluginFiles, missingSlots, slotOf } from "./pluginFiles";

describe("pluginFiles", () => {
    it("recognises the four files by extension", () => {
        expect(slotOf("plugin.yaml")).toBe("manifest");
        expect(slotOf("Plugin.YML")).toBe("manifest");
        expect(slotOf("hello.wasm")).toBe("wasm");
        expect(slotOf("hello.wasm.minisig")).toBe("signature");
        expect(slotOf("me.pub")).toBe("pubkey");
        expect(slotOf("README.md")).toBeNull();
    });

    it("merges picks, replacing a slot's file and listing the rest", () => {
        const a = addPluginFiles({}, [new File(["1"], "a.wasm"), new File(["x"], "notes.txt")]);
        expect(a.ignored).toEqual(["notes.txt"]);
        const b = addPluginFiles(a.files, [new File(["2"], "b.wasm"), new File(["k"], "k.pub")]);
        expect(b.files.wasm?.name).toBe("b.wasm");
        expect(missingSlots(b.files)).toEqual(["manifest", "signature"]);
    });
});
