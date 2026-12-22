import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";
import path from "path";

// vitest.config.ts is intentionally separate from vite.config.ts so the
// build pipeline (which knows about Wails alias resolution and chunking)
// stays orthogonal to the test runner. Tests always resolve "@wails/*"
// to the platform shims in src/platform — same as `tsc --noEmit` does
// via tsconfig.json paths — so no Wails-generated code is ever loaded
// from a test, regardless of the vite mode.
export default defineConfig({
    plugins: [react()],
    resolve: {
        alias: [
            {
                find: "@wails/go/app/App",
                replacement: path.resolve(import.meta.dirname, "src/platform/App.web.ts"),
            },
            {
                find: "@wails/runtime/runtime",
                replacement: path.resolve(import.meta.dirname, "src/platform/runtime.web.ts"),
            },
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
            { find: "@", replacement: path.resolve(import.meta.dirname, "src") },
        ],
    },
    test: {
        environment: "jsdom",
        globals: false,
        setupFiles: ["./src/test/setup.ts"],
        include: ["src/**/*.{test,spec}.{ts,tsx}", "vite/**/*.test.ts"],
        // Vitest blanks CSS by default; designTokens.test.ts reads it.
        css: { include: /\/src\/.*\.css/ },
    },
    // Build-time globals that production code reads via vite's
    // `define`. Without these tests crash with
    // "ReferenceError: __APP_VERSION__ is not defined" the moment
    // they touch StatusBar (or any component that reads them).
    // Lives at the top level — `test.define` is silently ignored.
    define: {
        __APP_VERSION__: JSON.stringify("test"),
        __APP_COMMIT__: JSON.stringify("test"),
    },
});
