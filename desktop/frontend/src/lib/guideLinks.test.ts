import { expect, it } from "vitest";

import { guideURL } from "./guideLinks";

const SITE = "https://platypus.execve.workers.dev";

it.each([
    ["v2.1.0", "/docs/v2.1/backup/"],
    ["v2.1.3", "/docs/v2.1/backup/"],
    ["v2.10.0-rc.2", "/docs/v2.10/backup/"],
    ["v0.0.0-dev+0123456789ab", "/docs/backup/"],
    ["v2.1.0-12-g0123456", "/docs/backup/"],
    [undefined, "/docs/backup/"],
])("leads from %s to %s", (version, path) => {
    expect(guideURL("backup", "en-US", version)).toBe(SITE + path);
    expect(guideURL("backup", "zh-CN", version)).toBe(`${SITE}/zh${path}`);
});
