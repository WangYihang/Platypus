import { randomBytes } from "node:crypto";
import type { Rollup } from "vite";
import { expect, it } from "vitest";

import { checkSizes } from "./sizeLimits";

// Random text shrinks to about three quarters.
const chunk = (fileName: string, kB: number, more: object = {}) => ({
    [fileName]: { type: "chunk", fileName, code: randomBytes(kB * 1000).toString("base64").slice(0, kB * 1000), imports: [], ...more },
});
const bundle = {
    ...chunk("entry.js", 40, { isEntry: true, imports: ["shared.js"], viteMetadata: { importedCss: new Set(["a.css"]) } }),
    ...chunk("shared.js", 40),
    "a.css": { type: "asset", fileName: "a.css", source: "a{}" },
    ...chunk("Users.js", 10, { isDynamicEntry: true, facadeModuleId: "/x/src/pages/Users.tsx", imports: ["shared.js"] }),
    ...chunk("Chart.js", 40, { isDynamicEntry: true, facadeModuleId: "/x/src/pages/Chart.tsx" }),
} as unknown as Rollup.OutputBundle;

it("counts what a page adds to the first load, and names what is too large", () => {
    const pages = { "src/pages/Chart.tsx": 45 };
    expect(checkSizes(bundle, { firstLoad: 80, page: 10, pages }).problems).toEqual([]);
    const { problems } = checkSizes(bundle, { firstLoad: 50, page: 10, pages: {} });
    expect(problems).toHaveLength(2);
    expect(problems[0]).toMatch(/^The first load is 6\d\.\d kB, over its limit of 50 kB[^]*shared\.js[^]*raise "firstLoad"/);
    expect(problems[1]).toMatch(/^src\/pages\/Chart\.tsx is 3\d\.\d kB, over its limit of 10 kB[^]*raise "page"/);
});

it("says when a limit is for a page that is gone", () => {
    const { problems } = checkSizes(bundle, { firstLoad: 80, page: 50, pages: { "src/pages/Old.tsx": 9 } });
    expect(problems).toEqual([expect.stringContaining("src/pages/Old.tsx")]);
});
