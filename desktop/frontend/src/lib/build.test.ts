import { expect, it } from "vitest";

import { buildOf, fullVersion, versionLabel } from "./build";

it("writes one v before a version", () => {
    expect(["2.6.0", "v2.6.0", "vv2.6.0"].map(versionLabel)).toEqual(["v2.6.0", "v2.6.0", "v2.6.0"]);
});

it("names the edition after the version", () => {
    expect(fullVersion({ version: "2.8.0" })).toBe("v2.8.0");
    expect(fullVersion({ version: "v2.8.0", edition: "example.12" })).toBe("v2.8.0 (Example 12)");
});

it("tells two builds of an edition apart, and it from the open edition", () => {
    const builds = [undefined, "example.1", "example.2"].map((edition) => buildOf({ version: "v2.8.0", edition }));
    expect(new Set(builds).size).toBe(3);
});
