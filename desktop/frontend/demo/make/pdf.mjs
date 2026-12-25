// Writes files-01.pdf in the folders of ../worlds: the report on files-01 as the server of this
// checkout makes it from the made-up data. Run it with node after a change of the world or of the
// report, and put the day into reportPDF of both worlds.

import { writeFileSync } from "node:fs";
import path from "node:path";

import { createServer } from "vite";

import { runInServer, temporary } from "./go.mjs";

const demo = path.resolve(import.meta.dirname, "..");
const frontend = path.dirname(demo);
const folder = temporary();

for (const [world, language] of [["shop", "en-US"], ["group", "zh-CN"]]) {
    const vite = await createServer({ root: frontend, configFile: path.join(frontend, "vite.demo.config.ts"), server: { middlewareMode: true, ws: false }, appType: "custom", logLevel: "error" });
    await vite.ssrLoadModule(`/demo/worlds/${world}/open.ts`);
    const { hostByID } = await vite.ssrLoadModule("/demo/world/world.ts");
    const { reportOn } = await vite.ssrLoadModule("/demo/api/report_data.ts");
    writeFileSync(path.join(folder, `${language}.json`), JSON.stringify(await reportOn(hostByID("host-files-01"), { commands: true, values: false })));
    writeFileSync(path.join(folder, `${language}.to`), path.join(demo, "worlds", world, "files-01.pdf"));
    await vite.close();
}
runInServer("internal/hostreport", "pdf_test.go.txt", { DEMO_DIR: folder });
process.exit(0);
