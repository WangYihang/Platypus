import { defineConfig, devices } from "@playwright/test";

// `pnpm run browser-demo`: the demo of the website, from the files that
// `pnpm run build:demo` in desktop/frontend made. It needs no server.
export default defineConfig({
    testDir: "./browser-demo",
    fullyParallel: true,
    reporter: "list",
    use: {
        ...devices["Desktop Chrome"],
        viewport: { width: 1440, height: 900 },
        launchOptions: { executablePath: process.env.CHROMIUM_PATH },
    },
});
