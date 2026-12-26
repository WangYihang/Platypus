import { defineConfig, devices } from "@playwright/test";

import { backendURL } from "./fixtures/env";

// `scripts/task perf:web`: how fast the web UI is, in the production
// build that the server binary embeds. No dev server, no video or trace:
// both would be measured too.
export default defineConfig({
    testDir: "./perf",
    testMatch: "**/*.perf.ts",
    workers: 1,
    reporter: [["list"]],
    timeout: 15 * 60_000,
    use: {
        ...devices["Desktop Chrome"],
        viewport: { width: 1440, height: 900 },
        baseURL: backendURL,
        ignoreHTTPSErrors: true,
        actionTimeout: 60_000,
        launchOptions: { executablePath: process.env.CHROMIUM_PATH },
        trace: "off",
        video: "off",
    },
    globalSetup: "./global-setup.ts",
    globalTeardown: "./global-teardown.ts",
});
