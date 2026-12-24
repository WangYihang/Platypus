import { defineConfig, devices } from "@playwright/test";

import base, { devServer } from "./playwright.config";
import { BACKEND_HOST, BACKEND_PORT, FRONTEND_PORT, baseURL } from "./fixtures/env";

// The images in docs/screenshots and docs/zh/screenshots, taken by
// `task e2e:screenshots` only. They have a config and a directory of their
// own so that no run of the suite writes them.
export default defineConfig({
    ...base,
    testDir: "./screenshots",
    reporter: "list",
    // Its modules, for the change of the language.
    webServer: devServer(baseURL, FRONTEND_PORT),
    projects: [
        {
            name: "screenshots",
            use: {
                ...devices["Desktop Chrome"],
                viewport: { width: 1440, height: 900 },
                deviceScaleFactor: 2,
                timezoneId: "UTC",
                locale: "en-US",
                // The images show a name of the server, not an address of this
                // machine, and letters are as far apart as on every other one.
                launchOptions: {
                    args: [`--host-resolver-rules=MAP platypus.example.com:443 ${BACKEND_HOST}:${BACKEND_PORT}`, "--font-render-hinting=none"],
                },
                trace: "off",
                video: "off",
            },
        },
    ],
});
