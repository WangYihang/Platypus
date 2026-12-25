import { readFileSync } from "node:fs";
import path from "node:path";
import sharp from "sharp";
import type { Plugin } from "vite";

import { LIST, prepareGuides } from "./prepare.ts";

const ROOT = path.resolve(import.meta.dirname, "../../../..");
const GUIDES = "virtual:guides/";
const PICTURE = "virtual:guide-picture/";
/** The pictures are twice as large as they are shown, and no larger than this. */
const WIDTH = 1440;

/** virtual:guides/en and virtual:guides/zh: the guides of docs/ for Help. */
export function guides(): Plugin {
    let building = false;
    return {
        name: "guides",
        configResolved(config) {
            building = config.command === "build";
        },
        resolveId: (id) => (id.startsWith(GUIDES) || id.startsWith(PICTURE) ? `\0${id}` : undefined),
        async load(id) {
            if (id.startsWith(`\0${PICTURE}`)) {
                const file = path.join(ROOT, "docs", id.slice(PICTURE.length + 1));
                const { data, info } = await sharp(readFileSync(file)).resize({ width: WIDTH, withoutEnlargement: true }).webp({ quality: 75 }).toBuffer({ resolveWithObject: true });
                // Only a build has files to emit.
                const src = building
                    ? `import.meta.ROLLUP_FILE_URL_${this.emitFile({ type: "asset", name: path.basename(file), source: data })}`
                    : JSON.stringify(`data:image/webp;base64,${data.toString("base64")}`);
                return `export default { src: ${src}, width: ${info.width / 2}, height: ${info.height / 2} };`;
            }
            if (!id.startsWith(`\0${GUIDES}`)) return;
            const { groups, pictures } = prepareGuides(ROOT, id.endsWith("zh") ? "zh" : "en");
            for (const file of [LIST, "docs"]) this.addWatchFile(path.join(ROOT, file));
            return [
                ...pictures.map((p, i) => `import p${i} from ${JSON.stringify(PICTURE + p)};`),
                `export const pictures = { ${pictures.map((p, i) => `${JSON.stringify(p)}: p${i}`).join(", ")} };`,
                `export const groups = ${JSON.stringify(groups)};`,
            ].join("\n");
        },
    };
}
