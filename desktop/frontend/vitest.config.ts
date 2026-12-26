import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";
import path from "path";

import { guides } from "./vite/guides/index.ts";

// Node keeps the compiled code of jsdom and the like, which every test file
// loads anew.
process.env.NODE_COMPILE_CACHE ??= path.resolve(import.meta.dirname, "node_modules/.cache/node");

const edition = process.env.PLATYPUS_EDITION_UI; // src/edition/types.ts

// Apart from vite.config.ts, which is about the build.
export default defineConfig({
    plugins: [react(), guides()],
    resolve: {
        alias: [
            // pdfWorkerSrc.ts uses a Vite-only `?url` import that
            // vitest's import-analysis can't resolve. Swap in a stub
            // — the real worker URL is never read in tests because
            // every PdfViewer test mocks react-pdf wholesale. The
            // exact-string match must precede the `@` prefix alias
            // below, otherwise the broader rule wins.
            {
                find: "@/pages/host/files/pdfWorkerSrc",
                replacement: path.resolve(import.meta.dirname, "src/test/pdfWorkerSrc.stub.ts"),
            },
            { find: "@edition", replacement: edition ?? path.resolve(import.meta.dirname, "src/edition") },
            { find: "@", replacement: path.resolve(import.meta.dirname, "src") },
        ],
    },
    // A test reads a Go file of the repository.
    server: { fs: { allow: [path.resolve(import.meta.dirname, "../.."), ...(edition ? [path.resolve(edition, "..")] : [])] } },
    test: {
        globals: false,
        maxWorkers: "100%", // the default leaves one core idle
        setupFiles: ["./src/test/setup.ts"],
        // Making a DOM takes longer than most files' tests. A .test.ts file
        // that needs one says "@vitest-environment jsdom" in its first line.
        projects: [
            {
                extends: true,
                test: {
                    name: "node",
                    environment: "node",
                    include: ["{src,demo}/**/*.{test,spec}.ts", "vite/**/*.test.ts"],
                },
            },
            {
                extends: true,
                test: {
                    name: "dom",
                    environment: "jsdom",
                    include: ["src/**/*.{test,spec}.tsx", ...(edition ? [`${edition}/**/*.test.tsx`] : [])],
                    exclude: ["src/testing/edition/**"],
                },
            },
            {
                extends: true,
                resolve: { alias: [{ find: "@edition", replacement: path.resolve(import.meta.dirname, "src/testing/edition") }] },
                test: { name: "edition", environment: "jsdom", include: ["src/testing/edition/*.test.tsx"] },
            },
        ],
        // Vitest blanks CSS by default; designTokens.test.ts reads it.
        css: { include: /\/src\/.*\.css/ },
    },
    // Build-time globals that production code reads via vite's
    // `define`. Without these tests crash with
    // "ReferenceError: __APP_VERSION__ is not defined" the moment
    // they touch StatusBar (or any component that reads them).
    // Lives at the top level — `test.define` is silently ignored.
    define: {
        __APP_VERSION__: JSON.stringify("v9.9.9"),
        __APP_COMMIT__: JSON.stringify("test"),
    },
});
