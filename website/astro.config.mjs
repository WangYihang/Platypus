import { defineConfig } from "astro/config";
import { BASE, SITE } from "./site.config.mjs";

export default defineConfig({
    site: SITE,
    base: BASE || "/",
    trailingSlash: "always",
    markdown: { shikiConfig: { theme: "github-dark-default" } },
    // capabilities.ts is read from the web UI, next to this folder.
    vite: { server: { fs: { allow: [".."] } } },
});
