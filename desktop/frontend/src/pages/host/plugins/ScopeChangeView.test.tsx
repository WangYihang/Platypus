import { expect, it } from "vitest";

import { scopeChangeLines } from "./ScopeChangeView";

it("gives each command line a line of its own, as it has commas itself", () => {
    const lines = scopeChangeLines({
        plugin_id: "a.b", from_version: "1.0.0", to_version: "1.1.0", known: true, to_key_id: "k", granted_capabilities: ["commands", "fs.read"],
        scopes: [], widens: true, digest: "d", widened: { commands: ["a, up to 8 s: /bin/a", "b, up to 8 s: /bin/b"], "fs.read": ["/etc", "/run"] },
    });
    expect(lines[0]!.text).toMatch(/\na, up to 8 s: \/bin\/a\nb, up to 8 s: \/bin\/b$/);
    expect(lines[1]!.text).toMatch(/\/etc, \/run$/);
});
