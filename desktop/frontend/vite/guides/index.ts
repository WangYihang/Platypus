import { existsSync, readFileSync } from "node:fs";
import path from "node:path";
import sharp from "sharp";
import type { Plugin } from "vite";

import { EDITION_LIST, LIST, docsFile, prepareGuides } from "./prepare.ts";

const ROOT = path.resolve(import.meta.dirname, "../../../..");
/** The folder above that of the pages of an edition, if it has guides too (src/edition/types.ts). */
const above = process.env.PLATYPUS_EDITION_UI && path.dirname(process.env.PLATYPUS_EDITION_UI);
const OWN = above && existsSync(path.join(above, EDITION_LIST)) ? above : undefined;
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
                const file = docsFile(ROOT, id.slice(PICTURE.length + 1), OWN)!;
                const { data, info } = await sharp(readFileSync(file)).resize({ width: WIDTH, withoutEnlargement: true }).webp({ quality: 75 }).toBuffer({ resolveWithObject: true });
                // Only a build has files to emit.
                const src = building
                    ? `import.meta.ROLLUP_FILE_URL_${this.emitFile({ type: "asset", name: path.basename(file), source: data })}`
                    : JSON.stringify(`data:image/webp;base64,${data.toString("base64")}`);
                return `export default { src: ${src}, width: ${info.width / 2}, height: ${info.height / 2} };`;
            }
            if (!id.startsWith(`\0${GUIDES}`)) return;
            const { groups, pictures } = prepareGuides(ROOT, id.endsWith("zh") ? "zh" : "en", OWN);
            for (const file of [LIST, "docs"]) this.addWatchFile(path.join(ROOT, file));
            if (OWN) this.addWatchFile(path.join(OWN, "docs"));
            return [
                ...pictures.map((p, i) => `import p${i} from ${JSON.stringify(PICTURE + p)};`),
                `export const pictures = { ${pictures.map((p, i) => `${JSON.stringify(p)}: p${i}`).join(", ")} };`,
                `export const groups = ${JSON.stringify(groups)};`,
            ].join("\n");
        },
    };
}
