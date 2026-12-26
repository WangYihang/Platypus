import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import path from "path";

import { guides } from "./vite/guides/index.ts";
import limits from "./vite/sizeLimits.json" with { type: "json" };
import { novncWithoutH264 } from "./vite/novnc.ts";
import { sizeLimits } from "./vite/sizeLimits.ts";

// The desktop window and the browser run the same code. Only the folder
// differs: dist/ is built into the desktop app (desktop/main.go), and
// dist-web/ (--mode web) into the server, or served from anywhere.
export default defineConfig(({ mode }) => {
    return {
        // The limits are for what is shipped, not for the development build
        // that the browser tests serve (e2e/playwright.config.ts).
        plugins: [editionStyles(), react(), tailwindcss(), guides(), novncWithoutH264(), process.env.NODE_ENV !== "development" && sizeLimits(limits)],
        resolve: {
            alias: { "@edition": process.env.PLATYPUS_EDITION_UI ?? path.resolve(import.meta.dirname, "src/edition"), "@": path.resolve(import.meta.dirname, "src") },
        },
        build: {
            outDir: mode === "web" ? "dist-web" : "dist",
            // No manualChunks — Vite/rolldown already produces
            // sensible chunks once routes use React.lazy (routes.tsx).
            // Lazy-only deps ride along with their lazy chunks; eager
            // deps consolidate into the entry. Adding manualChunks
            // rules previously force-pulled lazy libs into the eager
            // bundle via a catch-all "vendor-misc" — net negative.
            // Without this the first load has every file of src/lib/api. So none of them
            // may do anything when it is imported: the build drops one nothing is used of.
            rolldownOptions: { treeshake: { moduleSideEffects: [{ test: /\/src\/lib\/api\//, sideEffects: false }] } },
        },
        // The version of the desktop app, from .github/workflows/desktop.yaml. What a server
        // carries has the version of the server.
        define: {
            __APP_VERSION__: JSON.stringify(process.env.REF_NAME ?? "dev"),
            __APP_COMMIT__: JSON.stringify(process.env.GIT_COMMIT ?? "dev"),
        },
    };
});

// The classes of an edition's pages: Tailwind looks for them only below this folder.
function editionStyles() {
    const entry = process.env.PLATYPUS_EDITION_UI;
    return entry && {
        name: "edition-styles",
        enforce: "pre" as const,
        transform: (code: string, id: string) => (id.endsWith("/src/style.css") ? `${code}\n@source "${entry}";` : undefined),
    };
}
