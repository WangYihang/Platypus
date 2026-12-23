import { defineConfig } from "astro/config";
import { fileURLToPath } from "node:url";
import { BASE, SITE } from "./site.config.mjs";

const here = (p) => fileURLToPath(new URL(p, import.meta.url));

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
    },
});
