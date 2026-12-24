import { type Plugin, defineConfig, mergeConfig } from "vite";
import path from "path";

import web from "./vite.config.ts";

const at = (file: string) => path.resolve(import.meta.dirname, file);

/** Modules of the product that the demo has one of its own for, except for the demo's own code. */
const REPLACED: Record<string, string> = {
    [at("src/platform/router.ts")]: at("demo/ui/router.tsx"),
    [at("src/pages/host/plugins/registry.tsx")]: at("demo/ui/hostViews.tsx"),
    [at("src/pages/host/ReportDialog.tsx")]: at("demo/ui/ReportNotInDemo.tsx"),
    [at("src/layout/GatedOutlet.tsx")]: at("demo/ui/AnyOutlet.tsx"),
};

const replace: Plugin = {
    name: "demo-modules",
    enforce: "pre",
    async resolveId(source, importer, options) {
        if (!importer || importer.startsWith(at("demo"))) return null;
        const found = await this.resolve(source, importer, { ...options, skipSelf: true });
        return found && (REPLACED[found.id] ?? null);
    },
};

/** A frame without an origin may not load modules, but it may load one plain script. */
const plainScript: Plugin = {
    name: "demo-plain-script",
    transformIndexHtml: {
        order: "post",
        handler: (html) => html.replace('<script type="module" crossorigin', "<script defer").replace('rel="stylesheet" crossorigin', 'rel="stylesheet"'),
    },
};
const ONE_FILE = { assetsInlineLimit: Infinity, cssCodeSplit: false };

const asIndex: Plugin = {
    name: "demo-index",
    enforce: "post",
    generateBundle(_, bundle) {
        const page = bundle["demo.html"];
        if (page) page.fileName = "index.html";
    },
};

// With --mode one-file it is one script, for a sandboxed frame on a server without CORS headers.
// The web UI on made-up data, as static files for any folder: see demo/README.md.
export default defineConfig((env) => {
    const oneFile = env.mode === "one-file";
    const { build, plugins: _, ...product } = web({ ...env, mode: "web" });
    return mergeConfig(product, {
        base: "./",
        plugins: [replace, ...(web({ ...env, mode: "web" }).plugins ?? []).filter((p) => !(p && "name" in p && p.name === "size-limits")), asIndex, oneFile && plainScript],
        // The polyfill for old browsers fetches, which the demo's page does not allow.
        build: {
            ...build,
            ...(oneFile && ONE_FILE),
            outDir: "dist-demo",
            modulePreload: { polyfill: false },
            rolldownOptions: { ...build?.rolldownOptions, input: at("demo.html"), ...(oneFile && { output: { format: "iife", codeSplitting: false } }) },
        },
    });
});
