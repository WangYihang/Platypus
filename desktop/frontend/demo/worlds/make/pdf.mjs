// Writes ../shop/files-01.pdf and ../group/files-01.pdf: the report on files-01 as the server of this
// checkout makes it from the made-up data. Run it with node after a change of the world or of the
// report, and put the day into reportPDF of both worlds.

import { execFileSync } from "node:child_process";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";

import { createServer } from "vite";

const here = import.meta.dirname;
const [frontend, root] = [path.resolve(here, "../../.."), path.resolve(here, "../../../../..")];
const folder = mkdtempSync(path.join(tmpdir(), "report-"));

for (const [world, language] of [["shop", "en-US"], ["group", "zh-CN"]]) {
    const vite = await createServer({ root: frontend, configFile: path.join(frontend, "vite.demo.config.ts"), server: { middlewareMode: true, ws: false }, appType: "custom", logLevel: "error" });
    await vite.ssrLoadModule(`/demo/worlds/${world}/open.ts`);
    const { hostByID } = await vite.ssrLoadModule("/demo/world/world.ts");
    const { reportOn } = await vite.ssrLoadModule("/demo/api/report_data.ts");
    writeFileSync(path.join(folder, `${language}.json`), JSON.stringify(await reportOn(hostByID("host-files-01"), { commands: true, values: false })));
    writeFileSync(path.join(folder, `${language}.to`), path.join(here, "..", world, "files-01.pdf"));
    await vite.close();
}
const overlay = path.join(folder, "overlay.json");
writeFileSync(overlay, JSON.stringify({ Replace: { [path.join(root, "internal/hostreport/demo_test.go")]: path.join(here, "pdf_test.go.txt") } }));
execFileSync("go", ["test", "-count=1", "-overlay", overlay, "-run", "TestPDFForDemo", "./internal/hostreport"], { cwd: root, env: { ...process.env, DEMO_DIR: folder }, stdio: "inherit" });
process.exit(0);
