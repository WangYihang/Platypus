import { defineConfig, devices } from "@playwright/test";

import base from "./playwright.config";

// The images in docs/screenshots, taken by `task e2e:screenshots` only. They
// have a config and a directory of their own so that no run of the suite
// writes them.
export default defineConfig({
    ...base,
    testDir: "./screenshots",
    reporter: "list",
    projects: [
        {
            name: "screenshots",
            use: {
                ...devices["Desktop Chrome"],
                viewport: { width: 1440, height: 900 },
                deviceScaleFactor: 2,
                timezoneId: "UTC",
                locale: "en-US",
                trace: "off",
                video: "off",
            },
        },
    ],
});
