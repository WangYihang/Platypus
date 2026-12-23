import { defineConfig } from "astro/config";
import { fileURLToPath } from "node:url";
import { writeTexts } from "./scripts/texts.ts";
import { BASE, SITE } from "./site.config.ts";

const here = (p: string) => fileURLToPath(new URL(p, import.meta.url));

writeTexts();

export default defineConfig({
    site: SITE,
    base: BASE || "/",
    trailingSlash: "always",
    markdown: { shikiConfig: { theme: "github-dark-default" } },
    // capabilities.ts and the globe come from the web UI, next to this folder.
    // "@" is its name for its own source; d3-geo is this folder's copy.
    vite: {
        server: { fs: { allow: [".."] } },
        resolve: { alias: { "@": here("../desktop/frontend/src"), "d3-geo": here("node_modules/d3-geo") } },
        plugins: [{
            name: "platypus-texts",
            configureServer({ watcher }) { watcher.on("change", (file) => { if (file.startsWith(here("src/i18n/"))) writeTexts(); }); },
        }],
    },
});
